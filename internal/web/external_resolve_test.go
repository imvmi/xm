package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"xm/internal/archive"
)

func resolverCredential() apiCredentialInput {
	in := fullTestCredential()
	in.Scopes = []string{"media:resolve"}
	in.Accounts = nil
	return in
}

func databaseChanges(t *testing.T, a *App) int64 {
	t.Helper()
	var n int64
	if err := a.store.DB.DB.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAPIResolveReadOnlyAndContract(t *testing.T) {
	a := testApp(t)
	c, secret := createTestCredential(t, a, resolverCredential())
	if c.AllAccounts || len(c.Accounts) != 0 {
		t.Fatal("resolver-only key granted archive access")
	}
	if err := a.store.SaveCookies(archive.Cookies{AuthToken: "fixture-auth", CSRF: "fixture-csrf"}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	a.resolvePost = func(ctx context.Context, cfg archive.Config, cookies archive.Cookies, link string) (archive.ResolvedPost, error) {
		calls++
		if link != "https://x.com/i/status/123" || cookies.AuthToken != "fixture-auth" || cookies.CSRF != "fixture-csrf" || cfg.DataDir != a.Config().DataDir {
			t.Error("resolver configuration mismatch")
		}
		if deadline, exists := ctx.Deadline(); !exists || time.Until(deadline) > 80*time.Second {
			t.Error("unbounded resolver")
		}
		return archive.ResolvedPost{ID: "123", Username: "outside_archive_scope", Media: []archive.ResolvedMedia{{ID: "v", Kind: "video", URL: "https://video.twimg.com/test.mp4", Variants: []archive.MediaVariant{{URL: "https://video.twimg.com/test.mp4", Bitrate: 2176000}}}}, Quote: &archive.ResolvedPost{ID: "122", Media: []archive.ResolvedMedia{}}}, nil
	}
	before := databaseChanges(t, a)
	input := map[string]string{"url": "https://twitter.com/someone/status/123?s=20"}
	// Even a supplied idempotency key must not store or replay resolution results.
	for i := 0; i < 2; i++ {
		w := apiTestRequest(a, secret, "POST", "/api/v1/resolve", input, "optional-key")
		ok(t, w, 200)
		var post archive.ResolvedPost
		if err := json.Unmarshal(w.Body.Bytes(), &post); err != nil {
			t.Fatal(err)
		}
		if post.ID != "123" || len(post.Media) != 1 || post.Media[0].URL != "https://video.twimg.com/test.mp4" || post.Quote == nil || post.Quote.Media == nil {
			t.Fatal("invalid response", w.Body)
		}
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Request-ID") == "" || w.Header().Get("Idempotency-Replayed") != "" {
			t.Fatal("invalid response headers", w.Header())
		}
		for _, value := range []string{secret, "fixture-auth", "fixture-csrf", "secret_hash"} {
			if strings.Contains(w.Body.String(), value) {
				t.Fatal("response leaked credentials")
			}
		}
	}
	if calls != 2 || databaseChanges(t, a) != before {
		t.Fatal("resolver persisted or replayed data")
	}
	stored, err := a.apiCredential(c.ID)
	if err != nil || stored.LastUsedAt != 0 {
		t.Fatal("resolver wrote credential usage", err)
	}
	assertCleanupCount(t, a, "collection_jobs", 0)
	assertCleanupCount(t, a, "api_idempotency", 0)
	ok(t, apiTestRequest(a, secret, "GET", "/api/v1/accounts", nil, ""), 403)
}

func TestAPIResolveAuthValidationAndErrors(t *testing.T) {
	a := testApp(t)
	in := resolverCredential()
	c, secret := createTestCredential(t, a, in)
	b := login(t, a)
	input := map[string]string{"url": "https://x.com/example/status/123"}
	call := func(key string, input any) *httptest.ResponseRecorder {
		return apiTestRequest(a, key, "POST", "/api/v1/resolve", input, "")
	}
	check := func(w *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		ok(t, w, status)
		var result struct {
			Error struct {
				Code, Message string
				RequestID     string `json:"request_id"`
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Error.Code != code || result.Error.Message == "" || result.Error.RequestID == "" {
			t.Fatal("wrong error envelope", w.Body, err)
		}
	}
	before := databaseChanges(t, a)
	check(call("", input), 401, "invalid_credential")
	check(b.request("POST", "/api/v1/resolve", input, "http://localhost", true), 401, "invalid_credential")
	check(call(secret, input), 409, "conflict") // No configured X login.
	check(call(secret, map[string]string{"url": "https://evil.test/status/123"}), 400, "invalid_request")
	check(call(secret, map[string]string{"url": input["url"], "auth_token": "caller-cookie"}), 400, "invalid_request")
	if databaseChanges(t, a) != before {
		t.Fatal("rejected request wrote data")
	}
	if err := a.store.SaveCookies(archive.Cookies{AuthToken: "fixture-auth", CSRF: "fixture-csrf"}); err != nil {
		t.Fatal(err)
	}
	before = databaseChanges(t, a)
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{&archive.Failure{Kind: "auth", Message: "登录失效"}, 409, "conflict"},
		{&archive.Failure{Kind: "rate", Message: "上游限流"}, 429, "rate_limited"},
		{&archive.Failure{Kind: "access", Message: "推文不可访问"}, 404, "not_found"},
		{context.DeadlineExceeded, 504, "query_timeout"},
		{errors.New("proxy setup failed: fixture-private-connection"), 502, "upstream_error"},
	} {
		a.resolvePost = func(context.Context, archive.Config, archive.Cookies, string) (archive.ResolvedPost, error) {
			return archive.ResolvedPost{}, tc.err
		}
		w := call(secret, input)
		check(w, tc.status, tc.code)
		if strings.Contains(w.Body.String(), "fixture-private-connection") {
			t.Fatal("upstream error exposed internal connection details")
		}
	}
	a.maintenance.Store(true)
	check(call(secret, input), 503, "maintenance")
	a.maintenance.Store(false)
	a.writeGate.Lock()
	w := call(secret, input)
	a.writeGate.Unlock()
	check(w, 503, "maintenance")
	if databaseChanges(t, a) != before {
		t.Fatal("failure wrote data")
	}
	// Existing archive keys (including the old bundled media grant) get no new access.
	for _, scopes := range [][]string{{"media:download"}, {"media:read"}} {
		old := fullTestCredential()
		old.Scopes = scopes
		_, oldSecret := createTestCredential(t, a, old)
		check(call(oldSecret, input), 403, "insufficient_scope")
	}
	in.Enabled = false
	ok(t, b.request("PATCH", "/api/credentials/"+c.ID, in, "http://localhost", true), 200)
	check(call(secret, input), 401, "invalid_credential")
	in.Enabled = true
	ok(t, b.request("PATCH", "/api/credentials/"+c.ID, in, "http://localhost", true), 200)
	// Mixing account operations into a resolver-only key still requires an account scope.
	in.Scopes = append(in.Scopes, "accounts:read")
	ok(t, b.request("PATCH", "/api/credentials/"+c.ID, in, "http://localhost", true), 400)
	if _, err := a.store.DB.Exec("UPDATE api_credentials SET expires_at=? WHERE id=?", time.Now().Unix()-1, c.ID); err != nil {
		t.Fatal(err)
	}
	check(call(secret, input), 401, "invalid_credential")
}

func TestAPIResolveLimitBusyAndRevocation(t *testing.T) {
	a := testApp(t)
	in := resolverCredential()
	in.RequestLimit = 1
	_, limited := createTestCredential(t, a, in)
	c, secret := createTestCredential(t, a, resolverCredential())
	b := login(t, a)
	if err := a.store.SaveCookies(archive.Cookies{AuthToken: "fixture-auth", CSRF: "fixture-csrf"}); err != nil {
		t.Fatal(err)
	}
	input := map[string]string{"url": "https://x.com/example/status/123"}
	a.resolvePost = func(context.Context, archive.Config, archive.Cookies, string) (archive.ResolvedPost, error) {
		return archive.ResolvedPost{Media: []archive.ResolvedMedia{}}, nil
	}
	ok(t, apiTestRequest(a, limited, "POST", "/api/v1/resolve", input, ""), 200)
	// Seed the current window to avoid a minute-boundary flake.
	a.api.limitMu.Lock()
	limitedID, _, _ := strings.Cut(strings.TrimPrefix(limited, "xm_"), ".")
	a.api.windows[limitedID] = apiWindow{minute: time.Now().Unix() / 60, requests: 1}
	a.api.limitMu.Unlock()
	w := apiTestRequest(a, limited, "POST", "/api/v1/resolve", input, "")
	ok(t, w, 429)
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("missing retry hint")
	}
	started := make(chan struct{})
	a.resolvePost = func(ctx context.Context, _ archive.Config, _ archive.Cookies, _ string) (archive.ResolvedPost, error) {
		close(started)
		<-ctx.Done()
		return archive.ResolvedPost{}, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest("POST", "http://localhost/api/v1/resolve", strings.NewReader(`{"url":"https://x.com/example/status/123"}`)).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	done := make(chan struct{})
	go func() { defer close(done); a.Handler().ServeHTTP(httptest.NewRecorder(), req) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("resolver not started")
	}
	ok(t, apiTestRequest(a, secret, "POST", "/api/v1/resolve", input, ""), 409)
	ok(t, b.request("POST", "/api/resolve", input, "http://localhost", true), 409)
	// A slow resolution must not block revocation or other credential edits.
	revoked := make(chan *httptest.ResponseRecorder, 1)
	go func() { revoked <- b.request("DELETE", "/api/credentials/"+c.ID, nil, "http://localhost", true) }()
	select {
	case w := <-revoked:
		ok(t, w, 200)
	case <-time.After(3 * time.Second):
		cancel()
		<-done
		t.Fatal("resolver blocked revocation")
	}
	ok(t, apiTestRequest(a, secret, "POST", "/api/v1/resolve", input, ""), 401)
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("resolver did not cancel")
	}
	if a.resolving.Load() {
		t.Fatal("resolver slot not released")
	}
	a.api.limitMu.Lock()
	tasks := a.api.windows[c.ID].tasks
	a.api.limitMu.Unlock()
	if tasks != 0 {
		t.Fatal("resolution consumed task quota")
	}
}

func TestAPIResolveOpenAPI(t *testing.T) {
	spec := externalOpenAPI()
	op := spec["paths"].(map[string]any)["/api/v1/resolve"].(map[string]any)["post"].(map[string]any)
	if op["x-scope"] != "media:resolve" {
		t.Fatal("wrong scope")
	}
	for _, param := range op["parameters"].([]any) {
		if param.(map[string]any)["name"] == "Idempotency-Key" {
			t.Fatal("resolution requires idempotency")
		}
	}
	body := op["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	if body["required"].([]string)[0] != "url" || body["additionalProperties"] != false {
		t.Fatal("wrong input contract")
	}
	responses := op["responses"].(map[string]any)
	if responses["200"] == nil || responses["502"] == nil || responses["504"] == nil {
		t.Fatal("missing responses")
	}
	schemas := spec["components"].(map[string]any)["schemas"].(map[string]any)
	post := schemas["ResolvedPost"].(map[string]any)["properties"].(map[string]any)
	if post["quote"].(map[string]string)["$ref"] != "#/components/schemas/ResolvedPost" || post["media"].(map[string]any)["items"].(map[string]string)["$ref"] != "#/components/schemas/ResolvedMedia" {
		t.Fatal("wrong nested post schema")
	}
	media := schemas["ResolvedMedia"].(map[string]any)["properties"].(map[string]any)
	if media["variants"].(map[string]any)["items"].(map[string]string)["$ref"] != "#/components/schemas/MediaVariant" {
		t.Fatal("wrong variant schema")
	}
}
