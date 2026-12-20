package archive

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// ResolvePost uses an isolated, short-lived browser session. No Store, save
// callback, request-budget persistence or scheduler participates in this path.
func ResolvePost(parent context.Context, cfg Config, cookies Cookies, link string) (ResolvedPost, error) {
	return resolvePost(parent, cfg, cookies, link, nil)
}

// FetchPost reads one post through the same browser path as the link
// resolver, but returns it in archive form so it can be saved.
func FetchPost(parent context.Context, cfg Config, cookies Cookies, link string) (Post, error) {
	return fetchPost(parent, cfg, cookies, link, nil)
}

func resolvePost(parent context.Context, cfg Config, cookies Cookies, link string, setup func(context.Context) error) (ResolvedPost, error) {
	p, err := fetchPost(parent, cfg, cookies, link, setup)
	if err != nil {
		return ResolvedPost{}, err
	}
	return resolvedPost(p), nil
}

func fetchPost(parent context.Context, cfg Config, cookies Cookies, link string, setup func(context.Context) error) (Post, error) {
	id, targetURL, err := PostLink(link)
	if err != nil {
		return Post{}, err
	}
	ctx, cancel := context.WithTimeout(parent, 75*time.Second)
	defer cancel()
	browser, closeBrowser, err := newBrowserContext(ctx, cfg, true)
	if err != nil {
		return Post{}, err
	}
	defer closeBrowser()
	err = chromedp.Do(browser, chromedp.Func(func(c context.Context, t *chromedp.Target) error {
		total, resource := int64(32<<20), int64(20<<20)
		if _, err := cdp.Call(c, t, network.Enable, network.EnableParams{MaxTotalBufferSize: &total, MaxResourceBufferSize: &resource}); err != nil {
			return resolverSetupFailure("启用网络监听", err)
		}
		if _, err := cdp.Call(c, t, network.SetCacheDisabled, network.SetCacheDisabledParams{CacheDisabled: true}); err != nil {
			return resolverSetupFailure("禁用浏览器缓存", err)
		}
		// The resolver only reads metadata. Do not download media into Chrome's
		// cache while visiting the post; previews are loaded by the user's browser.
		if err := blockResolverMedia(c, t); err != nil {
			return resolverSetupFailure("阻止媒体下载", err)
		}
		for _, v := range []struct{ name, value string }{{"auth_token", cookies.AuthToken}, {"ct0", cookies.CSRF}} {
			secure, httpOnly := true, v.name == "auth_token"
			if _, err := cdp.Call(c, t, network.SetCookie, network.SetCookieParams{Name: v.name, Value: v.value, Domain: ".x.com", Path: "/", Secure: &secure, HTTPOnly: &httpOnly}); err != nil {
				return resolverSetupFailure("设置 X 登录 Cookie", err)
			}
		}
		return nil
	}))
	if err != nil {
		if ctx.Err() != nil {
			return Post{}, ctx.Err()
		}
		if FailureKind(err) == "browser_setup" {
			return Post{}, err
		}
		return Post{}, fmt.Errorf("%s：%s", browserStartError(cfg), browserConnectionReason(err))
	}
	if setup != nil {
		if err := setup(browser); err != nil {
			return Post{}, err
		}
	}
	type outcome struct {
		post Post
		err  error
	}
	results := make(chan outcome, 1)
	responses := chromedp.Events(browser, network.ResponseReceived)
	var reading atomic.Bool
	go func() {
		for e, err := range responses {
			if err != nil {
				return
			}
			if e.Response == nil {
				continue
			}
			op := operation(e.Response.URL)
			_, _, subject := requestSubject(e.Response.URL)
			if (op != "TweetDetail" && op != "TweetResultByRestId") || subject != id || !reading.CompareAndSwap(false, true) {
				continue
			}
			var out outcome
			switch e.Response.Status {
			case 401:
				out.err = fail("auth", "X 登录已失效，请在设置中更新 Cookie")
			case 429:
				out.err = fail("rate", "X 请求限流，请稍后再试")
			default:
				if e.Response.Status != 200 && e.Response.Status != 403 && e.Response.Status != 404 {
					out.err = errors.New("X 暂时无法返回推文，请稍后再试")
				}
			}
			if out.err == nil {
				readCtx, cancelRead := context.WithTimeout(browser, 15*time.Second)
				for {
					var data []byte
					err := chromedp.Do(readCtx, chromedp.Func(func(c context.Context, t *chromedp.Target) error {
						body, err := cdp.Call(c, t, network.GetResponseBody, network.GetResponseBodyParams{RequestID: e.RequestID})
						data = body.Body
						return err
					}))
					if err == nil {
						out.post, out.err = ParseDetailPost(data, id)
						break
					}
					select {
					case <-readCtx.Done():
						out.err = errors.New("读取推文响应超时，请重新解析")
					case <-time.After(150 * time.Millisecond):
						continue
					}
					break
				}
				cancelRead()
			}
			select {
			case results <- out:
			case <-browser.Done():
			}
			return
		}
	}()
	if err := navigateChromeDocument(browser, targetURL); err != nil {
		if ctx.Err() != nil {
			return Post{}, ctx.Err()
		}
		return Post{}, errors.New("无法打开 X 推文，请检查服务器网络与代理")
	}
	// Surface login redirects while waiting; do not require a specific sidebar
	// layout when the authenticated detail response is already available.
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case result := <-results:
			if ctx.Err() != nil {
				return Post{}, ctx.Err()
			}
			return result.post, result.err
		case <-ctx.Done():
			return Post{}, ctx.Err()
		case <-browser.Done():
			if ctx.Err() != nil {
				return Post{}, ctx.Err()
			}
			return Post{}, errors.New("解析浏览器连接已中断，请重试")
		case <-ticker.C:
			login, _ := chromedp.Run(browser, chromedp.Evaluate[bool](`location.pathname.startsWith('/i/flow/login') || location.pathname.startsWith('/account/access')`))
			if login {
				return Post{}, fail("auth", "X 登录已失效或需要验证，请在设置中更新 Cookie")
			}
		}
	}
}

