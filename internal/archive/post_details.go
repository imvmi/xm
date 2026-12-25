package archive

import (
	"encoding/json"
	"net/url"
	"strings"
)

// TextLink maps a t.co short link in a post's text to its real address.
type TextLink struct {
	URL      string `json:"url"`
	Expanded string `json:"expanded_url"`
	Display  string `json:"display_url"`
}

// Repost identifies the original post and author behind a repost.
type Repost struct {
	ID            string `json:"id"`
	AuthorID      string `json:"-"`
	Username      string `json:"username"`
	Name          string `json:"name"`
	CreatedAt     string `json:"created_at"`
	AvatarURL     string `json:"avatar_url,omitempty"`
	ArchiveTarget string `json:"archive_target,omitempty"`
}

// PostDetails holds display data that is read from a saved post's raw JSON, so
// posts archived by earlier versions gain it without being collected again.
type PostDetails struct {
	Name   string
	Poll   *Poll
	Links  []TextLink
	Repost *Repost
}

func ParsePostDetails(raw []byte) PostDetails {
	var d PostDetails
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return d
	}
	d.Name = userName(at(v, "core", "user_results", "result"))
	d.Poll, _ = parsePollCard(v)
	// The displayed text of a repost is the original post's full text.
	source := pollSource(v)
	d.Links = postLinks(source)
	if at(v, "legacy", "retweeted_status_result", "result") != nil {
		u := at(source, "core", "user_results", "result")
		r := Repost{
			ID:        first(str(at(source, "rest_id")), str(at(source, "legacy", "id_str"))),
			AuthorID:  first(str(at(u, "rest_id")), str(at(source, "legacy", "user_id_str"))),
			Username:  first(str(at(u, "core", "screen_name")), str(at(u, "legacy", "screen_name"))),
			Name:      userName(u),
			CreatedAt: str(at(source, "legacy", "created_at")),
		}
		if r.ID != "" && r.Username != "" {
			r.Name = first(r.Name, r.Username)
			d.Repost = &r
		}
	}
	return d
}

func userName(u any) string {
	return first(str(at(u, "core", "name")), str(at(u, "legacy", "name")))
}

func postLinks(v any) []TextLink {
	var links []TextLink
	seen := map[string]bool{}
	for _, list := range []any{
		at(v, "note_tweet", "note_tweet_results", "result", "entity_set", "urls"),
		at(v, "legacy", "entities", "urls"),
	} {
		for _, entry := range array(list) {
			l := TextLink{URL: str(at(entry, "url")), Expanded: str(at(entry, "expanded_url")), Display: str(at(entry, "display_url"))}
			u, err := url.Parse(l.Expanded)
			if l.URL == "" || seen[l.URL] || err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
				continue
			}
			if l.Display == "" {
				l.Display = strings.TrimPrefix(strings.TrimPrefix(l.Expanded, "https://"), "http://")
			}
			seen[l.URL] = true
			links = append(links, l)
		}
	}
	return links
}
