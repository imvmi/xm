package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"xm/internal/archive"
)

// excerptMediaTimeout bounds the media download that follows an excerpt. The
// request keeps the write gate for this long, so a migration cannot start while
// files are being written; anything unfinished can be retried by adding the
// same link again.
const excerptMediaTimeout = 5 * time.Minute

type excerptResult struct {
	ID              string `json:"id"`
	Excerpted       bool   `json:"excerpted"`
	ExcerptedAt     int64  `json:"excerpted_at"`
	MediaDownloaded int    `json:"media_downloaded"`
	MediaFailed     int    `json:"media_failed"`
	Message         string `json:"message,omitempty"`
}

// addExcerpt reads one post by its link and archives it as an excerpt, without
// adding its author to the account list.
func (a *App) addExcerpt(w http.ResponseWriter, r *http.Request) {
	var input struct {
		URL string `json:"url"`
	}
	if !decode(w, r, &input) {
		return
	}
	_, link, err := archive.PostLink(input.URL)
	if err != nil {
		problem(w, 400, err.Error())
		return
	}
	// Share the link resolver's single browser slot.
	if !a.resolving.CompareAndSwap(false, true) {
		problem(w, 409, "正在解析另一条推文，请稍后再试")
		return
	}
	post, err := a.fetchExcerpt(r, link)
	a.resolving.Store(false)
	if err != nil {
		if errors.Is(err, errNoCookies) {
			problem(w, 409, "请先在设置 → 认证中配置有效的 X Cookie")
			return
		}
		resolveProblem(w, r, err)
		return
	}
	at, err := a.store.SaveExcerpt(r.Context(), post)
	if errors.Is(err, archive.ErrPostHidden) {
		problem(w, 409, err.Error())
		return
	}
	if err != nil {
		problem(w, 500, "保存摘录失败，请重试")
		return
	}
	a.invalidateStats()
	result := excerptResult{ID: post.ID, Excerpted: true, ExcerptedAt: at}
	a.downloadExcerptMedia(r, archive.PostTreeIDs(post), &result)
	respond(w, 200, result)
}

var errNoCookies = errors.New("missing X cookies")

func (a *App) fetchExcerpt(r *http.Request, link string) (archive.Post, error) {
	cookies, err := a.store.LoadCookies()
	if err != nil {
		return archive.Post{}, errNoCookies
	}
	ctx, cancel := context.WithTimeout(r.Context(), 80*time.Second)
	defer cancel()
	fetch := a.fetchPost
	if fetch == nil {
		fetch = archive.FetchPost
	}
	return fetch(ctx, a.Config(), cookies, link)
}

func (a *App) downloadExcerptMedia(r *http.Request, ids []string, result *excerptResult) {
	download := a.downloadPostMedia
	if download == nil {
		download = archive.DownloadPostMedia
	}
	// Leaving the page must not abandon a half-written download.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), excerptMediaTimeout)
	defer cancel()
	summary, err := download(ctx, a.store, a.Config(), ids)
	result.MediaDownloaded, result.MediaFailed = summary.Downloaded, summary.Failed
	var mediaErr *archive.MediaDownloadError
	switch {
	case err == nil:
	case errors.As(err, &mediaErr):
		result.Message = "已加入摘录，部分媒体下载失败；再次加入同一链接可重试"
	default:
		result.Message = "已加入摘录，媒体下载未完成；再次加入同一链接可重试"
	}
	if summary.Downloaded > 0 {
		a.invalidateStats()
	}
}

// setExcerpt marks an already archived post, such as a quoted post, or
// removes the mark. Removing keeps the post and its media.
func (a *App) setExcerpt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validPostID(id) {
		problem(w, 400, "无效的推文 ID")
		return
	}
	var input struct {
		Excerpted *bool `json:"excerpted"`
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Excerpted == nil {
		problem(w, 400, "请指定摘录状态")
		return
	}
	at, excerpted, err := a.store.SetExcerpt(r.Context(), id, *input.Excerpted)
	switch {
	case errors.Is(err, archive.ErrPostNotFound):
		problem(w, 404, "推文尚未归档")
		return
	case errors.Is(err, archive.ErrPostHidden):
		problem(w, 409, err.Error())
		return
	case err != nil:
		problem(w, 500, "无法保存摘录，请重试")
		return
	}
	respond(w, 200, excerptResult{ID: id, Excerpted: excerpted, ExcerptedAt: at})
}
