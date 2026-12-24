package archive

import "testing"

func TestParsePostDetails(t *testing.T) {
	author := `"core":{"user_results":{"result":{"rest_id":"7","core":{"screen_name":"origin","name":"原作者"}}}}`
	raw := `{"rest_id":"2","core":{"user_results":{"result":{"rest_id":"1","legacy":{"screen_name":"alice","name":"Alice"}}}},
 "legacy":{"entities":{"urls":[{"url":"https://t.co/outer","expanded_url":"https://outer.example"}]},
 "retweeted_status_result":{"result":{"tweet":{"rest_id":"9",` + author + `,
 "note_tweet":{"note_tweet_results":{"result":{"entity_set":{"urls":[{"url":"https://t.co/note","expanded_url":"https://example.com/a?b=1","display_url":"example.com/a"}]}}}},
 "legacy":{"created_at":"Mon Oct 19 00:00:00 +0000 2026","entities":{"urls":[{"url":"https://t.co/note","expanded_url":"https://duplicate.example"},{"url":"https://t.co/bad","expanded_url":"javascript:alert(1)"},{"url":"https://t.co/plain","expanded_url":"http://plain.example/x"}]}}}}}}}`
	d := ParsePostDetails([]byte(raw))
	if d.Name != "Alice" || d.Repost == nil || d.Repost.ID != "9" || d.Repost.AuthorID != "7" || d.Repost.Username != "origin" || d.Repost.Name != "原作者" || d.Repost.CreatedAt == "" {
		t.Fatalf("repost author lost: %+v %+v", d, d.Repost)
	}
	want := []TextLink{{"https://t.co/note", "https://example.com/a?b=1", "example.com/a"}, {"https://t.co/plain", "http://plain.example/x", "plain.example/x"}}
	if len(d.Links) != 2 || d.Links[0] != want[0] || d.Links[1] != want[1] {
		t.Fatalf("links: %+v", d.Links)
	}
	d = ParsePostDetails([]byte(`{` + author + `,"legacy":{"entities":{"urls":[{"url":"https://t.co/own","expanded_url":"https://own.example"}]}}}`))
	if d.Repost != nil || d.Name != "原作者" || len(d.Links) != 1 {
		t.Fatalf("plain post: %+v", d)
	}
	for _, raw := range []string{"", "{}", "null", "broken"} {
		if d := ParsePostDetails([]byte(raw)); d.Name != "" || d.Repost != nil || d.Links != nil || d.Poll != nil {
			t.Fatalf("%q: %+v", raw, d)
		}
	}
}
