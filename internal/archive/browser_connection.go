package archive

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/chromedp/cdproto"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

func ValidateBrowser(c Config) error {
	if c.BrowserMode != "" && c.BrowserMode != "local" && c.BrowserMode != "cdp" {
		return errors.New("浏览器模式必须为 local 或 cdp")
	}
	if c.CDPPort < 0 || c.CDPPort > 65535 {
		return errors.New("CDP 端口必须为 1～65535")
	}
	if c.CDPHost == "" {
		if c.BrowserMode == "cdp" {
			return errors.New("CDP 模式需要填写地址")
		}
		return nil
	}
	if !CDPHostIsURL(c.CDPHost) && c.CDPPort == 0 && c.BrowserMode == "cdp" {
		return errors.New("CDP 模式需要填写 IP 和 1～65535 范围内的端口")
	}
	_, err := CDPEndpoint(c)
	return err
}

// CDPHostIsURL reports whether the configured CDP address is a full URL whose
// scheme and port take precedence over the separate port setting.
func CDPHostIsURL(host string) bool { return strings.Contains(host, "://") }

// CDPEndpoint returns the HTTP(S) base URL for DevTools discovery. A bare IP,
// localhost or domain keeps the legacy http://host:port form; a full http(s)
// URL may carry its own port and a path prefix (e.g. behind a reverse proxy).
func CDPEndpoint(c Config) (*url.URL, error) {
	if !CDPHostIsURL(c.CDPHost) {
		if !validCDPHostname(c.CDPHost) {
			return nil, errors.New("CDP 地址请填写 IP、localhost、域名，或以 http:// / https:// 开头的完整地址")
		}
		port := c.CDPPort
		if port == 0 {
			port = 9222
		}
		return &url.URL{Scheme: "http", Host: net.JoinHostPort(c.CDPHost, strconv.Itoa(port))}, nil
	}
	u, err := url.Parse(c.CDPHost)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" {
		return nil, errors.New("CDP 地址仅支持 http:// 或 https:// 开头的完整地址")
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("CDP 地址不能包含用户名密码、查询参数或 #")
	}
	if !validCDPHostname(u.Hostname()) {
		return nil, errors.New("CDP 地址中的主机名无效")
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return nil, errors.New("CDP 地址中的端口必须为 1～65535")
		}
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host, Path: strings.TrimRight(u.Path, "/")}, nil
}

