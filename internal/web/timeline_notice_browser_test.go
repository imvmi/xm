package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"xm/internal/archive"
)

func TestTimelineSearchNewPostsAndReadPositionBrowser(t *testing.T) {
	if os.Getenv("XM_BROWSER_TEST") != "1" {
		t.Skip("offline Chrome new-post fixture")
	}
	a := testApp(t)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.Local)
	id := func(hours int) string { return postIDAt(base.Add(time.Duration(hours) * time.Hour).UnixMilli()) }
	save := func(from, to int, text string) {
		t.Helper()
		var posts []archive.Post
		for i := from; i < to; i++ {
			posts = append(posts, archive.Post{ID: id(i), Username: "alice", Text: fmt.Sprintf("%s %d\n第二行\n第三行\n第四行", text, i), CreatedAt: base.Add(time.Duration(i) * time.Hour).UTC().Format(time.RFC3339)})
		}
		if err := a.store.SavePosts("alice", posts); err != nil {
			t.Fatal(err)
		}
	}
	save(0, 60, "旧推文")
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
				detail, _ := chromedp.Run(browser, chromedp.Evaluate[string](`JSON.stringify({view:state.view,tab:state.timelineTab,loading:state.postsLoading,scroll:scrollY,offset:state.offset,ids:state.postIDs.size,newPosts,readPositions,readMarkerID,readReturnPending,key:timelineQueryKey(),query:state.postsQuery,count:$('result-count').textContent})`))
				t.Fatal("UI timeout", js, detail)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if err := chromedp.Do(browser, chromedp.EmulateViewport(390, 844), chromedp.Navigate(server.URL)); err != nil {
		t.Fatal(err)
	}
	password, _ := json.Marshal(testPassword)
	wait(`typeof checkNewPosts==='function'`)
	do(`$('username').value='admin';$('password').value=` + string(password) + `;document.querySelector('#login-form button[type=submit]').click()`)
	wait(`state.authenticated&&!state.postsLoading&&state.postIDs.size===10`)
	if !eval(`$('timeline-notice').hidden&&!document.querySelector('.read-marker')&&readPositions.all===` + "'" + id(59) + "'") {
		t.Fatal("first visit should only remember its newest post")
	}

	// New posts are announced, not inserted; opening them marks the old top.
	save(60, 63, "新推文")
	wait(`(void checkNewPosts(),$('new-posts').offsetWidth>0)&&$('new-posts').textContent==='有 3 条新动态'&&state.postIDs.size===10`)
	do(`$('new-posts').click()`)
	wait(`!state.postsLoading&&$('new-posts').hidden&&document.querySelector('#posts>article').dataset.postId==='` + id(62) + `'`)
	wait(`scrollY===0&&document.querySelector('.read-marker')?.nextElementSibling.dataset.postId==='` + id(59) + `'&&$('read-return').hidden`)
	do(`void checkNewPosts()`)
	wait(`!newPostsChecking`)
	if !eval(`$('timeline-notice').hidden`) {
		t.Fatal("shown posts announced again")
	}

	// A reload after reading further down offers the way back there.
	do(`(async()=>{while(state.offset<40)await loadMorePosts();window.scrollTo({top:scrollY+document.querySelector('#posts>[data-post-id="` + id(30) + `"]').getBoundingClientRect().top-90,behavior:'instant'})})()`)
	wait(`JSON.parse(localStorage.getItem('xm-read-position')).all==='` + id(30) + `'`)
	if err := chromedp.Do(browser, chromedp.Navigate(server.URL+"/?again")); err != nil {
		t.Fatal(err)
	}
	wait(`typeof checkNewPosts==='function'&&state.authenticated&&!state.postsLoading&&$('read-return').offsetWidth>0`)
	if !eval(`scrollY===0&&$('new-posts').hidden&&readPositions.all==='` + id(30) + `'`) {
		t.Fatal("opening the page lost the reading position")
	}
	do(`$('read-return').click()`)
	wait(`$('timeline-notice').hidden&&!readReturnBusy&&scrollY>1000&&document.querySelector('.read-marker')`)
	if !eval(`(()=>{const m=document.querySelector('.read-marker'),y=m.getBoundingClientRect().top;return m.nextElementSibling.dataset.postId==='` + id(30) + `'&&y>50&&y<200})()`) {
		t.Fatal("did not return to the marked post")
	}

	// Opening new posts from further down keeps a way back to that place.
	save(63, 66, "更新的推文")
	wait(`(void checkNewPosts(),$('new-posts').textContent==='有 3 条新动态')&&!$('new-posts').hidden`)
	do(`$('new-posts').click()`)
	wait(`!state.postsLoading&&scrollY===0&&state.postIDs.has('` + id(65) + `')&&$('new-posts').hidden&&!$('read-return').hidden`)

	// Several terms in any order, highlighted, limited to one local day.
	do(`window.scrollTo({top:0,behavior:'instant'});$('search').value='第三行 旧推文';$('search').dispatchEvent(new Event('input'))`)
	wait(`!state.postsLoading&&state.postsQuery===timelineQueryKey()&&state.postIDs.size>=10`)
	if !eval(`$('timeline-notice').hidden&&!document.querySelector('.read-marker')&&[...document.querySelectorAll('#posts>article:first-of-type mark')].map(m=>m.textContent).join()==='旧推文,第三行'`) {
		t.Fatal("search terms are not highlighted")
	}
	do(`$('date-filter').click();$('date-from').value='2026-10-02';$('date-to').value='2026-10-02';$('date-to').dispatchEvent(new Event('change'))`)
	wait(`!state.postsLoading&&state.postsQuery===timelineQueryKey()&&state.postIDs.size===10`)
	do(`(async()=>{while(state.hasMore)await loadMorePosts()})()`)
	wait(`!state.postsLoading&&state.postsQuery===timelineQueryKey()&&!state.hasMore&&state.postIDs.size===24`)
	if !eval(`state.postIDs.has('` + id(12) + `')&&state.postIDs.has('` + id(35) + `')&&$('date-filter').classList.contains('active')&&!$('date-range').hidden&&document.documentElement.scrollWidth<=innerWidth`) {
		t.Fatal("date range does not match the local day")
	}
	// Dates come back with the rest of the list, and can be cleared.
	do(`document.querySelector('nav a[href="#settings"]').click()`)
	wait(`state.view==='settings'`)
	do(`history.back()`)
	wait(`state.view==='home'&&$('date-from').value==='2026-10-02'&&state.postIDs.size===24&&!$('date-range').hidden`)
	do(`$('date-clear').click()`)
	wait(`!state.postsLoading&&$('date-from').value===''&&$('date-range').hidden&&!$('date-filter').classList.contains('active')&&state.hasMore`)
	if !eval(`readPositions.all==='` + id(30) + `'||readPositions.all>'` + id(30) + `'`) {
		t.Fatal("search moved the reading position")
	}
}
