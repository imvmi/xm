package web

import (
	"encoding/json"
	"testing"

	"xm/internal/archive"
)

const pollRaw = `{"rest_id":"100","card":{"legacy":{"name":"1:poll_choice_images","binding_values":[{"key":"choice1_label","value":{"string_value":"one"}},{"key":"choice1_count","value":{"string_value":"3"}},{"key":"choice1_image","value":{"image_value":{"url":"https://pbs.twimg.com/card_img/1/a?format=jpg&name=orig"}}},{"key":"choice2_label","value":{"string_value":"two"}},{"key":"choice2_count","value":{"string_value":"1"}},{"key":"counts_are_final","value":{"boolean_value":true}}]}}}`

func TestPollPostViewAndOneTimeBackfill(t *testing.T) {
	a := testApp(t)
	if err := a.store.SavePosts("alice", []archive.Post{{ID: "100", Username: "alice", Text: "vote", Raw: json.RawMessage(pollRaw)}}); err != nil {
		t.Fatal(err)
	}
	if err := backfillPollMedia(a.store.DB); err != nil {
		t.Fatal(err)
	}
	var kind, status, done string
	if err := a.store.DB.QueryRow("SELECT kind,status FROM media WHERE post_id='100' AND media_id='poll-1'").Scan(&kind, &status); err != nil || kind != "photo" || status != "pending" {
		t.Fatal("poll image not queued", kind, status, err)
	}
	if done, _ = readState(a.store.DB, pollMediaBackfillKey); done == "" {
		t.Fatal("backfill not recorded")
	}
	w := login(t, a).request("GET", "/api/posts/100", nil, "", false)
	ok(t, w, 200)
	var result PostList
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	p := result.Items[0].Poll
	if p == nil || len(p.Choices) != 2 || p.Total != 4 || !p.Final || p.Choices[0].ImageID != "poll-1" || len(result.Items[0].Media) != 1 {
		t.Fatalf("poll view: %+v media=%+v", p, result.Items[0].Media)
	}
}
