package web

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"xm/internal/archive"
)

func TestResolveMediaReadOnlyAndAuth(t *testing.T) {
	a := testApp(t)
	b := login(t, a)
	input := map[string]string{"url": "https://twitter.com/alice/status/123?s=20"}
	ok(t, (&browserClient{t: t, a: a}).request("POST", "/api/resolve", input, "http://localhost", false), 401)
	ok(t, b.request("POST", "/api/resolve", input, "http://localhost", false), 403)
	ok(t, b.request("POST", "/api/resolve", input, "https://evil.test", true), 403)
	ok(t, b.request("POST", "/api/resolve", input, "http://localhost", true), 409)
	if err := a.store.SaveCookies(archive.Cookies{AuthToken: "fixture-auth", CSRF: "fixture-csrf"}); err != nil {
		t.Fatal(err)
	}
	called := 0
	a.resolvePost = func(ctx context.Context, cfg archive.Config, cookies archive.Cookies, link string) (archive.ResolvedPost, error) {
		called++
		if link != "https://x.com/i/status/123" || cookies.AuthToken != "fixture-auth" || cfg.Proxy != a.Config().Proxy {
			t.Error("resolver did not receive canonical URL and saved environment")
		}
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 80*time.Second {
			t.Error("resolver deadline absent or unbounded")
		}
		return archive.ResolvedPost{ID: "123", Media: []archive.ResolvedMedia{{Kind: "video", URL: "https://video.twimg.com/test.mp4"}}}, nil
	}
	changes := func() int64 {
		if a.store.DB.Dialect != "sqlite" {
			return 0
		}
		var n int64
		if err := a.store.DB.DB.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := changes()
	w := b.request("POST", "/api/resolve", input, "http://localhost", true)
	ok(t, w, 200)
	if called != 1 || !strings.Contains(w.Body.String(), "https://video.twimg.com/test.mp4") || strings.Contains(w.Body.String(), "fixture-auth") || strings.Contains(w.Body.String(), "/media/") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("unexpected resolver response", w.Body)
	}
	if changes() != before {
		t.Fatal("resolving media wrote to the database")
	}
	ok(t, b.request("POST", "/api/resolve", map[string]string{"url": "https://evil.test/status/123"}, "http://localhost", true), 400)
	if called != 1 {
		t.Fatal("invalid link reached Chrome")
	}
	for _, tc := range []struct {
		err  error
		code int
	}{{&archive.Failure{Kind: "auth", Message: "登录失效"}, 409}, {&archive.Failure{Kind: "rate", Message: "限流"}, 429}, {&archive.Failure{Kind: "access", Message: "无权访问"}, 404}, {context.DeadlineExceeded, 504}, {errors.New("网络异常"), 502}} {
		a.resolvePost = func(context.Context, archive.Config, archive.Cookies, string) (archive.ResolvedPost, error) {
			return archive.ResolvedPost{}, tc.err
		}
		ok(t, b.request("POST", "/api/resolve", input, "http://localhost", true), tc.code)
		if changes() != before {
			t.Fatal("resolver error wrote to the database")
		}
	}
}

func TestResolveMediaCancellationAndBusy(t *testing.T) {
	a := testApp(t)
	b := login(t, a)
	if err := a.store.SaveCookies(archive.Cookies{AuthToken: "fixture-auth", CSRF: "fixture-csrf"}); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	a.resolvePost = func(ctx context.Context, _ archive.Config, _ archive.Cookies, _ string) (archive.ResolvedPost, error) {
		close(started)
		<-ctx.Done()
		return archive.ResolvedPost{}, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := httptest.NewRequest("POST", "http://localhost/api/resolve", strings.NewReader(`{"url":"https://x.com/a/status/123"}`)).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://localhost")
	r.Header.Set("X-CSRF-Token", b.csrf)
	r.AddCookie(b.cookie)
	done := make(chan struct{})
	go func() { defer close(done); a.Handler().ServeHTTP(httptest.NewRecorder(), r) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("resolver did not start")
	}
	ok(t, b.request("POST", "/api/resolve", map[string]string{"url": "https://x.com/a/status/123"}, "http://localhost", true), 409)
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("resolver did not cancel")
	}
	if a.resolving.Load() {
		t.Fatal("cancellation retained resolver slot")
	}
}
