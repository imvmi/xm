package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"xm/internal/archive"
)

func (a *App) externalResolveMedia(w http.ResponseWriter, r *http.Request, _ apiCredential) {
	a.resolveMedia(w, r)
}

func (a *App) resolveMedia(w http.ResponseWriter, r *http.Request) {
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
	// Bound Chrome resource use without queuing jobs or writing scheduler state.
	if !a.resolving.CompareAndSwap(false, true) {
		problem(w, 409, "正在解析另一条推文，请稍后再试")
		return
	}
	defer a.resolving.Store(false)
	cookies, err := a.store.LoadCookies()
	if err != nil {
		problem(w, 409, "请先在设置 → 认证中配置有效的 X Cookie")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 80*time.Second)
	defer cancel()
	resolve := a.resolvePost
	if resolve == nil {
		resolve = archive.ResolvePost
	}
	result, err := resolve(ctx, a.Config(), cookies, link)
	if err != nil {
		resolveProblem(w, r, err)
		return
	}
	respond(w, 200, result)
}

// resolveProblem maps a single-post browser read failure to an HTTP answer.
func resolveProblem(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return
	}
	code, message := http.StatusBadGateway, err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		code, message = 504, "解析超时，请检查服务器网络或稍后重试"
	case archive.FailureKind(err) == "auth":
		code = 409 // X login failure must not log out the XM admin session.
	case archive.FailureKind(err) == "rate":
		code = 429
	case archive.FailureKind(err) == "access":
		code = 404
	}
	problem(w, code, message)
}
