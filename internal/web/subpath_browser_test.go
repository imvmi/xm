package web

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// TestSubPathReverseProxyBrowser loads the app behind a proxy that serves it
// under /xm/ and checks that styles, scripts, login, the API, the service
// worker and the API docs all stay inside the sub-path.
func TestSubPathReverseProxyBrowser(t *testing.T) {
	if os.Getenv("XM_BROWSER_TEST") != "1" {
		t.Skip("offline Chrome sub-path fixture")
	}
	app := testApp(t).Handler()
	var mu sync.Mutex
	var bad []string
	// Record every request that misses the app or escapes the sub-path.
	server := subPathServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		app.ServeHTTP(rec, r)
		if rec.status >= 404 {
			mu.Lock()
			bad = append(bad, r.URL.Path)
			mu.Unlock()
		}
	}))
	outer := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/xm/") {
			mu.Lock()
			bad = append(bad, "outside sub-path: "+r.URL.Path)
			mu.Unlock()
		}
		outer.ServeHTTP(w, r)
	})
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alloc, stopAlloc := chromedp.NewExecAllocator(ctx, chromedp.DefaultExecAllocatorOptions[:]...)
	defer stopAlloc()
	browser, stop := chromedp.NewContext(alloc)
	defer stop()
	eval := func(js string) bool {
		t.Helper()
		v, err := chromedp.Run(browser, chromedp.Evaluate[bool](js, chromedp.EvalAwaitPromise))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	wait := func(js string) {
		t.Helper()
		for !eval(js) {
			select {
			case <-ctx.Done():
				t.Fatal("sub-path timeout", js)
			case <-time.After(25 * time.Millisecond):
			}
		}
	}
	screenshot := func(name string) {
		dir := os.Getenv("XM_SCREENSHOT_DIR")
		if dir == "" {
			return
		}
		if b, err := chromedp.Run(browser, chromedp.CaptureScreenshot()); err == nil {
			_ = os.WriteFile(filepath.Join(dir, name+".png"), b, 0o644)
		}
	}
	if err := chromedp.Do(browser, chromedp.EmulateViewport(1280, 860), chromedp.Navigate(server.URL+"/xm/")); err != nil {
		t.Fatal(err)
	}
	wait(`typeof state!=='undefined' && !!$('username') && getComputedStyle(document.body).fontFamily!==''`)
	// app.css pulls in base.css; the login panel only lays out once both load.
	if !eval(`[...document.styleSheets].length>=10 && [...document.styleSheets].every(s=>{try{return s.cssRules.length>0}catch{return false}})`) {
		t.Fatal("stylesheets did not load under the sub-path")
	}
	password, _ := json.Marshal(testPassword)
	eval(`(()=>{$('username').value='admin';$('password').value=` + string(password) + `;document.querySelector('#login-form button[type="submit"]').click();return true})()`)
	wait(`state.authenticated && !$('app').hidden && $('service-state').textContent.trim()!=='正在连接服务'`)
	wait(`navigator.serviceWorker.getRegistration('./').then(r=>!!r && new URL(r.scope).pathname==='/xm/')`)
	if !eval(`performance.getEntriesByType('resource').every(e=>new URL(e.name).pathname.startsWith('/xm/'))`) {
		names, _ := chromedp.Run(browser, chromedp.Evaluate[string](`performance.getEntriesByType('resource').map(e=>e.name).join(' ')`))
		t.Fatal("request escaped the sub-path:", names)
	}
	screenshot("subpath-home")
	if err := chromedp.Do(browser, chromedp.Navigate(server.URL+"/xm/docs/api")); err != nil {
		t.Fatal(err)
	}
	wait(`document.styleSheets.length>0 && !!document.querySelector('a[href="../#settings/credentials"]') && document.body.innerText.includes('/api/v1/')`)
	if !eval(`new URL(document.querySelector('a[href="../#settings/credentials"]').href).pathname==='/xm/'`) {
		t.Fatal("docs link leaves the sub-path")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bad) > 0 {
		t.Fatal("failed requests:", strings.Join(bad, ", "))
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
