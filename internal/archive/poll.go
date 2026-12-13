package archive

import (
	"encoding/json"
	"strconv"
	"strings"
	"xm/internal/database"
)

// PollAssetPrefix marks media rows that belong to poll choices rather than to
// the post's own media grid. The full ID is the prefix plus the choice number.
const PollAssetPrefix = "poll-"

// maxPollChoices bounds parsing of untrusted card data; X polls have at most 4.
const maxPollChoices = 8

type PollChoice struct {
	Label   string `json:"label"`
	Count   int64  `json:"count"`
	ImageID string `json:"image_id,omitempty"`
}

type Poll struct {
	Choices  []PollChoice `json:"choices"`
	Total    int64        `json:"total"`
	EndsAt   string       `json:"ends_at,omitempty"`
	Final    bool         `json:"final"`
	Duration int          `json:"duration_minutes,omitempty"`
}

// PollChoiceAssetID returns the media ID used for a choice's image.
func PollChoiceAssetID(choice int) string { return PollAssetPrefix + strconv.Itoa(choice) }

// IsPollAsset reports whether a media ID belongs to a poll choice image.
func IsPollAsset(id string) bool { return strings.HasPrefix(id, PollAssetPrefix) }

// pollSource returns the tweet object whose card should be displayed: for a
// repost the card belongs to the reposted tweet, matching media handling.
func pollSource(v any) any {
	if wrapped := at(v, "tweet"); wrapped != nil {
		v = wrapped
	}
	if rt := at(v, "legacy", "retweeted_status_result", "result"); rt != nil {
		if wrapped := at(rt, "tweet"); wrapped != nil {
			rt = wrapped
		}
		return rt
	}
	return v
}

// cardValues flattens binding_values, which GraphQL returns as a list of
// {key,value} entries and older APIs return as an object keyed by name.
func cardValues(card any) map[string]any {
	values := map[string]any{}
	switch b := at(card, "legacy", "binding_values").(type) {
	case []any:
		for _, entry := range b {
			if key := str(at(entry, "key")); key != "" {
				values[key] = at(entry, "value")
			}
		}
	case map[string]any:
		for key, value := range b {
			values[key] = value
		}
	}
	if len(values) == 0 {
		if b, ok := at(card, "binding_values").(map[string]any); ok {
			for key, value := range b {
				values[key] = value
			}
		}
	}
	return values
}

func cardName(card any) string {
	name := first(str(at(card, "legacy", "name")), str(at(card, "name")))
	if i := strings.LastIndex(name, ":"); i >= 0 {
		name = name[i+1:]
	}
	return name
}

type pollImage struct {
	choice        int
	label, url    string
	width, height int
}

func parsePollCard(v any) (*Poll, []pollImage) {
	card := at(pollSource(v), "card")
	if card == nil || !strings.HasPrefix(cardName(card), "poll") {
		return nil, nil
	}
	values := cardValues(card)
	stringValue := func(key string) string { return str(at(values[key], "string_value")) }
	poll := &Poll{EndsAt: stringValue("end_datetime_utc"), Final: boolean(at(values["counts_are_final"], "boolean_value"))}
	poll.Duration, _ = strconv.Atoi(stringValue("duration_minutes"))
	var images []pollImage
	for i := 1; i <= maxPollChoices; i++ {
		prefix := "choice" + strconv.Itoa(i)
		label, ok := values[prefix+"_label"]
		if !ok {
			break
		}
		c := PollChoice{Label: str(at(label, "string_value"))}
		c.Count, _ = strconv.ParseInt(stringValue(prefix+"_count"), 10, 64)
		if c.Count < 0 {
			c.Count = 0
		}
		for _, suffix := range []string{"_image_original", "_image_x_large", "_image_large", "_image"} {
			image := at(values[prefix+suffix], "image_value")
			if u := str(at(image, "url")); strings.HasPrefix(u, "https://") {
				c.ImageID = PollChoiceAssetID(i)
				w, _ := at(image, "width").(float64)
				h, _ := at(image, "height").(float64)
				images = append(images, pollImage{choice: i, label: c.Label, url: u, width: int(w), height: int(h)})
				break
			}
		}
		poll.Total += c.Count
		poll.Choices = append(poll.Choices, c)
	}
	if len(poll.Choices) < 2 {
		return nil, nil
	}
	return poll, images
}

// ParsePoll reads poll data from a saved post's raw JSON. It returns nil for
// posts without a poll card.
func ParsePoll(raw []byte) *Poll {
	if len(raw) == 0 || !strings.Contains(string(raw), "choice1_label") {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	poll, _ := parsePollCard(v)
	return poll
}

// pollAssets returns downloadable images attached to poll choices.
func pollAssets(v any) []Asset {
	_, images := parsePollCard(v)
	assets := make([]Asset, 0, len(images))
	for _, image := range images {
		assets = append(assets, Asset{ID: PollChoiceAssetID(image.choice), Kind: "photo", URL: image.url})
	}
	return assets
}

// BackfillPollMedia queues poll choice images for posts saved before polls were
// parsed. Saved raw JSON already holds the card, so no posts are refetched.
// Existing media rows are left untouched, which makes the pass idempotent.
func BackfillPollMedia(db *database.DB) (int, error) {
	after, queued := "", 0
	for {
		rows, err := db.Query("SELECT id,raw_json FROM posts WHERE id>? AND raw_json LIKE '%choice1_label%' ORDER BY id LIMIT 200", after)
		if err != nil {
			return queued, err
		}
		type entry struct{ id, raw string }
		var batch []entry
		for rows.Next() {
			var e entry
			if err = rows.Scan(&e.id, &e.raw); err != nil {
				break
			}
			batch = append(batch, e)
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
		if err != nil || len(batch) == 0 {
			return queued, err
		}
		after = batch[len(batch)-1].id
		tx, err := db.Begin()
		if err != nil {
			return queued, err
		}
		t := now()
		for _, e := range batch {
			var v any
			if json.Unmarshal([]byte(e.raw), &v) != nil {
				continue
			}
			for _, a := range pollAssets(v) {
				r, insertErr := tx.InsertIgnore("INSERT INTO media(post_id,media_id,kind,source_url,updated_at) VALUES(?,?,?,?,?)", "post_id", e.id, a.ID, a.Kind, a.URL, t)
				if insertErr != nil {
					tx.Rollback()
					return queued, insertErr
				}
				if n, _ := r.RowsAffected(); n > 0 {
					queued++
				}
			}
		}
		if err = tx.Commit(); err != nil {
			return queued, err
		}
	}
}
