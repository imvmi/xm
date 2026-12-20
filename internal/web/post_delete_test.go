package web

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"xm/internal/archive"
)

func TestDeletePostHidesTextAndRemovesMedia(t *testing.T) {
	a := testApp(t)
	b := login(t, a)
	target := archive.Post{ID: "100", AuthorID: "1", Username: "alice", Text: "remove me", Assets: []archive.Asset{{ID: "m1", Kind: "photo", URL: "https://pbs.twimg.com/media/a.jpg"}}}
	quoting := archive.Post{ID: "200", AuthorID: "1", Username: "alice", Text: "quoting", QuoteID: "100", Quote: &target}
	reply := archive.Post{ID: "300", AuthorID: "2", Username: "bob", Text: "reply", ReplyTo: "100"}
	if err := a.store.SavePosts("alice", []archive.Post{target, quoting, reply}); err != nil {
		t.Fatal(err)
	}
	putTestBookmark(t, a, "100", 1)
	dataDir := a.Config().DataDir
	rel := "media/users/alice_1/deleted.jpg"
	if err := os.MkdirAll(filepath.Join(dataDir, "media/users/alice_1"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, filepath.FromSlash(rel)), []byte("jpg"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.DB.Exec("UPDATE media SET status='done',local_path=?,bytes=3,sha256=? WHERE post_id='100'", rel, "aa"); err != nil {
		t.Fatal(err)
	}

	ok(t, b.request("DELETE", "/api/posts/bad", nil, "http://localhost", true), 400)
	ok(t, b.request("DELETE", "/api/posts/999", nil, "http://localhost", true), 404)
	ok(t, b.request("DELETE", "/api/posts/100", nil, "http://localhost", false), 403)
	response := b.request("DELETE", "/api/posts/100", nil, "http://localhost", true)
	ok(t, response, 200)
	var result struct {
		Removed int `json:"media_removed"`
		Failed  int `json:"media_failed"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Removed != 1 || result.Failed != 0 {
		t.Fatal("unexpected delete result", err, response.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dataDir, filepath.FromSlash(rel))); !os.IsNotExist(err) {
		t.Fatal("media file was not removed", err)
	}
	var status, path string
	if err := a.store.DB.QueryRow("SELECT status,local_path FROM media WHERE post_id='100'").Scan(&status, &path); err != nil || status != "deleted" || path != "" {
		t.Fatal("media row not marked deleted", err, status, path)
	}
	// Deleting again is idempotent.
	ok(t, b.request("DELETE", "/api/posts/100", nil, "http://localhost", true), 200)

	ok(t, b.request("GET", "/api/posts/100", nil, "http://localhost", true), 404)
	ok(t, b.request("GET", "/api/posts/100/replies", nil, "http://localhost", true), 404)
	ok(t, b.request("GET", "/api/posts/100/context", nil, "http://localhost", true), 404)
	ok(t, b.request("GET", "/media/100/m1", nil, "http://localhost", true), 404)

	for _, target := range []string{"", "alice"} {
		page, err := listPosts(context.Background(), a.store.DB, target, "", "", "", 0, 20)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range page.Items {
			if p.ID == "100" {
				t.Fatal("hidden post listed in timeline", target)
			}
			if p.ID == "200" && (!p.QuoteDeleted || p.Quote != nil) {
				t.Fatal("quote of deleted post should be a placeholder", p)
			}
		}
	}
	search, err := listPosts(context.Background(), a.store.DB, "alice", "remove me", "", "", 0, 20)
	if err != nil || search.Total != 0 {
		t.Fatal("search matched deleted text", err, search.Total)
	}
	bookmarks, err := listPosts(context.Background(), a.store.DB, "", "", "", "bookmarks", 0, 20)
	if err != nil || bookmarks.Total != 0 {
		t.Fatal("deleted post still bookmarked in list", err, bookmarks.Total)
	}
	contextResponse := b.request("GET", "/api/posts/300/context", nil, "http://localhost", true)
	ok(t, contextResponse, 200)
	var thread ReplyContext
	if err = json.Unmarshal(contextResponse.Body.Bytes(), &thread); err != nil || thread.End != "deleted" || len(thread.Items) != 1 {
		t.Fatal("reply context should stop at deleted parent", err, contextResponse.Body.String())
	}
	c, err := counts(a.store.DB)
	if err != nil || c["posts"] != 2 {
		t.Fatal("overview should exclude deleted posts", err, c)
	}

	// Collecting the post again keeps it hidden and does not queue a download.
	target.Assets[0].URL = "https://pbs.twimg.com/media/b.jpg"
	if err = a.store.SavePosts("alice", []archive.Post{target}); err != nil {
		t.Fatal(err)
	}
	var hidden int64
	if err = a.store.DB.QueryRow("SELECT hidden_at FROM posts WHERE id='100'").Scan(&hidden); err != nil || hidden == 0 {
		t.Fatal("collection revealed a deleted post", err)
	}
	if err = a.store.DB.QueryRow("SELECT status FROM media WHERE post_id='100'").Scan(&status); err != nil || status != "deleted" {
		t.Fatal("collection reset deleted media", err, status)
	}
	jobs, err := a.store.MediaJobs("", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if j.PostID == "100" {
			t.Fatal("deleted media queued for download")
		}
	}
}

func TestDeletePostBrowser(t *testing.T) {
	if os.Getenv("XM_BROWSER_TEST") != "1" {
		t.Skip("offline Chrome UI fixture")
	}
	a := testApp(t)
	target := archive.Post{ID: "100", Username: "alice", Text: "详情页删除这条推文。"}
	if err := a.store.SavePosts("alice", []archive.Post{target, {ID: "200", Username: "alice", Text: "引用了将被删除的推文。", QuoteID: "100", Quote: &target}}); err != nil {
		t.Fatal(err)
	}
	seedMonitor(t, a, "alice")
	server := httptest.NewServer(a.Handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alloc, stopAlloc := chromedp.NewExecAllocator(ctx, chromedp.DefaultExecAllocatorOptions[:]...)
	defer stopAlloc()
	browser, stopBrowser := chromedp.NewContext(alloc)
	defer stopBrowser()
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
				t.Fatal("timed out", js)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	screenshot := func(name string) {
		dir := os.Getenv("XM_SCREENSHOT_DIR")
		if dir == "" {
			return
		}
		if image, err := chromedp.Run(browser, chromedp.CaptureScreenshot()); err == nil {
			_ = os.WriteFile(filepath.Join(dir, name), image, 0600)
		}
	}
	if err := chromedp.Do(browser, chromedp.EmulateViewport(1280, 900)); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(browser, chromedp.Navigate(server.URL)); err != nil {
		t.Fatal(err)
	}
	wait(`typeof state!=='undefined' && !!$('username')`)
	password, _ := json.Marshal(testPassword)
	eval(`(()=>{$('username').value='admin';$('password').value=` + string(password) + `;document.querySelector('#login-form button[type="submit"]').click();return true})()`)
	wait(`state.authenticated && !state.postsLoading && state.postIDs.size===2`)
	if !eval(`!document.querySelector('[data-delete-post]')`) {
		t.Fatal("delete button must only appear on the detail page")
	}
	eval(`(()=>{location.hash='post/100';return true})()`)
	wait(`state.focusPost==='100' && !state.postsLoading && !!document.querySelector('[data-delete-post="100"]')`)
	if !eval(`document.querySelector('[data-bookmark-id="100"]').nextElementSibling===document.querySelector('[data-delete-post="100"]')`) {
		t.Fatal("delete button should sit next to the bookmark button")
	}
	screenshot("detail.png")
	eval(`(()=>{document.querySelector('[data-delete-post="100"]').click();return true})()`)
	wait(`$('post-delete-dialog').open`)
	screenshot("confirm.png")
	eval(`(()=>{$('post-delete-confirm').click();return true})()`)
	wait(`!state.focusPost && !state.postsLoading && state.postIDs.size===1 && !!document.querySelector('.quote-deleted')`)
	screenshot("after.png")
	var hidden int64
	if err := a.store.DB.QueryRow("SELECT hidden_at FROM posts WHERE id='100'").Scan(&hidden); err != nil || hidden == 0 {
		t.Fatal("post was not hidden", err)
	}
}
