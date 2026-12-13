package web

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"xm/internal/archive"
)

// Version is the release tag this binary was built from. Release builds set it
// with -ldflags "-X xm/internal/web.Version=v1.2.3"; source builds leave it empty.
var Version = ""

// ErrUpdateRestart asks the caller to release every lock and then replace the
// process image with the freshly installed binary (see RestartUpdated).
var ErrUpdateRestart = errors.New("restart with updated binary")

const (
	updateRepository    = "imvmi/xm"
	updateAutoKey       = "update_auto"
	updatePreviousKey   = "update_previous_version"
	updateCheckInterval = 6 * time.Hour
	updateFirstCheck    = 2 * time.Minute
	updateMaxArchive    = 256 << 20
	updateMaxBinary     = 512 << 20
)

// updateIdlePoll is how often a downloaded update rechecks for running tasks.
var updateIdlePoll = 5 * time.Second

// updateAPIBase is a variable only so end-to-end tests can point at a local server.
var updateAPIBase = "https://api.github.com"

// restartPath is the executable to start after an update was installed.
var (
	restartMu   sync.Mutex
	restartPath string
)

type UpdateStatus struct {
	CurrentVersion  string   `json:"current_version"`
	PreviousVersion string   `json:"previous_version,omitempty"`
	Supported       bool     `json:"supported"`
	Unsupported     string   `json:"unsupported_reason,omitempty"`
	AutoUpdate      bool     `json:"auto_update"`
	AutoAllowed     bool     `json:"auto_allowed"`
	LatestVersion   string   `json:"latest_version,omitempty"`
	ReleaseURL      string   `json:"release_url,omitempty"`
	ReleaseNotes    string   `json:"release_notes,omitempty"`
	PublishedAt     string   `json:"published_at,omitempty"`
	Available       bool     `json:"available"`
	CheckedAt       int64    `json:"checked_at,omitempty"`
	Phase           string   `json:"phase"`
	Message         string   `json:"message,omitempty"`
	Error           string   `json:"error,omitempty"`
	WaitingFor      []string `json:"waiting_for,omitempty"`
	Executable      string   `json:"executable,omitempty"`
}

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type releaseInfo struct {
	Tag         string         `json:"tag_name"`
	URL         string         `json:"html_url"`
	Body        string         `json:"body"`
	PublishedAt string         `json:"published_at"`
	Draft       bool           `json:"draft"`
	Prerelease  bool           `json:"prerelease"`
	Assets      []releaseAsset `json:"assets"`
}

type updater struct {
	app *App
	// Overridable in tests.
	apiBase    string
	executable func() (string, error)
	verify     func(ctx context.Context, binary, version string) error
	goos       string
	goarch     string

	mu       sync.Mutex
	status   UpdateStatus
	release  *releaseInfo
	busy     bool
	cancel   context.CancelFunc
	wake     chan struct{}
	restart  chan struct{}
	baseCtx  context.Context
	reserved bool
}

func newUpdater(a *App) *updater {
	return &updater{app: a, apiBase: updateAPIBase, executable: currentExecutable, verify: verifyBinary, goos: runtime.GOOS, goarch: runtime.GOARCH, wake: make(chan struct{}, 1), restart: make(chan struct{}, 1), status: UpdateStatus{Phase: "idle"}}
}

func currentExecutable() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

func (u *updater) assetName() string {
	if u.goos == "windows" {
		return "xm-" + u.goos + "-" + u.goarch + ".zip"
	}
	return "xm-" + u.goos + "-" + u.goarch + ".tar.gz"
}

func (u *updater) binaryName() string {
	if u.goos == "windows" {
		return "xm.exe"
	}
	return "xm"
}

