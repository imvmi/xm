package web

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"xm/internal/archive"
)

func timelineFixtureUser(id, name, display string) string {
	return fmt.Sprintf(`"core":{"user_results":{"result":{"rest_id":%q,"core":{"screen_name":%q,"name":%q}}}}`, id, name, display)
}

// seedLinkedPosts stores a post with links, a mention and a topic, and a repost
// of an account that is not archived.
func seedLinkedPosts(t *testing.T, a *App) {
	t.Helper()
	linked := `{` + timelineFixtureUser("42", "alice", "Alice") + `,"legacy":{"entities":{"urls":[{"url":"https://t.co/real","expanded_url":"https://example.com/article","display_url":"example.com/article"}]}}}`
	repost := `{` + timelineFixtureUser("42", "alice", "Alice") + `,"legacy":{"retweeted_status_result":{"result":{"rest_id":"77","legacy":{"created_at":"Mon Oct 19 08:00:00 +0000 2026"},` + timelineFixtureUser("7", "origin", "原作者") + `}}}}`
	posts := []archive.Post{
		{ID: "900", AuthorID: "42", Username: "alice", Text: "看这篇 https://t.co/real 感谢 @Bob 和 @stranger #归档", CreatedAt: "2026-10-22T09:00:00Z", Raw: []byte(linked)},
		{ID: "901", AuthorID: "42", Username: "alice", RepostID: "77", Text: "RT: 原作者写的正文", CreatedAt: "2026-10-22T10:00:00Z", Raw: []byte(repost)},
	}
	if err := a.store.SavePosts("alice", posts); err != nil {
		t.Fatal(err)
	}
	if err := a.store.SavePosts("bob", []archive.Post{{ID: "800", AuthorID: "88", Username: "bob", Text: "Bob 的推文 #归档", CreatedAt: "2026-10-22T08:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
}

func TestPostLinksMentionsAndReposts(t *testing.T) {
	a := testApp(t)
	seedLinkedPosts(t, a)
	page := func(section string, hide bool) []PostView {
		t.Helper()
		list, err := listTimeline(context.Background(), a.store.DB, timelineQuery{Section: section, Limit: 20, HideReposts: hide})
		if err != nil {
			t.Fatal(err)
		}
		return list.Items
	}
	items := page("", false)
	if len(items) != 3 {
		t.Fatalf("items: %d", len(items))
	}
	repost, linked := items[0], items[1]
	if repost.Repost == nil || repost.Repost.Username != "origin" || repost.Repost.Name != "原作者" || repost.Repost.ArchiveTarget != "" || repost.Name != "Alice" {
		t.Fatalf("repost: %+v", repost.Repost)
	}
	if len(linked.Links) != 1 || linked.Links[0].Expanded != "https://example.com/article" {
		t.Fatalf("links: %+v", linked.Links)
	}
	if len(linked.Mentions) != 1 || linked.Mentions["bob"] != "bob" {
		t.Fatalf("mentions: %+v", linked.Mentions)
	}
	if visible := page("", true); len(visible) != 2 || visible[0].ID != "900" {
		t.Fatalf("reposts not hidden: %+v", visible)
	}
	if _, err := a.store.DB.Exec("INSERT INTO post_bookmarks(post_id,created_at) VALUES('901',1)"); err != nil {
		t.Fatal(err)
	}
	if saved := page("bookmarks", true); len(saved) != 1 {
		t.Fatalf("bookmarked repost hidden: %+v", saved)
	}
	// Once the original author is archived the card links to that archive.
	if err := a.store.SavePosts("origin", []archive.Post{{ID: "1", AuthorID: "7", Username: "origin", Text: "x"}}); err != nil {
		t.Fatal(err)
	}
	repost = page("", false)[0]
	if repost.Repost.ArchiveTarget != "origin" {
		t.Fatalf("archived original author not linked: %+v", repost.Repost)
	}
	// Credentials limited to some accounts must not learn about the others.
	linked = page("", false)[1]
	sanitizeExternalPost(&repost, "alice")
	sanitizeExternalPost(&linked, "alice")
	if repost.Repost.ArchiveTarget != "" || strings.Contains(fmt.Sprint(linked.Mentions), "bob") || len(linked.Links) != 1 {
		t.Fatalf("external post leaks accounts: %+v %+v", repost.Repost, linked)
	}
}
