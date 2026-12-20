package web

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"xm/internal/archive"
)

func TestExcerptAddsSinglePostWithoutAccount(t *testing.T) {
	a := testApp(t)
	b := login(t, a)
	if err := a.store.SaveCookies(archive.Cookies{AuthToken: "token", CSRF: "csrf"}); err != nil {
		t.Fatal(err)
	}
	quote := archive.Post{ID: "50", AuthorID: "9", Username: "bob", Text: "quoted", Assets: []archive.Asset{{ID: "q1", Kind: "photo", URL: "https://pbs.twimg.com/media/q1.jpg"}}}
	post := archive.Post{ID: "100", AuthorID: "7", Username: "alice", Text: "picked needle", Quote: &quote, Assets: []archive.Asset{{ID: "m1", Kind: "photo", URL: "https://pbs.twimg.com/media/m1.jpg"}}}
	fetched := 0
	a.fetchPost = func(_ context.Context, _ archive.Config, _ archive.Cookies, link string) (archive.Post, error) {
		fetched++
		if link != "https://x.com/i/status/100" {
			t.Fatalf("unexpected canonical link %q", link)
		}
		return post, nil
	}
	var downloaded []string
	a.downloadPostMedia = func(_ context.Context, _ *archive.Store, _ archive.Config, ids []string) (archive.DownloadSummary, error) {
		downloaded = append(downloaded, ids...)
		return archive.DownloadSummary{Downloaded: 2}, nil
	}
	ok(t, b.request("POST", "/api/excerpts", map[string]string{"url": "https://example.com/a/status/100"}, "http://localhost", true), 400)
	response := b.request("POST", "/api/excerpts", map[string]string{"url": "https://x.com/alice/status/100"}, "http://localhost", true)
	ok(t, response, 200)
	var result excerptResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.ID != "100" || !result.Excerpted || result.ExcerptedAt <= 0 || result.MediaDownloaded != 2 || result.Message != "" {
		t.Fatal("invalid excerpt response", err, result)
	}
	if strings.Join(downloaded, ",") != "100,50" {
		t.Fatal("excerpt media download did not cover the post and its quote", downloaded)
	}
	// No account, timeline membership, notification or collection state.
	for table, want := range map[string]int{"posts": 2, "media": 2, "post_excerpts": 1, "target_posts": 0, "archive_accounts": 0, "notification_pending": 0} {
		var n int
		if err := a.store.DB.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil || n != want {
			t.Fatalf("%s has %d rows, want %d: %v", table, n, want, err)
		}
	}
	home, err := listPosts(context.Background(), a.store.DB, "", "", "", "", 0, 10)
	if err != nil || len(home.Items) != 0 {
		t.Fatal("excerpt leaked into the home timeline", err, home.Items)
	}
	page, err := listPosts(context.Background(), a.store.DB, "", "", "", "excerpts", 0, 10)
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != "100" || !page.Items[0].Excerpted || page.Items[0].Quote == nil || page.Items[0].Quote.Excerpted {
		t.Fatal("excerpt list mismatch", err, page)
	}
	if page, err = listPosts(context.Background(), a.store.DB, "", "needle", "photo", "excerpts", 0, 10); err != nil || page.Total != 1 {
		t.Fatal("excerpt filters failed", err, page.Total)
	}
	// Adding again keeps the original order and retries media.
	ok(t, b.request("POST", "/api/excerpts", map[string]string{"url": "https://twitter.com/alice/status/100"}, "http://localhost", true), 200)
	var at int64
	if err = a.store.DB.QueryRow("SELECT created_at FROM post_excerpts WHERE post_id='100'").Scan(&at); err != nil || at != result.ExcerptedAt || fetched != 2 {
		t.Fatal("repeat excerpt changed its time", err, at, fetched)
	}
	// Later collection by a monitored account keeps the excerpt mark.
	if err = a.store.SavePosts("alice", []archive.Post{post}); err != nil {
		t.Fatal(err)
	}
	if page, err = listPosts(context.Background(), a.store.DB, "", "", "", "excerpts", 0, 10); err != nil || page.Total != 1 || page.Items[0].ArchiveTarget != "alice" {
		t.Fatal("collection removed the excerpt", err, page)
	}
	ok(t, b.request("GET", "/api/posts?section=excerpts&target=alice", nil, "http://localhost", true), 400)
	ok(t, b.request("GET", "/api/posts?section=excerpts&before=b:1:100", nil, "http://localhost", true), 400)
	ok(t, b.request("GET", "/api/posts?section=excerpts&before=e:1:100", nil, "http://localhost", true), 200)
}