// unsupported explains why this process cannot replace itself, or returns "".
func (u *updater) unsupported() string {
	switch u.goos + "/" + u.goarch {
	case "windows/amd64", "darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64":
	default:
		return "当前系统（" + u.goos + "/" + u.goarch + "）没有对应的发布包"
	}
	if _, err := os.Stat("/.dockerenv"); err == nil && u.goos == "linux" {
		return "检测到在容器中运行，请通过更新镜像升级"
	}
	exe, err := u.executable()
	if err != nil {
		return "无法确定程序文件位置"
	}
	f, err := os.CreateTemp(filepath.Dir(exe), ".xm-update-check-*")
	if err != nil {
		return "程序所在目录不可写（" + filepath.Dir(exe) + "），无法替换程序文件"
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return ""
}

func (u *updater) autoEnabled() bool {
	return state(u.app.store.DB, updateAutoKey) == "1"
}

func (u *updater) Status() UpdateStatus {
	u.mu.Lock()
	s := u.status
	s.WaitingFor = append([]string(nil), s.WaitingFor...)
	u.mu.Unlock()
	s.CurrentVersion = Version
	s.AutoUpdate = u.autoEnabled()
	s.AutoAllowed = Version != ""
	if prev := state(u.app.store.DB, updatePreviousKey); prev != "" && prev != Version {
		s.PreviousVersion = prev
	}
	s.Unsupported = u.unsupported()
	s.Supported = s.Unsupported == ""
	if exe, err := u.executable(); err == nil {
		s.Executable = exe
	}
	if s.LatestVersion != "" {
		s.Available = newerVersion(s.LatestVersion, Version)
	}
	return s
}

func (u *updater) setPhase(phase, message string) {
	u.mu.Lock()
	u.status.Phase = phase
	u.status.Message = message
	if phase != "waiting" {
		u.status.WaitingFor = nil
	}
	if phase != "error" {
		u.status.Error = ""
	}
	u.mu.Unlock()
}

func (u *updater) fail(err error) {
	u.mu.Lock()
	u.status.Phase = "error"
	u.status.Message = ""
	u.status.Error = err.Error()
	u.status.WaitingFor = nil
	u.mu.Unlock()
}

func (u *updater) client(timeout time.Duration) (*http.Client, error) {
	return archive.HTTPClient(u.app.Config().Proxy, timeout)
}

// check fetches the latest published release and records it.
func (u *updater) check(ctx context.Context) (*releaseInfo, error) {
	c, err := u.client(30 * time.Second)
	if err != nil {
		return nil, err
	}
	defer c.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, "GET", u.apiBase+"/repos/"+updateRepository+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "xm-updater")
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接 GitHub：%w", archive.NetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("GitHub 上尚无已发布的版本")
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, errors.New("GitHub API 请求次数超限，请稍后再试")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 返回 HTTP %d", resp.StatusCode)
	}
	var r releaseInfo
	if err = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
		return nil, errors.New("无法解析 GitHub 发布信息")
	}
	if r.Draft || r.Prerelease || parseVersion(r.Tag) == nil {
		return nil, fmt.Errorf("最新发布 %q 不是正式版本号", r.Tag)
	}
	notes := r.Body
	if len(notes) > 4000 {
		notes = notes[:4000] + "…"
	}
	u.mu.Lock()
	u.release = &r
	u.status.LatestVersion = r.Tag
	u.status.ReleaseURL = r.URL
	u.status.ReleaseNotes = strings.ToValidUTF8(notes, "")
	u.status.PublishedAt = r.PublishedAt
	u.status.CheckedAt = time.Now().Unix()
	u.mu.Unlock()
	return &r, nil
}

func (u *updater) findAsset(r *releaseInfo, name string) (releaseAsset, error) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, nil
		}
	}
	return releaseAsset{}, fmt.Errorf("版本 %s 缺少发布文件 %s", r.Tag, name)
}

func (u *updater) download(ctx context.Context, asset releaseAsset, w io.Writer, limit int64) error {
	c, err := u.client(30 * time.Minute)
	if err != nil {
		return err
	}
	defer c.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, "GET", asset.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", "xm-updater")
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("下载 %s 失败：%w", asset.Name, archive.NetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 %s 失败：HTTP %d", asset.Name, resp.StatusCode)
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("下载 %s 中断：%w", asset.Name, archive.NetworkError(err))
	}
	if n > limit {
		return fmt.Errorf("%s 超过大小上限", asset.Name)
	}
	return nil
}

