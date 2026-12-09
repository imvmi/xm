package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"xm/internal/archive"
)

func TestTimelinePullBrowser(t *testing.T) {
	if os.Getenv("XM_BROWSER_TEST") != "1" {
		t.Skip("offline Chrome timeline pull fixture")
	}
	a := testApp(t)
	if err := a.store.SavePosts("alice", []archive.Post{
		{ID: "100", Username: "alice", Text: "收藏的推文"},
		{ID: "101", Username: "alice", Text: "另一条推文"},
		{ID: "102", Username: "alice", Text: "回复", ReplyTo: "100"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.DB.Exec("INSERT INTO post_bookmarks(post_id,created_at) VALUES('100',123)"); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	var fail atomic.Bool
	var hold atomic.Bool
	handler := a.Handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/posts" {
			requests.Add(1)
			for hold.Load() {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(10 * time.Millisecond):
				}
			}
			if fail.Load() {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(503)
				fmt.Fprint(w, `{"error":"测试离线"}`)
				return
			}
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	alloc, stopAlloc := chromedp.NewExecAllocator(ctx, chromedp.DefaultExecAllocatorOptions[:]...)
	defer stopAlloc()
	browser, stop := chromedp.NewContext(alloc)
	defer stop()
	eval := func(js string) bool {
		t.Helper()
		v, err := chromedp.Run(browser, chromedp.Evaluate[bool]("Boolean("+js+")"))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	wait := func(js string) {
		t.Helper()
		deadline := time.Now().Add(7 * time.Second)
		for !eval(js) {
			if time.Now().After(deadline) {
				detail, _ := chromedp.Run(browser, chromedp.Evaluate[string](`JSON.stringify({tab:state.timelineTab,view:state.view,loading:state.postsLoading,hash:location.hash,inert:$('timeline-panel').inert,transform:getComputedStyle($('timeline-panel')).transform,posts:[...state.postIDs],phase:$("timeline-pull").dataset.phase,scrollY,target:document.elementFromPoint(200,420)?.outerHTML.slice(0,200),events:window.pullEvents?.slice(-12)})`))
				t.Fatal("timeline pull timeout", js, detail)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	touch := func(kind input.DispatchTouchEventType, x, y float64) {
		t.Helper()
		if err := chromedp.Do(browser, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
			points := []*input.TouchPoint{}
			if kind != input.DispatchTouchEventTypeTouchEnd && kind != input.DispatchTouchEventTypeTouchCancel {
				points = append(points, &input.TouchPoint{X: x, Y: y})
			}
			_, err := cdp.Call(ctx, target, input.DispatchTouchEvent, input.DispatchTouchEventParams{Type: kind, TouchPoints: points})
			return err
		})); err != nil {
			t.Fatal(err)
		}
	}

	if err := chromedp.Do(browser, chromedp.EmulateViewport(390, 844), chromedp.Navigate(server.URL)); err != nil {
		t.Fatal(err)
	}
	wait(`typeof cancelTimelinePull==='function'`)
	password, _ := json.Marshal(testPassword)
	eval(`(()=>{$('username').value='admin';$('password').value=` + string(password) + `;document.querySelector('#login-form button[type=submit]').click();return true})()`)
	wait(`state.authenticated&&!state.postsLoading&&state.postIDs.size===2`)
	screenshot := func(name string) {
		t.Helper()
		if dir := os.Getenv("XM_UI_SCREENSHOT_DIR"); dir != "" {
			b, err := chromedp.Run(browser, chromedp.CaptureScreenshot())
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name+".png"), b, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	eval(`(()=>{window.pullEvents=[];for(const type of ['touchstart','touchmove','touchend','touchcancel'])document.addEventListener(type,e=>pullEvents.push({type:e.type,cancelable:e.cancelable,phase:$('timeline-pull').dataset.phase,y:e.touches[0]?.clientY,target:e.target.tagName}),{passive:true});return true})()`)
	start := func() {
		t.Helper()
		eval(`(()=>{window.scrollTo({top:0,behavior:'instant'});return true})()`)
		wait(`scrollY===0&&$('timeline-pull').dataset.phase==='idle'`)
		touch(input.DispatchTouchEventTypeTouchStart, 200, 420)
	}
	pull := func() {
		t.Helper()
		start()
		touch(input.DispatchTouchEventTypeTouchMove, 200, 470)
		touch(input.DispatchTouchEventTypeTouchMove, 200, 600)
		wait(`$('timeline-pull').dataset.phase==='ready'&&scrollY===0`)
	}
	// Short pulls and cancelled gestures never issue a read.
	before := requests.Load()
	start()
	touch(input.DispatchTouchEventTypeTouchMove, 200, 470)
	touch(input.DispatchTouchEventTypeTouchEnd, 200, 470)
	wait(`$('timeline-pull').dataset.phase==='idle'`)
	pull()
	touch(input.DispatchTouchEventTypeTouchCancel, 200, 600)
	wait(`$('timeline-pull').dataset.phase==='idle'`)
	if requests.Load() != before {
		t.Fatal("short/cancelled pull refreshed")
	}
	// Mobile web: keep old cards during the request and allow only one request.
	if err := a.store.SavePosts("alice", []archive.Post{{ID: "103", Username: "alice", Text: "刚归档的推文"}}); err != nil {
		t.Fatal(err)
	}
	hold.Store(true)
	defer hold.Store(false)
	pull()
	screenshot("mobile-pull-ready")
	touch(input.DispatchTouchEventTypeTouchEnd, 200, 600)
	wait(`$('timeline-pull').dataset.phase==='refreshing'&&state.postsLoading&&state.postIDs.size===2`)
	screenshot("mobile-pull-refreshing")
	touch(input.DispatchTouchEventTypeTouchStart, 200, 420)
	touch(input.DispatchTouchEventTypeTouchMove, 200, 600)
	touch(input.DispatchTouchEventTypeTouchEnd, 200, 600)
	if requests.Load() != before+1 {
		t.Fatalf("expected one refresh, got %d", requests.Load()-before)
	}
	hold.Store(false)
	wait(`$('timeline-pull').dataset.phase==='success'&&state.postIDs.has('103')&&!state.postsLoading`)
	wait(`$('timeline-pull').dataset.phase==='idle'`)
	// PWA iOS fallback uses exactly the same gesture and preserves the bookmark tab.
	eval(`(()=>{Object.defineProperty(navigator,'standalone',{value:true,configurable:true});window.dispatchEvent(new Event('resize'));$('home-tab-bookmarks').click();return true})()`)
	wait(`state.timelineTab==='bookmarks'&&!state.postsLoading&&!$('timeline-panel').inert&&!document.querySelector('.timeline-sliding')&&state.postIDs.size===1`)
	before = requests.Load()
	pull()
	touch(input.DispatchTouchEventTypeTouchEnd, 200, 600)
	wait(`$('timeline-pull').dataset.phase==='success'&&state.timelineTab==='bookmarks'&&state.postIDs.has('100')`)
	screenshot("pwa-pull-success")
	if requests.Load() != before+1 {
		t.Fatal("PWA pull did not make one request")
	}
	wait(`$('timeline-pull').dataset.phase==='idle'`)
	// A failed refresh leaves cards in place, displays failure, and can be retried.
	fail.Store(true)
	pull()
	touch(input.DispatchTouchEventTypeTouchEnd, 200, 600)
	wait(`$('timeline-pull').dataset.phase==='error'&&state.postsError&&state.postIDs.has('100')&&$('posts').children.length===1`)
	fail.Store(false)
	wait(`$('timeline-pull').dataset.phase==='idle'`)
	pull()
	touch(input.DispatchTouchEventTypeTouchEnd, 200, 600)
	wait(`$('timeline-pull').dataset.phase==='success'&&!state.postsError`)
	// Wait for the collapse transition to finish; otherwise scroll anchoring
	// shifts the scroll position below while the indicator is still shrinking.
	wait(`$('timeline-pull').dataset.phase==='idle'&&$('timeline-pull').offsetHeight===0`)
	// Pulling away from document top is ordinary scrolling, never refreshing.
	eval(`(()=>{$('posts').style.paddingBottom='1600px';window.scrollTo({top:500,behavior:'instant'});return true})()`)
	wait(`scrollY===500`)
	before = requests.Load()
	touch(input.DispatchTouchEventTypeTouchStart, 200, 420)
	touch(input.DispatchTouchEventTypeTouchMove, 200, 600)
	touch(input.DispatchTouchEventTypeTouchEnd, 200, 600)
	if requests.Load() != before || !eval(`$('timeline-pull').dataset.phase==='idle'`) {
		t.Fatal("pull away from top refreshed")
	}
	// Let the native scroll/fling finish before starting a separate pull.
	time.Sleep(500 * time.Millisecond)
	eval(`(()=>{$('posts').style.paddingBottom='';window.scrollTo({top:0,behavior:'instant'});return true})()`)
	// Leaving the timeline invalidates the pending refresh and its status UI.
	hold.Store(true)
	pull()
	touch(input.DispatchTouchEventTypeTouchEnd, 200, 600)
	wait(`$('timeline-pull').dataset.phase==='refreshing'`)
	eval(`(()=>{location.hash='resolve';return true})()`)
	wait(`state.view==='resolve'&&$('timeline-pull').dataset.phase==='idle'`)
	hold.Store(false)
	if !eval(`getComputedStyle(document.documentElement).overscrollBehaviorY==='auto'`) {
		t.Fatal("native scrolling override escaped timeline")
	}
}