// CDPEffectivePort is the port actually used to reach the CDP endpoint.
func CDPEffectivePort(c Config) int {
	u, err := CDPEndpoint(c)
	if err != nil {
		return c.CDPPort
	}
	if p, err := strconv.Atoi(u.Port()); err == nil {
		return p
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}

func validCDPHostname(h string) bool {
	if h == "localhost" || net.ParseIP(h) != nil {
		return true
	}
	h = strings.TrimSuffix(h, ".")
	if h == "" || len(h) > 253 {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

// Resolve discovery ourselves: malformed service/management-page responses
// must be errors, and a container's advertised loopback address must not
// replace the configured reachable endpoint. CDP does not use the X proxy.
func browserWebSocket(ctx context.Context, cfg Config) (string, error) {
	if err := ValidateBrowser(cfg); err != nil {
		return "", err
	}
	base, err := CDPEndpoint(cfg)
	if err != nil {
		return "", err
	}
	label := base.String()
	if base.Scheme == "http" && base.Path == "" {
		label = base.Host // legacy IP:port label
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, "GET", base.String()+"/json/version", nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", chromeCheckCause("chrome", fmt.Sprintf("CDP %s /json/version 请求失败：%s", label, browserConnectionReason(err)), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("CDP /json/version 返回 HTTP %d（%s）；请确认 Chrome 调试端口、访问权限及端口映射", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	var info struct {
		WebSocket string `json:"webSocketDebuggerUrl"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info); err != nil {
		var networkErr net.Error
		if errors.As(err, &networkErr) || ctx.Err() != nil {
			return "", chromeCheckCause("chrome", "读取 CDP /json/version 响应失败："+browserConnectionReason(err), err)
		}
		return "", errors.New("CDP 返回无效响应，请填写 Chrome 调试端口而非管理页面端口")
	}
	u, err := url.Parse(info.WebSocket)
	if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" || u.User != nil || !strings.HasPrefix(u.Path, "/devtools/browser/") || len(strings.TrimPrefix(u.Path, "/devtools/browser/")) == 0 {
		return "", errors.New("CDP 响应缺少有效的浏览器 WebSocket 地址")
	}
	// Chrome advertises its own (often loopback, plain ws) address; connect
	// through the configured endpoint instead, keeping any proxy path prefix.
	u.Scheme = "ws"
	if base.Scheme == "https" {
		u.Scheme = "wss"
	}
	u.Host = base.Host
	u.Path = base.Path + u.Path
	u.RawPath = ""
	return u.String(), nil
}

// Report actionable causes without echoing a remote response body, debugger
// URL (which may carry tokens), or local Chrome process output.
func browserConnectionReason(err error) string {
	var networkErr net.Error
	var protocolErr *cdproto.Error
	var certErr *tls.CertificateVerificationError
	var unknownAuthority x509.UnknownAuthorityError
	var hostnameErr x509.HostnameError
	var invalidCert x509.CertificateInvalidError
	var recordErr tls.RecordHeaderError
	switch {
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "对端提前关闭连接，请检查 Chrome 服务和端口映射"
	case errors.Is(err, context.Canceled):
		return "测试已取消"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkErr) && networkErr.Timeout():
		return "连接或响应超时，请检查地址、防火墙及浏览器是否响应"
	case errors.As(err, &certErr), errors.As(err, &unknownAuthority), errors.As(err, &hostnameErr), errors.As(err, &invalidCert):
		return "HTTPS 证书无效或不受信任，请使用受信任 CA 签发且与域名匹配的证书"
	case errors.As(err, &recordErr), strings.Contains(err.Error(), "server gave HTTP response to HTTPS client"):
		return "TLS 握手失败，该端口可能未启用 HTTPS，请检查地址协议"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "连接被拒绝，请确认 Chrome 已启用远程调试并监听该地址和端口"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "网络或主机不可达，请检查 IP、路由及防火墙"
	case errors.As(err, &protocolErr):
		return fmt.Sprintf("CDP 协议错误（%d）；请确认远端支持创建独立浏览器上下文", protocolErr.Code)
	}
	if strings.Contains(err.Error(), "websocket handshake failed") {
		if _, status, found := strings.Cut(err.Error(), `unexpected status "`); found {
			var code int
			if _, e := fmt.Sscanf(status, "%d", &code); e == nil && code >= 100 && code <= 599 {
				return fmt.Sprintf("WebSocket 握手被拒绝（HTTP %d）；请检查调试端口权限及反向代理的 WebSocket 支持", code)
			}
		}
		return "WebSocket 握手响应无效，请检查调试端口及反向代理的 WebSocket 支持"
	}
	return "连接建立或 CDP 会话初始化失败，请检查调试服务及独立浏览器上下文支持"
}

// One owner for allocation and cleanup across diagnostics, CLI collection and
// scheduler reuse. Remote sessions own an isolated browser context, never the
// external process or its existing tabs/cookies. Do not fall back to local.
func newBrowserContext(parent context.Context, cfg Config, useProxy bool) (context.Context, context.CancelFunc, error) {
	if err := ValidateBrowser(cfg); err != nil {
		return nil, nil, err
	}
	if cfg.BrowserMode == "cdp" {
		ws, err := browserWebSocket(parent, cfg)
		if err != nil {
			return nil, nil, err
		}
		alloc, closeAlloc := remote.NewAllocator(parent, ws, remote.NoModifyURL)
		ctx, closeBrowser := chromedp.NewContext(alloc, chromedp.WithNewBrowserContext(), chromedp.WithErrorf(func(string, ...any) {}))
		return ctx, sync.OnceFunc(func() {
			closeBrowser()
			closeAlloc()
			// Unlike NewExecAllocator, remote.NewAllocator's cancel function
			// does not wait. Join its cleanup before releasing session ownership.
			chromedp.FromContext(alloc).Allocator.Wait()
		}), nil
	}
	// Let ExecAllocator own its temporary profile. Passing UserDataDir marks
	// it as caller-owned and disables child-process cleanup and removal retries.
	opts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	opts = append(opts, chromedp.Flag("headless", cfg.Headless), chromedp.Flag("disable-dev-shm-usage", true), chromedp.Flag("disable-quic", true))
	if cfg.ChromePath != "" {
		opts = append(opts, chromedp.ExecPath(cfg.ChromePath))
	}
	var bridge *BrowserProxy
	if useProxy && cfg.Proxy != "" {
		var err error
		bridge, err = StartBrowserProxy(cfg.Proxy)
		if err != nil {
			return nil, nil, chromeCheckError("network", "无法初始化采集代理："+err.Error())
		}
		opts = append(opts, chromedp.ProxyServer(bridge.URL()))
	} else {
		opts = append(opts, chromedp.Flag("no-proxy-server", true))
	}
	alloc, closeAlloc := chromedp.NewExecAllocator(parent, opts...)
	ctx, closeBrowser := chromedp.NewContext(alloc, chromedp.WithErrorf(func(string, ...any) {}))
	return ctx, sync.OnceFunc(func() {
		closeBrowser()
		closeAlloc()
		if bridge != nil {
			bridge.Close()
		}
	}), nil
}

func browserStartError(cfg Config) string {
	if cfg.BrowserMode == "cdp" {
		return "无法连接 CDP 浏览器或创建独立会话；请检查调试端口及浏览器是否支持独立浏览器上下文"
	}
	return "无法启动 Chrome；请检查 chrome_path 和 Chrome 运行环境"
}
