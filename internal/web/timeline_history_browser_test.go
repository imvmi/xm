package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"xm/internal/archive"
)

func TestTimelineHistoryAndViewerBrowser(t *testing.T) {
	if os.Getenv("XM_BROWSER_TEST") != "1" {
		t.Skip("offline Chrome history fixture")
	}
	a := testApp(t)
	seedLinkedPosts(t, a)
	var posts []archive.Post
	for i := 0; i < 60; i++ {
		posts = append(posts, archive.Post{ID: fmt.Sprint(200 + i), AuthorID: "42", Username: "alice", Text: fmt.Sprintf("第 %d 条\n第二行\n第三行\n第四行", i), CreatedAt: fmt.Sprintf("2026-10-20T08:%02d:00Z", i)})
	}
	if err := a.store.SavePosts("alice", posts); err != nil {
		t.Fatal(err)
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 1600, 900))); err != nil {
		t.Fatal(err)
	}
	seedCachedMedia(t, a, "950", "photo", ".png", picture.Bytes())
	seedCachedMedia(t, a, "951", "photo", ".png", picture.Bytes())
	cfg := a.Config()
	cfg.TimelinePageSize = 10
	if err := a.saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a.Handler())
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
			t.Fatal(js, err)
		}
		return v
	}
	do := func(js string) {
		t.Helper()
		eval(`(()=>{` + js + `;return true})()`)
	}
	wait := func(js string) {
		t.Helper()
		until := time.Now().Add(7 * time.Second)
		for !eval(js) {
			if time.Now().After(until) {
				detail, _ := chromedp.Run(browser, chromedp.Evaluate[string](`JSON.stringify({at:window.at,home:window.homeID,returning:galleryReturning,hash:location.hash,history:history.state,id:historyEntryID,view:state.view,focus:state.focusPost,loading:state.postsLoading,scroll:scrollY,offset:state.offset,search:$('search').value,open:$('image-dialog').open,index:imageIndex,zoom:galleryZoom})`))
				t.Fatal("UI timeout", js, detail)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	mouse := func(kind input.DispatchMouseEventType, x, y float64, opts ...chromedp.MouseOption) {
		t.Helper()
		if err := chromedp.Do(browser, chromedp.MouseEvent(kind, x, y, opts...)); err != nil {
			t.Fatal(err)
		}
	}
	if err := chromedp.Do(browser, chromedp.EmulateViewport(1280, 900), chromedp.Navigate(server.URL)); err != nil {
		t.Fatal(err)
	}
	password, _ := json.Marshal(testPassword)
	wait(`typeof saveTimelineEntry==='function'`)
	do(`$('username').value='admin';$('password').value=` + string(password) + `;document.querySelector('#login-form button[type=submit]').click()`)
	wait(`state.authenticated&&!state.postsLoading&&state.offset===10`)

	// Browser back from a post deep in the list keeps every page and the position.
	do(`(async()=>{while(state.offset<40)await loadMorePosts();document.querySelector('#posts>[data-post-id="235"]').scrollIntoView({block:'center'});window.before={y:scrollY,n:state.postIDs.size};window.mark=document.querySelector('#posts>[data-post-id="235"]');})()`)
	wait(`window.before&&!state.postsLoading&&scrollY>1000`)
	do(`window.before={y:scrollY,n:state.postIDs.size};window.mark.querySelector('.post-text').click()`)
	wait(`state.focusPost==='235'&&!state.postsLoading&&!threadRepliesLoading`)
	do(`history.back()`)
	wait(`!state.focusPost&&state.postIDs.size>=window.before.n&&Math.abs(scrollY-window.before.y)<3`)
	if !eval(`document.querySelector('#posts>[data-post-id="235"]')===window.mark`) {
		t.Fatal("list was rebuilt instead of kept")
	}
	// The in-page button and forward navigation behave the same.
	do(`window.mark.querySelector('.post-text').click()`)
	wait(`state.focusPost==='235'&&!threadRepliesLoading&&!state.postsLoading`)
	do(`$('post-detail-back').click()`)
	wait(`!state.focusPost&&Math.abs(scrollY-window.before.y)<3`)

	// Bookmarking on the detail page shows on the kept list.
	do(`window.mark.querySelector('.post-text').click()`)
	wait(`state.focusPost==='235'&&!threadRepliesLoading&&!state.postsLoading`)
	do(`document.querySelector('.thread-current [data-bookmark-id]').click()`)
	wait(`document.querySelector('.thread-current .bookmark-button.bookmarked')`)
	do(`history.back()`)
	wait(`!state.focusPost&&document.querySelector('#posts>[data-post-id="235"] .bookmark-button.bookmarked')&&Math.abs(scrollY-window.before.y)<3`)

	// Deleting a post drops kept lists: the list is read again, as far down.
	do(`document.querySelector('#posts>[data-post-id="236"] .post-text').click()`)
	wait(`state.focusPost==='236'&&!threadRepliesLoading&&!state.postsLoading`)
	do(`postDeleteID='236';postDeleteReplies=false;deletePost()`)
	wait(`!state.focusPost&&state.view==='home'&&!restoringEntryID&&!state.postsLoading&&state.offset>=window.before.n-1`)
	if !eval(`!document.querySelector('[data-post-id="236"]')&&scrollY>1000`) {
		t.Fatal("deleted post still listed or position lost")
	}

	// Leaving for settings and returning by the navigation keeps the search.
	do(`$('search').value='第二行';$('kind-filter').value='text';refreshPosts()`)
	wait(`!state.postsLoading&&state.postsQuery===timelineQueryKey()`)
	do(`document.querySelector('nav a[href="#settings"]').click()`)
	wait(`state.view==='settings'`)
	do(`document.querySelector('nav a[href="#home"]').click()`)
	wait(`state.view==='home'&&$('search').value==='第二行'&&$('kind-filter').value==='text'&&state.postIDs.size>0`)
	do(`$('search').value='';$('kind-filter').value='';refreshPosts()`)
	wait(`!state.postsLoading&&state.offset>=10`)

	// The navigation link returns to the top, then refreshes.
	do(`window.scrollTo(0,300);window.homeID=historyEntryID;document.querySelector('nav a[href="#home"]').click()`)
	wait(`scrollY===0&&history.state.xm===window.homeID`)

	// Links: real address, archived account, topic search and back.
	do(`document.querySelector('#posts>[data-post-id="900"]').scrollIntoView({block:'center'})`)
	if !eval(`(()=>{const links=[...document.querySelectorAll('[data-post-id="900"] .post-text a')];return links.map(a=>a.getAttribute('href')).join(' ')==='https://example.com/article #user/bob https://x.com/stranger #home'&&links[0].textContent==='example.com/article'})()`) {
		t.Fatal("post links not resolved")
	}
	do(`document.querySelector('[data-post-id="900"] [data-topic]').click()`)
	wait(`$('search').value==='#归档'&&!state.postsLoading&&state.postIDs.size===2&&state.postIDs.has('800')&&history.state.xm===historyEntryID`)
	do(`history.back()`)
	wait(`$('search').value===''&&state.postIDs.size>=10&&history.state.xm===window.homeID`)
	do(`history.forward()`)
	wait(`$('search').value==='#归档'&&state.postIDs.size===2`)
	do(`history.back()`)
	wait(`$('search').value===''&&history.state.xm===window.homeID`)

	// Reposts name the original author and can be hidden, also after a reload.
	if !eval(`(()=>{const card=document.querySelector('[data-post-id="901"]');return card.querySelector('.repost-line').textContent.includes('Alice 转推了')&&card.querySelector('.timeline-author').textContent.includes('原作者')&&card.querySelector('.post-text').textContent==='原作者写的正文'})()`) {
		t.Fatal("repost does not show its original author")
	}
	do(`$('hide-reposts').click()`)
	wait(`!state.postsLoading&&state.postIDs.size>=10&&!document.querySelector('[data-post-id="901"]')&&$('hide-reposts').getAttribute('aria-pressed')==='true'`)
	do(`$('home-tab-bookmarks').click()`)
	wait(`state.timelineTab==='bookmarks'&&$('hide-reposts').hidden&&!$('timeline-panel').inert`)
	do(`$('home-tab-all').click()`)
	wait(`state.timelineTab===''&&!state.postsLoading&&!$('timeline-panel').inert&&!$('hide-reposts').hidden`)
	do(`$('hide-reposts').click()`)
	wait(`!state.postsLoading&&document.querySelector('[data-post-id="901"]')`)

	// Back closes the picture and stays on the page; closing it leaves no entry.
	do(`window.scrollTo({top:150,behavior:'instant'});window.at=scrollY;document.querySelector('[data-image]').click()`)
	wait(`$('image-dialog').open&&history.state.xmViewer&&$('large-image').naturalWidth===1600`)
	do(`history.back()`)
	wait(`!$('image-dialog').open&&!history.state.xmViewer&&state.view==='home'&&scrollY===window.at&&history.state.xm===window.homeID`)
	do(`history.forward()`)
	wait(`!history.state.xmViewer&&!galleryReturning&&!$('image-dialog').open`)
	do(`document.querySelector('[data-image]').click()`)
	wait(`$('image-dialog').open&&history.state.xmViewer&&$('large-image').naturalWidth===1600`)
	if eval(`matchMedia('(hover:hover) and (pointer:fine)').matches`) {
		if !eval(`['image-close','image-zoom','image-prev','image-next'].every(id=>$(id).offsetWidth>=44)&&$('image-prev').disabled&&!$('image-next').disabled`) {
			t.Fatal("desktop viewer controls missing")
		}
	}
	do(`$('image-next').click()`)
	wait(`imageIndex===1&&!galleryBusy&&!$('image-prev').disabled&&$('large-image').naturalWidth===1600`)

	// Double-click zooms around the pointer, dragging pans, the next slide resets.
	mouse(chromedp.MousePressed, 700, 450, chromedp.ButtonLeft, chromedp.ClickCount(1))
	mouse(chromedp.MouseReleased, 700, 450, chromedp.ButtonLeft, chromedp.ClickCount(1))
	mouse(chromedp.MousePressed, 700, 450, chromedp.ButtonLeft, chromedp.ClickCount(2))
	mouse(chromedp.MouseReleased, 700, 450, chromedp.ButtonLeft, chromedp.ClickCount(2))
	wait(`galleryZoom===2&&$('image-dialog').open&&$('image-zoom').getAttribute('aria-pressed')==='true'`)
	do(`window.panBefore=galleryPanX`)
	mouse(chromedp.MousePressed, 700, 450, chromedp.ButtonLeft)
	mouse(chromedp.MouseMoved, 600, 450, chromedp.ButtonLeft)
	mouse(chromedp.MouseReleased, 600, 450, chromedp.ButtonLeft)
	wait(`galleryPanX===window.panBefore-100&&imageIndex===1&&!galleryBusy`)
	do(`$('large-image').dispatchEvent(new WheelEvent('wheel',{deltaY:-120,bubbles:true,cancelable:true,clientX:640,clientY:450}))`)
	wait(`galleryZoom>2.4`)
	do(`$('image-dialog').dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowLeft'}))`)
	wait(`imageIndex===0&&!galleryBusy&&galleryZoom===1&&!$('large-image').style.transform&&$('large-image').naturalWidth===1600`)
	// A click beside the picture closes it.
	mouse(chromedp.MousePressed, 640, 20, chromedp.ButtonLeft)
	mouse(chromedp.MouseReleased, 640, 20, chromedp.ButtonLeft)
	wait(`!$('image-dialog').open&&!history.state.xmViewer&&scrollY===window.at`)

	// Logging out forgets everything that was kept.
	do(`document.querySelector('nav a[href="#settings"]').click()`)
	wait(`state.view==='settings'&&timelineSnapshots.size>0`)
	do(`showLogin()`)
	if !eval(`timelineSnapshots.size===0`) {
		t.Fatal("kept timelines survived logout")
	}
}
