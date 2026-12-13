package archive

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func pollImageValue(id string) map[string]any {
	return map[string]any{"type": "IMAGE", "image_value": map[string]any{"url": "https://pbs.twimg.com/card_img/" + id + "?format=jpg&name=orig", "width": 1440, "height": 2560}}
}

// pollTweet mirrors the GraphQL shape of an image-choice poll: binding_values
// is a list of {key,value} entries and the card name carries an ID prefix.
func pollTweet(id string, images bool) map[string]any {
	str := func(v string) map[string]any { return map[string]any{"type": "STRING", "string_value": v} }
	values := map[string]any{
		"choice_count":        str("3"),
		"end_datetime_utc":    str("2026-09-23T06:54:54Z"),
		"duration_minutes":    str("4320"),
		"counts_are_final":    map[string]any{"type": "BOOLEAN", "boolean_value": true},
		"choice1_label":       str("first"),
		"choice1_count":       str("52"),
		"choice2_label":       str("second"),
		"choice2_count":       str("185"),
		"choice3_label":       str("third"),
		"choice3_count":       str("150"),
		"choice1_image_color": map[string]any{"type": "IMAGE_COLOR"},
	}
	name := "poll3choice_text_only"
	if images {
		name = "1906814671912599552:poll_choice_images"
		values["choice1_image_small"] = pollImageValue("small1")
		values["choice1_image_original"] = pollImageValue("orig1")
		values["choice1_image"] = pollImageValue("plain1")
		values["choice3_image"] = pollImageValue("plain3")
	}
	var bindings []any
	for key, value := range values {
		bindings = append(bindings, map[string]any{"key": key, "value": value})
	}
	return map[string]any{
		"__typename": "Tweet",
		"rest_id":    id,
		"card":       map[string]any{"rest_id": "card://1", "legacy": map[string]any{"name": name, "binding_values": bindings}},
		"core":       map[string]any{"user_results": map[string]any{"result": map[string]any{"rest_id": "7", "core": map[string]any{"screen_name": "alice", "name": "Alice"}}}},
		"legacy":     map[string]any{"id_str": id, "full_text": "vote", "created_at": "Wed Sep 20 06:54:54 +0000 2026"},
	}
}

func parsedPoll(t *testing.T, tweet map[string]any) Post {
	t.Helper()
	b, _ := json.Marshal(tweet)
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	p, err := parsePost(v)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseImageChoicePoll(t *testing.T) {
	p := parsedPoll(t, pollTweet("200", true))
	if len(p.Assets) != 2 || p.Assets[0].ID != "poll-1" || p.Assets[1].ID != "poll-3" || p.Assets[0].Kind != "photo" {
		t.Fatalf("wrong poll assets: %+v", p.Assets)
	}
	if !strings.Contains(p.Assets[0].URL, "/orig1?") || !strings.Contains(p.Assets[1].URL, "/plain3?") {
		t.Fatalf("poll image size preference lost: %+v", p.Assets)
	}
	poll := ParsePoll(p.Raw)
	if poll == nil || len(poll.Choices) != 3 || poll.Total != 387 || !poll.Final || poll.EndsAt != "2026-09-23T06:54:54Z" || poll.Duration != 4320 {
		t.Fatalf("wrong poll: %+v", poll)
	}
	if poll.Choices[1].Label != "second" || poll.Choices[1].Count != 185 || poll.Choices[1].ImageID != "" || poll.Choices[2].ImageID != "poll-3" {
		t.Fatalf("wrong choices: %+v", poll.Choices)
	}
}

func TestParseTextPollAndRepost(t *testing.T) {
	p := parsedPoll(t, pollTweet("201", false))
	if len(p.Assets) != 0 {
		t.Fatalf("text poll has assets: %+v", p.Assets)
	}
	if poll := ParsePoll(p.Raw); poll == nil || len(poll.Choices) != 3 || poll.Choices[0].ImageID != "" {
		t.Fatalf("text poll lost: %+v", poll)
	}
	repost := pollTweet("202", false)
	delete(repost, "card")
	repost["legacy"].(map[string]any)["retweeted_status_result"] = map[string]any{"result": map[string]any{"tweet": pollTweet("203", true)}}
	p = parsedPoll(t, repost)
	if poll := ParsePoll(p.Raw); poll == nil || len(p.Assets) != 2 {
		t.Fatalf("repost poll lost: %+v %+v", poll, p.Assets)
	}
	plain := pollTweet("204", false)
	delete(plain, "card")
	if poll := ParsePoll(parsedPoll(t, plain).Raw); poll != nil {
		t.Fatalf("post without card has poll: %+v", poll)
	}
}

func TestParsePollRejectsOtherCardsAndUnsafeImages(t *testing.T) {
	tweet := pollTweet("205", true)
	card := tweet["card"].(map[string]any)["legacy"].(map[string]any)
	card["name"] = "summary_large_image"
	if p := parsedPoll(t, tweet); ParsePoll(p.Raw) != nil || len(p.Assets) != 0 {
		t.Fatal("non-poll card parsed as poll")
	}
	card["name"] = "poll_choice_images"
	for _, b := range card["binding_values"].([]any) {
		entry := b.(map[string]any)
		if strings.HasPrefix(entry["key"].(string), "choice1_image") {
			entry["value"] = map[string]any{"image_value": map[string]any{"url": "http://example.com/x.jpg"}}
		}
	}
	if p := parsedPoll(t, tweet); len(p.Assets) != 1 || p.Assets[0].ID != "poll-3" {
		t.Fatalf("non-https poll image accepted: %+v", p.Assets)
	}
}

func TestBackfillPollMediaFromSavedRawJSON(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p := parsedPoll(t, pollTweet("300", true))
	plain := parsedPoll(t, pollTweet("301", false))
	if err = s.SavePosts("alice", []Post{p, plain}); err != nil {
		t.Fatal(err)
	}
	// Simulate rows saved before poll parsing existed.
	if _, err = s.DB.Exec("DELETE FROM media"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		n, err := BackfillPollMedia(s.DB)
		if err != nil {
			t.Fatal(err)
		}
		if want := []int{2, 0}[i]; n != want {
			t.Fatalf("pass %d queued %d, want %d", i, n, want)
		}
	}
	rows, err := s.DB.Query("SELECT media_id,kind,status FROM media WHERE post_id='300' ORDER BY media_id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id, kind, status string
		if err = rows.Scan(&id, &kind, &status); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s/%s/%s", id, kind, status))
	}
	if strings.Join(got, ",") != "poll-1/photo/pending,poll-3/photo/pending" {
		t.Fatalf("backfill rows: %v", got)
	}
}

func TestResolvedPostIncludesPollChoiceImages(t *testing.T) {
	r := resolvedPost(parsedPoll(t, pollTweet("400", true)))
	if len(r.Media) != 2 {
		t.Fatalf("resolved media: %+v", r.Media)
	}
	m := r.Media[0]
	if m.ID != "poll-1" || m.Kind != "photo" || m.PollChoice != 1 || m.PollLabel != "first" || m.Width != 1440 || m.Height != 2560 || !strings.Contains(m.URL, "/orig1?") || m.PreviewURL != m.URL {
		t.Fatalf("resolved poll image: %+v", m)
	}
	if r.Media[1].PollChoice != 3 {
		t.Fatalf("resolved poll image: %+v", r.Media[1])
	}
	if r := resolvedPost(parsedPoll(t, pollTweet("401", false))); len(r.Media) != 0 {
		t.Fatalf("text poll resolved media: %+v", r.Media)
	}
}