func expectedChecksum(sums []byte, name string) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			if _, err := hex.DecodeString(fields[0]); err != nil || len(fields[0]) != 64 {
				break
			}
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", errors.New("SHA256SUMS 中没有 " + name + " 的校验值")
}

// stage downloads, verifies and extracts the release binary next to the
// running executable. It returns the staged file path.
func (u *updater) stage(ctx context.Context, r *releaseInfo, exe string) (string, error) {
	assetName := u.assetName()
	pkg, err := u.findAsset(r, assetName)
	if err != nil {
		return "", err
	}
	sumsAsset, err := u.findAsset(r, "SHA256SUMS")
	if err != nil {
		return "", err
	}
	var sums bytes.Buffer
	if err = u.download(ctx, sumsAsset, &sums, 64<<10); err != nil {
		return "", err
	}
	want, err := expectedChecksum(sums.Bytes(), assetName)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	archiveFile, err := os.CreateTemp(dir, ".xm-update-*.download")
	if err != nil {
		return "", fmt.Errorf("无法在程序目录写入临时文件：%w", err)
	}
	defer func() {
		archiveFile.Close()
		os.Remove(archiveFile.Name())
	}()
	h := sha256.New()
	if err = u.download(ctx, pkg, io.MultiWriter(archiveFile, h), updateMaxArchive); err != nil {
		return "", err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return "", errors.New("下载文件的 SHA-256 校验失败，已丢弃")
	}
	staged := exe + ".new"
	os.Remove(staged)
	if err = u.extract(archiveFile, staged); err != nil {
		os.Remove(staged)
		return "", err
	}
	if err = u.verify(ctx, staged, r.Tag); err != nil {
		os.Remove(staged)
		return "", err
	}
	return staged, nil
}

func (u *updater) extract(f *os.File, dest string) error {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	var src io.Reader
	want := u.binaryName()
	if u.goos == "windows" {
		info, err := f.Stat()
		if err != nil {
			return err
		}
		zr, err := zip.NewReader(f, info.Size())
		if err != nil {
			return errors.New("发布包不是有效的 ZIP 文件")
		}
		for _, entry := range zr.File {
			if path.Clean(strings.TrimPrefix(entry.Name, "./")) == want {
				rc, err := entry.Open()
				if err != nil {
					return err
				}
				defer rc.Close()
				src = rc
				break
			}
		}
	} else {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return errors.New("发布包不是有效的 tar.gz 文件")
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return errors.New("发布包已损坏")
			}
			if hdr.Typeflag == tar.TypeReg && path.Clean(strings.TrimPrefix(hdr.Name, "./")) == want {
				src = tr
				break
			}
		}
	}
	if src == nil {
		return errors.New("发布包中没有找到 " + want)
	}
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0755)
	if err != nil {
		return fmt.Errorf("无法写入新程序：%w", err)
	}
	n, err := io.Copy(out, io.LimitReader(src, updateMaxBinary+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("解压新程序失败：%w", err)
	}
	if n == 0 || n > updateMaxBinary {
		return errors.New("发布包中的程序大小异常")
	}
	return nil
}

// verifyBinary runs the staged program once to confirm it starts on this
// system and reports the expected version.
func verifyBinary(ctx context.Context, binary, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "version").Output()
	if err != nil {
		return fmt.Errorf("新程序无法在本机运行：%v", err)
	}
	if got := strings.TrimSpace(string(out)); got != version {
		return fmt.Errorf("新程序报告的版本为 %q，与发布版本 %s 不符", got, version)
	}
	return nil
}

// idleBlockers lists what currently prevents a restart.
func (a *App) idleBlockers() []string {
	var blockers []string
	a.scheduler.mu.Lock()
	if a.scheduler.active {
		if a.scheduler.current != "" {
			blockers = append(blockers, "采集任务 @"+a.scheduler.current)
		} else {
			blockers = append(blockers, "采集任务")
		}
	} else if a.scheduler.recovery != nil {
		blockers = append(blockers, "中断任务恢复")
	}
	a.scheduler.mu.Unlock()
	a.migrations.mu.Lock()
	if a.migrations.running || (a.migrations.job != nil && a.migrations.job.Status == "switching") {
		blockers = append(blockers, "数据迁移")
	}
	a.migrations.mu.Unlock()
	if a.maintenance.Load() {
		blockers = append(blockers, "数据维护")
	}
	if a.resolving.Load() {
		blockers = append(blockers, "链接解析")
	}
	return blockers
}

