package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	cdppage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"xm/internal/archive"
)

func TestMediaResolverBrowser(t *testing.T) {
	if os.Getenv("XM_BROWSER_TEST") != "1" {
		t.Skip("offline resolver UI fixture")
	}
	a := testApp(t)
	if err := a.store.SaveCookies(archive.Cookies{AuthToken: "fixture-auth", CSRF: "fixture-csrf"}); err != nil {
		t.Fatal(err)
	}
	started, canceled := make(chan struct{}, 4), make(chan struct{}, 4)
	a.resolvePost = func(ctx context.Context, _ archive.Config, _ archive.Cookies, link string) (archive.ResolvedPost, error) {
		if link == "https://x.com/i/status/999" {
			started <- struct{}{}
			<-ctx.Done()
			canceled <- struct{}{}
			return archive.ResolvedPost{}, ctx.Err()
		}
		if link == "https://x.com/i/status/404" {
			return archive.ResolvedPost{}, &archive.Failure{Kind: "access", Message: "推文已删除或无权访问"}
		}
		if link == "https://x.com/i/status/100" {
			return archive.ResolvedPost{ID: "100", Username: "alice", Text: "只有文字的推文", Media: []archive.ResolvedMedia{}}, nil
		}
		return archive.ResolvedPost{ID: "123", Username: "fieldnotes", Name: "山野来信", Text: "傍晚沿着山路走了一段。云层散开时，远处的山脊刚好被照亮。", Media: []archive.ResolvedMedia{
			{Kind: "photo", URL: "https://pbs.twimg.com/media/fixture.jpg?name=orig", Width: 2048, Height: 1365},
			{Kind: "video", URL: "https://video.twimg.com/1280x720/high.mp4", PreviewURL: "https://pbs.twimg.com/media/fixture.jpg", DurationMS: 12500, Width: 1280, Height: 720, Variants: []archive.MediaVariant{{URL: "https://video.twimg.com/1280x720/high.mp4", Bitrate: 2000000}, {URL: "https://video.twimg.com/640x360/low.mp4", Bitrate: 256000}}},
		}}, nil
	}
	server := httptest.NewServer(a.Handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alloc, closeAlloc := chromedp.NewExecAllocator(ctx, chromedp.DefaultExecAllocatorOptions[:]...)
	defer closeAlloc()
	browser, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	if err := chromedp.Do(browser, chromedp.Func(func(c context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(c, target, fetch.Enable, fetch.EnableParams{Patterns: []*fetch.RequestPattern{{URLPattern: "https://*.twimg.com/*"}}})
		return err
	})); err != nil {
		t.Fatal(err)
	}
	requests := chromedp.Events(browser, fetch.RequestPaused)
	go func() {
		for event, err := range requests {
			if err != nil {
				return
			}
			_ = chromedp.Do(browser, chromedp.Func(func(c context.Context, target *chromedp.Target) error {
				_, err := cdp.Call(c, target, fetch.FulfillRequest, fetch.FulfillRequestParams{RequestID: event.RequestID, ResponseCode: 200, ResponseHeaders: []*fetch.HeaderEntry{{Name: "Content-Type", Value: "image/svg+xml"}}, Body: []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="600" height="400"><rect width="600" height="400" fill="#cfdfdf"/><circle cx="430" cy="90" r="35" fill="#fff2ce"/><path d="M0 320 170 140 340 310 500 110 600 230V400H0Z" fill="#7e9f9a"/><path d="M0 330 130 240 300 350 460 260 600 320V400H0Z" fill="#4e7771"/></svg>`)})
				return err
			}))
		}
	}()
	eval := func(js string) bool {
		t.Helper()
		v, err := chromedp.Run(browser, chromedp.Evaluate[bool](js))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	wait := func(js string) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for !eval(js) {
			if time.Now().After(deadline) {
				t.Fatal("UI timeout", js)
			}
			time.Sleep(30 * time.Millisecond)
		}
	}
	if err := chromedp.Do(browser, chromedp.Navigate(server.URL)); err != nil {
		t.Fatal(err)
	}
	wait(`typeof resetMediaResolver==='function'`)
	password, _ := json.Marshal(testPassword)
	eval(`(()=>{$('username').value='admin';$('password').value=` + string(password) + `;document.querySelector('#login-form button[type=submit]').click();return true})()`)
	wait(`state.authenticated&&!state.postsLoading`)
	if !eval(`!!$('open-resolve')&&!$('refresh-home')&&$('open-resolve').getAttribute('href')==='#resolve'`) {
		t.Fatal("home link entry missing")
	}
	eval(`(()=>{$('open-resolve').click();return true})()`)
	wait(`state.view==='resolve'&&!$('view-resolve').hidden`)
	submit := func(id string) {
		t.Helper()
		eval(`(()=>{$('resolve-url').value='https://x.com/alice/status/` + id + `';$('resolve-form').requestSubmit();return true})()`)
	}
	submit("123")
	wait(`!$('resolve-result').hidden&&!mediaResolverController`)
	if !eval(`$('resolve-posts').querySelectorAll('.resolve-media-card').length===2&&$('resolve-posts').querySelector('[data-resolve-url]').value==='https://pbs.twimg.com/media/fixture.jpg?name=orig'`) {
		t.Fatal("direct URL cards missing")
	}
	eval(`(()=>{const s=$('resolve-posts').querySelector('select');s.selectedIndex=1;s.dispatchEvent(new Event('change',{bubbles:true}));return true})()`)
	if !eval(`$('resolve-posts').querySelectorAll('[data-resolve-url]')[1].value==='https://video.twimg.com/640x360/low.mp4'&&$('resolve-posts').querySelector('video').getAttribute('src')==='https://video.twimg.com/640x360/low.mp4'`) {
		t.Fatal("variant selection failed")
	}
	eval(`(()=>{window.resolverCopied='';Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async text=>{window.resolverCopied=text}}});$('resolve-copy-all').click();return true})()`)
	wait(`window.resolverCopied.includes('https://video.twimg.com/640x360/low.mp4')`)
	for _, width := range []int64{1280, 390, 320} {
		if err := chromedp.Do(browser, chromedp.EmulateViewport(width, 900)); err != nil {
			t.Fatal(err)
		}
		for _, theme := range []string{"light", "dark"} {
			eval(`(()=>{applyArchiveTheme('` + theme + `');return true})()`)
			if !eval(`document.documentElement.scrollWidth<=innerWidth+1 && [...document.querySelectorAll('#view-resolve input,#view-resolve textarea,#view-resolve select,#view-resolve button')].filter(el=>el.getClientRects().length).every(el=>el.getBoundingClientRect().right<=innerWidth+1)`) {
				t.Fatal("resolver overflow", width, theme)
			}
			if dir := os.Getenv("XM_RESOLVE_SCREENSHOT_DIR"); dir != "" && width != 320 {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				err := chromedp.Do(browser, chromedp.Func(func(c context.Context, target *chromedp.Target) error {
					image, err := cdp.Call(c, target, cdppage.CaptureScreenshot, cdppage.CaptureScreenshotParams{Format: cdppage.CaptureScreenshotFormatPng})
					if err != nil {
						return err
					}
					return os.WriteFile(filepath.Join(dir, fmt.Sprintf("resolver-%d-%s.png", width, theme)), image.Data, 0600)
				}))
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	submit("100")
	wait(`!mediaResolverController&&$('resolve-posts').textContent.includes('没有图片')`)
	if !eval(`$('resolve-copy-all').hidden`) {
		t.Fatal("empty media copy button visible")
	}
	submit("404")
	wait(`!mediaResolverController&&!$('resolve-error').hidden`)
	if !eval(`$('resolve-url').value.endsWith('/404')&&$('resolve-result').hidden`) {
		t.Fatal("failed request retained stale media or lost input")
	}
	expect := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatal("request cancellation not propagated")
		}
	}
	submit("999")
	expect(started)
	eval(`(()=>{$('resolve-cancel').click();return true})()`)
	expect(canceled)
	wait(`!mediaResolverController`)
	submit("999")
	expect(started)
	eval(`(()=>{location.hash='home';return true})()`)
	expect(canceled)
	wait(`state.view==='home'&&!state.postsLoading`)
	if !eval(`$('resolve-url').value===''&&$('resolve-posts').childElementCount===0`) {
		t.Fatal("leaving resolver retained transient data")
	}
	eval(`(()=>{location.hash='resolve';return true})()`)
	wait(`state.view==='resolve'`)
	submit("123")
	wait(`!mediaResolverController&&!$('resolve-result').hidden`)
	eval(`(()=>{$('logout').click();return true})()`)
	wait(`!state.authenticated`)
	if !eval(`$('resolve-posts').childElementCount===0&&$('resolve-url').value===''`) {
		t.Fatal("logout retained resolver data")
	}
}