// Older Chrome requires the legacy `urls` parameter; newer versions use
// `urlPatterns`. Retry only a parameter-schema error, never connection errors.
// Both paths must successfully block downloads before navigating to X.
func blockResolverMedia(ctx context.Context, session cdp.Session) error {
	urls := []string{"https://pbs.twimg.com/*", "https://video.twimg.com/*", "https://video-s.twimg.com/*"}
	patterns := make([]*network.BlockPattern, 0, len(urls))
	for _, url := range urls {
		patterns = append(patterns, &network.BlockPattern{URLPattern: url, Block: true})
	}
	_, err := cdp.Call(ctx, session, network.SetBlockedURLs, network.SetBlockedURLsParams{URLPatterns: patterns})
	var protocolErr *cdproto.Error
	if !errors.As(err, &protocolErr) || protocolErr.Code != -32602 {
		return err
	}
	// The generated current protocol no longer exposes the legacy field.
	type legacyParams struct {
		URLs []string `json:"urls"`
	}
	_, err = cdp.Call(ctx, session, cdp.Command[legacyParams, cdp.Empty]{Method: network.CommandSetBlockedURLs}, legacyParams{URLs: urls})
	return err
}

func resolverSetupFailure(step string, err error) error {
	reason := browserConnectionReason(err)
	var protocolErr *cdproto.Error
	if errors.As(err, &protocolErr) {
		reason = fmt.Sprintf("CDP 指令被拒绝（错误码 %d），请检查浏览器版本及协议兼容性", protocolErr.Code)
	}
	return fail("browser_setup", "解析浏览器初始化失败（"+step+"）："+reason)
}