// reserveForUpdate claims the serial collector when nothing is running, so no
// job can start between the idle check and the restart.
func (a *App) reserveForUpdate() []string {
	a.changeMu.Lock()
	defer a.changeMu.Unlock()
	if blockers := a.idleBlockers(); len(blockers) > 0 {
		return blockers
	}
	if a.identityFailure != nil {
		return []string{"账号身份更新"}
	}
	a.scheduler.mu.Lock()
	defer a.scheduler.mu.Unlock()
	if a.scheduler.active {
		return []string{"采集任务"}
	}
	a.scheduler.active = true
	return nil
}

func (a *App) releaseUpdateReservation() {
	a.scheduler.mu.Lock()
	a.scheduler.active = false
	a.scheduler.mu.Unlock()
}

// install runs the full update: check, download, wait until idle, replace and restart.
func (u *updater) install(ctx context.Context, manual bool) (err error) {
	defer func() {
		u.app.updateHold.Store(false)
		u.app.scheduler.Wake()
		u.mu.Lock()
		u.busy = false
		u.cancel = nil
		reserved := u.reserved
		u.reserved = false
		u.mu.Unlock()
		if err != nil {
			if reserved {
				u.app.releaseUpdateReservation()
			}
			if errors.Is(err, context.Canceled) {
				u.setPhase("idle", "已取消更新")
			} else {
				u.fail(err)
				log.Printf("自动更新失败：%v", err)
			}
		}
	}()
	if reason := u.unsupported(); reason != "" {
		return errors.New(reason)
	}
	if !manual && Version == "" {
		return errors.New("源码编译的版本不支持自动更新")
	}
	u.setPhase("checking", "正在检查最新版本")
	r, err := u.check(ctx)
	if err != nil {
		return err
	}
	if !newerVersion(r.Tag, Version) {
		u.setPhase("idle", "已是最新版本")
		return nil
	}
	exe, err := u.executable()
	if err != nil {
		return errors.New("无法确定程序文件位置")
	}
	u.setPhase("downloading", "正在下载 "+r.Tag)
	staged, err := u.stage(ctx, r, exe)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(staged)
		}
	}()
	// Stop starting new jobs at the next boundary; the running job finishes.
	u.app.updateHold.Store(true)
	u.app.scheduler.Wake()
	ticker := time.NewTicker(updateIdlePoll)
	defer ticker.Stop()
	for {
		blockers := u.app.reserveForUpdate()
		if blockers == nil {
			break
		}
		u.mu.Lock()
		u.status.Phase = "waiting"
		u.status.Message = r.Tag + " 已下载并校验，等待正在运行的任务结束后重启"
		u.status.WaitingFor = blockers
		u.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	u.mu.Lock()
	u.reserved = true
	u.mu.Unlock()
	u.setPhase("restarting", "正在安装 "+r.Tag+" 并重启服务")
	if err = replaceExecutable(exe, staged); err != nil {
		return err
	}
	if Version != "" {
		_ = setState(u.app.store.DB, updatePreviousKey, Version)
	}
	restartMu.Lock()
	restartPath = exe
	restartMu.Unlock()
	log.Printf("已安装 %s，正在重启服务", r.Tag)
	select {
	case u.restart <- struct{}{}:
	default:
	}
	return nil
}

// replaceExecutable keeps the running file as <exe>.old and moves the staged
// binary into place. Renaming a running executable works on Unix and Windows.
func replaceExecutable(exe, staged string) error {
	old := exe + ".old"
	_ = os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return fmt.Errorf("无法备份当前程序：%w", err)
	}
	if err := os.Rename(staged, exe); err != nil {
		if restoreErr := os.Rename(old, exe); restoreErr != nil {
			return fmt.Errorf("替换程序失败（%v），且无法恢复原程序，请手动将 %s 改回 %s", err, old, exe)
		}
		return fmt.Errorf("替换程序失败：%w", err)
	}
	return nil
}

