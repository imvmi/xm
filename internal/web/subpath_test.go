package web

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// rootAbsoluteURL matches same-origin URLs that start at the server root. They
// break when a reverse proxy serves XM under a sub-path such as /xm/, so the
// frontend must use paths relative to the page instead.
var rootAbsoluteURL = regexp.MustCompile("(?:href|src|action)=\\\\?\"/[^/\"]|[\"'`]/(?:assets|media|avatars|docs|healthz|offline\\.html|sw\\.js|manifest\\.webmanifest|api)\\b|[\"'`]/#")

func TestStaticFrontendUsesRelativeURLs(t *testing.T) {
	err := fs.WalkDir(static, "static", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !(strings.HasSuffix(path, ".html") || strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".css") || strings.HasSuffix(path, ".webmanifest")) {
			return err
		}
		b, err := static.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(b)
		for _, loc := range rootAbsoluteURL.FindAllStringIndex(text, -1) {
			// api('/posts') etc. are relative to the API helper, not the server root.
			if prefix := text[max(0, loc[0]-4):loc[0]]; prefix == "api(" {
				continue
			}
			line := strings.Count(text[:loc[0]], "\n") + 1
			t.Errorf("%s:%d uses a root-absolute URL %q; use a relative path so sub-path reverse proxies work", path, line, text[loc[0]:loc[1]])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

var pageURL = regexp.MustCompile(`(?:href|src)="([^"#:]+)"`)

// subPathServer mimics `location /xm/ { proxy_pass http://xm/; }`.
func subPathServer(handler http.Handler) *httptest.Server {
	mux := http.NewServeMux()
	mux.Handle("/xm/", http.StripPrefix("/xm", handler))
	return httptest.NewServer(mux)
}

func TestSubPathReverseProxyResources(t *testing.T) {
	for name, handler := range map[string]http.Handler{"app": testApp(t).Handler(), "setup": setupFixture(t).Handler()} {
		t.Run(name, func(t *testing.T) {
			server := subPathServer(handler)
			defer server.Close()
			client := server.Client()
			get := func(raw string) string {
				t.Helper()
				res, err := client.Get(raw)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				b := new(strings.Builder)
				_, _ = io.Copy(b, res.Body)
				if res.StatusCode != 200 {
					t.Fatalf("GET %s: %d", raw, res.StatusCode)
				}
				return b.String()
			}
			pages := []string{"/xm/", "/xm/offline.html"}
			if name == "app" {
				pages = append(pages, "/xm/docs/api")
			}
			for _, page := range pages {
				base, _ := url.Parse(server.URL + page)
				body := get(base.String())
				matches := pageURL.FindAllStringSubmatch(body, -1)
				if len(matches) == 0 {
					t.Fatalf("%s: no resources found", page)
				}
				for _, m := range matches {
					target, err := base.Parse(m[1])
					if err != nil {
						t.Fatal(err)
					}
					if !strings.HasPrefix(target.Path, "/xm/") {
						t.Fatalf("%s: %q resolves outside the sub-path: %s", page, m[1], target.Path)
					}
					get(target.String())
				}
			}
			// The worker and the API docs fetch these relative to their own location.
			get(server.URL + "/xm/sw.js")
			get(server.URL + "/xm/healthz")
			if name == "app" {
				get(server.URL + "/xm/docs/api/openapi.json")
			}
		})
	}
}