func TestExcerptToggleAndErrors(t *testing.T) {
	a := testApp(t)
	b := login(t, a)
	if err := a.store.SavePosts("alice", []archive.Post{{ID: "100", Username: "alice", Text: "archived"}}); err != nil {
		t.Fatal(err)
	}
	path := "/api/posts/100/excerpt"
	ok(t, b.request("PUT", path, map[string]bool{}, "http://localhost", true), 400)
	ok(t, b.request("PUT", "/api/posts/999/excerpt", map[string]bool{"excerpted": true}, "http://localhost", true), 404)
	ok(t, b.request("PUT", path, map[string]bool{"excerpted": true}, "http://localhost", true), 200)
	page, err := listPosts(context.Background(), a.store.DB, "", "", "", "excerpts", 0, 10)
	if err != nil || page.Total != 1 {
		t.Fatal("toggle did not excerpt an archived post", err)
	}
	for i := 0; i < 2; i++ {
		ok(t, b.request("PUT", path, map[string]bool{"excerpted": false}, "http://localhost", true), 200)
	}
	var posts int
	if err = a.store.DB.QueryRow("SELECT COUNT(*) FROM posts").Scan(&posts); err != nil || posts != 1 {
		t.Fatal("removing the excerpt deleted the post", err)
	}
	// Deleted posts cannot be excerpted again.
	if _, err = a.store.HidePost(context.Background(), "100"); err != nil {
		t.Fatal(err)
	}
	ok(t, b.request("PUT", path, map[string]bool{"excerpted": true}, "http://localhost", true), 409)
	if err = a.store.SaveCookies(archive.Cookies{AuthToken: "token", CSRF: "csrf"}); err != nil {
		t.Fatal(err)
	}
	a.fetchPost = func(context.Context, archive.Config, archive.Cookies, string) (archive.Post, error) {
		return archive.Post{ID: "100", Username: "alice"}, nil
	}
	a.downloadPostMedia = func(context.Context, *archive.Store, archive.Config, []string) (archive.DownloadSummary, error) {
		t.Fatal("hidden post must not download media")
		return archive.DownloadSummary{}, nil
	}
	ok(t, b.request("POST", "/api/excerpts", map[string]string{"url": "https://x.com/alice/status/100"}, "http://localhost", true), 409)
	// Read failures use the resolver's mapping; media failures still keep the excerpt.
	a.fetchPost = func(context.Context, archive.Config, archive.Cookies, string) (archive.Post, error) {
		return archive.Post{}, errors.New("boom")
	}
	ok(t, b.request("POST", "/api/excerpts", map[string]string{"url": "https://x.com/bob/status/200"}, "http://localhost", true), 502)
	a.fetchPost = func(context.Context, archive.Config, archive.Cookies, string) (archive.Post, error) {
		return archive.Post{ID: "200", Username: "bob", Assets: []archive.Asset{{ID: "v", Kind: "video", URL: "https://video.twimg.com/v.mp4"}}}, nil
	}
	a.downloadPostMedia = func(context.Context, *archive.Store, archive.Config, []string) (archive.DownloadSummary, error) {
		return archive.DownloadSummary{Failed: 1}, &archive.MediaDownloadError{Count: 1}
	}
	response := b.request("POST", "/api/excerpts", map[string]string{"url": "https://x.com/bob/status/200"}, "http://localhost", true)
	ok(t, response, 200)
	var result excerptResult
	if err = json.Unmarshal(response.Body.Bytes(), &result); err != nil || !result.Excerpted || result.MediaFailed != 1 || result.Message == "" {
		t.Fatal("media failure not reported", err, result)
	}
}

func TestExcerptRequiresCookiesAndSharesResolverSlot(t *testing.T) {
	a := testApp(t)
	b := login(t, a)
	a.fetchPost = func(context.Context, archive.Config, archive.Cookies, string) (archive.Post, error) {
		t.Fatal("fetch without cookies")
		return archive.Post{}, nil
	}
	ok(t, b.request("POST", "/api/excerpts", map[string]string{"url": "https://x.com/alice/status/100"}, "http://localhost", true), 409)
	a.resolving.Store(true)
	ok(t, b.request("POST", "/api/excerpts", map[string]string{"url": "https://x.com/alice/status/100"}, "http://localhost", true), 409)
}