// start begins an install in the background unless one is already running.
func (u *updater) start(manual bool) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.busy || u.baseCtx == nil {
		return false
	}
	ctx, cancel := context.WithCancel(u.baseCtx)
	u.busy = true
	u.cancel = cancel
	u.status.Error = ""
	go func() {
		defer cancel()
		_ = u.install(ctx, manual)
	}()
	return true
}

func (u *updater) stop() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.cancel == nil || u.reserved {
		return false
	}
	u.cancel()
	return true
}

// Run checks periodically and installs automatically when enabled.
func (u *updater) Run(ctx context.Context) {
	u.mu.Lock()
	u.baseCtx = ctx
	u.mu.Unlock()
	if exe, err := u.executable(); err == nil {
		// An interrupted download may leave a staged file. <exe>.old is kept as
		// a manual rollback copy until the next update replaces it.
		_ = os.Remove(exe + ".new")
	}
	timer := time.NewTimer(updateFirstCheck)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-u.wake:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
		if u.autoEnabled() && Version != "" {
			u.start(false)
		}
		timer.Reset(updateCheckInterval)
	}
}

func (a *App) updateStatus(w http.ResponseWriter, r *http.Request) {
	respond(w, 200, a.updater.Status())
}

func (a *App) checkUpdate(w http.ResponseWriter, r *http.Request) {
	a.updater.mu.Lock()
	busy := a.updater.busy
	a.updater.mu.Unlock()
	if !busy {
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		if _, err := a.updater.check(ctx); err != nil {
			problem(w, 502, err.Error())
			return
		}
		a.updater.mu.Lock()
		if a.updater.status.Phase == "error" {
			a.updater.status.Phase = "idle"
			a.updater.status.Error = ""
		}
		a.updater.status.Message = ""
		a.updater.mu.Unlock()
	}
	respond(w, 200, a.updater.Status())
}

func (a *App) installUpdate(w http.ResponseWriter, r *http.Request) {
	if reason := a.updater.unsupported(); reason != "" {
		problem(w, 409, reason)
		return
	}
	if !a.updater.start(true) {
		problem(w, 409, "更新已在进行中")
		return
	}
	respond(w, 202, a.updater.Status())
}

func (a *App) cancelUpdate(w http.ResponseWriter, r *http.Request) {
	if !a.updater.stop() {
		problem(w, 409, "当前没有可以取消的更新")
		return
	}
	respond(w, 200, a.updater.Status())
}

func (a *App) saveUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var v struct {
		AutoUpdate *bool `json:"auto_update"`
	}
	if !decode(w, r, &v) {
		return
	}
	if v.AutoUpdate == nil {
		problem(w, 400, "缺少 auto_update")
		return
	}
	value := ""
	if *v.AutoUpdate {
		if Version == "" {
			problem(w, 409, "源码编译的版本不支持自动更新，请使用 GitHub Releases 发布的程序")
			return
		}
		if reason := a.updater.unsupported(); reason != "" {
			problem(w, 409, reason)
			return
		}
		value = "1"
	}
	if err := setState(a.store.DB, updateAutoKey, value); err != nil {
		problem(w, 500, "保存失败")
		return
	}
	if value == "1" {
		select {
		case a.updater.wake <- struct{}{}:
		default:
		}
	}
	respond(w, 200, a.updater.Status())
}

// parseVersion accepts vMAJOR.MINOR.PATCH and returns its numeric parts.
func parseVersion(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out[i] = n
	}
	return out
}

// newerVersion reports whether latest is newer than current. An unknown
// current version (source build) treats any release as newer.
func newerVersion(latest, current string) bool {
	l := parseVersion(latest)
	if l == nil {
		return false
	}
	c := parseVersion(current)
	if c == nil {
		return true
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}
