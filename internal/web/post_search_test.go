package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"xm/internal/archive"
)

func TestSearchTerms(t *testing.T) {
	for query, want := range map[string][]string{
		"":                     {},
		"  Go\u3000性能  go ":    {"Go", "性能"},
		"\"Go 1.27\" 发布 “整 句”": {"Go 1.27", "发布", "整 句"},
		"5\" 屏幕":               {"5\"", "屏幕"},
		"\"未闭合 引号":             {"\"未闭合", "引号"},
		"\"\" x":               {"x"},
	} {
		if got := searchTerms(query); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q", query, got)
		}
	}
	if validateSearch("a b c d e f g h i j") != nil || validateSearch("a b c d e f g h i j k") == nil || validateSearch(strings.Repeat("长", 200)) == nil {
		t.Error("search limits")
	}
}

func TestSearchKeywordsLinksAndRepostAuthors(t *testing.T) {
	a := testApp(t)
	seedLinkedPosts(t, a)
	quote := archive.Post{ID: "300", Username: "carol", Text: "Go 1.27 发布"}
	if err := a.store.SavePosts("alice", []archive.Post{
		{ID: "700", Username: "alice", Text: "性能提升很明显，Go 编译更快", Raw: []byte("not json")},
		{ID: "701", Username: "alice", Text: "只说性能"},
		{ID: "702", Username: "alice", Text: "推荐阅读", Quote: &quote},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.DB.Exec("INSERT INTO post_bookmarks(post_id,created_at) SELECT id,1 FROM posts WHERE id<>'300'"); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string][]string{
		"Go 性能":               {"700"},
		"性能":                  {"701", "700"},
		"go 推荐":               {"702"}, // Terms may match the post and its quote.
		"\"Go 1.27\"":         {"702"},
		"\"1.27 Go\"":         {},
		"example.com/ARTICLE": {"900"},
		"example.org":         {},
		"原作者写 origin":         {"901"},
		"@origin":             {"901"},
		"原作者 alice":           {"901"},
		"screen_name":         {},
		"@bob 归档":             {"900", "800"},
	} {
		for _, section := range []string{"", "bookmarks"} {
			list, err := listTimeline(context.Background(), a.store.DB, timelineQuery{Query: query, Section: section, Limit: 20, Count: true})
			if err != nil {
				t.Fatal(query, err)
			}
			if got := strings.Join(replyIDs(list.Items), " "); got != strings.Join(want, " ") || list.Total != len(want) {
				t.Errorf("%s %q: %v total=%d", section, query, got, list.Total)
			}
		}
	}
}

func TestTimelineDateRangeAndNewerPosts(t *testing.T) {
	a := testApp(t)
	day := func(year, month, d int) int64 {
		return time.Date(year, time.Month(month), d, 0, 0, 0, 0, time.UTC).UnixMilli()
	}
	// IDs of 11 to 19 digits, plus one from before IDs carried a time.
	ids := []string{postIDAt(day(2026, 10, 3)), postIDAt(day(2026, 10, 2)), postIDAt(day(2026, 10, 1)), postIDAt(day(2016, 5, 1)), postIDAt(day(2011, 1, 1)), postIDAt(day(2010, 11, 5)), "1234567"}
	posts := []archive.Post{}
	for _, id := range ids {
		posts = append(posts, archive.Post{ID: id, Username: "alice", Text: "x"})
	}
	if err := a.store.SavePosts("alice", posts); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.DB.Exec("INSERT INTO post_bookmarks(post_id,created_at) SELECT id,1 FROM posts"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		since, until int64
		want         []string
	}{
		{0, 0, ids},
		{day(2026, 10, 2), 0, ids[:2]},
		{day(2026, 10, 2), day(2026, 10, 3), ids[1:2]},
		{day(2026, 10, 1), day(2026, 10, 3), ids[1:3]},
		{0, day(2026, 10, 2), ids[2:]},
		{day(2011, 1, 1), day(2026, 10, 2), ids[2:5]},
		{day(2010, 11, 5), day(2016, 5, 1), ids[4:6]},
		{day(2027, 1, 1), 0, nil},
		{0, day(2009, 1, 1), ids[6:]},
	} {
		for _, q := range []timelineQuery{{}, {Target: "alice"}, {Section: "bookmarks"}, {Target: "alice", Section: "bookmarks"}} {
			q.Since, q.Until, q.Count = tc.since, tc.until, true
			for _, q.Limit = range []int{2, 20} {
				// Bookmarks saved at the same time are ordered by text, not length.
				want := map[string]bool{}
				for _, id := range tc.want {
					want[id] = true
				}
				all := []string{}
				q.Before, q.Offset = "", 0
				for page := 0; page < 9; page++ {
					list, err := listTimeline(context.Background(), a.store.DB, q)
					if err != nil {
						t.Fatal(err)
					}
					if list.Total != len(tc.want) {
						t.Fatalf("%+v total=%d", q, list.Total)
					}
					all = append(all, replyIDs(list.Items)...)
					if q.Before = list.NextCursor; !list.HasMore {
						break
					}
				}
				if q.Section == "" && strings.Join(all, " ") != strings.Join(tc.want, " ") || len(all) != len(tc.want) {
					t.Fatalf("%+v: %v", q, all)
				}
				for _, id := range all {
					if !want[id] {
						t.Fatalf("%+v: %v", q, all)
					}
				}
				q.Before, q.Offset = "", 1
				list, err := listTimeline(context.Background(), a.store.DB, q)
				rest := all[min(1, len(all)):]
				if err != nil || strings.Join(replyIDs(list.Items), " ") != strings.Join(rest[:min(q.Limit, len(rest))], " ") {
					t.Fatalf("offset %+v: %v %v", q, replyIDs(list.Items), err)
				}
			}
		}
	}
	for i, id := range ids {
		if n, err := countPostsFrom(context.Background(), a.store.DB, timelineQuery{}, id); err != nil || n != i+1 {
			t.Fatalf("newer than %s: %d %v", id, n, err)
		}
	}
	for path, want := range map[string]int{
		"/api/posts?since=5&until=4":                400,
		"/api/posts?since=x":                        400,
		"/api/posts?q=a+b+c+d+e+f+g+h+i+j+k":        400,
		"/api/posts/newer?from=1":                   200,
		"/api/posts/newer?from=1&section=following": 200,
		"/api/posts/newer?from=1&section=bookmarks": 400,
		"/api/posts/newer?from=":                    400,
	} {
		handler := a.posts
		if strings.Contains(path, "newer") {
			handler = a.newerPosts
		}
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != want {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/posts/newer?from=1", nil))
	if w.Code != 401 {
		t.Errorf("newer posts without a session: %d", w.Code)
	}
}
