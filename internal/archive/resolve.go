package archive

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

var postLinkPath = regexp.MustCompile(`^/(?:[A-Za-z0-9_]{1,15}|i/web)/status/([1-9][0-9]{0,19})(?:/(?:photo|video)/[1-9][0-9]*)?/?$`)

// PostLink accepts only X post URLs; caller-supplied hosts are never navigated to.
func PostLink(raw string) (id, canonical string, err error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", "", errors.New("请输入完整的 HTTPS 推文链接，例如 https://x.com/username/status/123")
	}
	switch strings.ToLower(u.Host) {
	case "x.com", "www.x.com", "mobile.x.com", "twitter.com", "www.twitter.com", "mobile.twitter.com":
	default:
		return "", "", errors.New("仅支持 x.com 或 twitter.com 的推文链接")
	}
	m := postLinkPath.FindStringSubmatch(u.EscapedPath())
	if m == nil {
		return "", "", errors.New("链接中没有有效的推文 ID，请复制单条推文的链接")
	}
	return m[1], "https://x.com/i/status/" + m[1], nil
}

type MediaVariant struct {
	URL     string `json:"url"`
	Bitrate int64  `json:"bitrate"`
}

type ResolvedMedia struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	URL        string         `json:"url"`
	PreviewURL string         `json:"preview_url,omitempty"`
	Width      int            `json:"width,omitempty"`
	Height     int            `json:"height,omitempty"`
	DurationMS int64          `json:"duration_ms,omitempty"`
	Variants   []MediaVariant `json:"variants,omitempty"`
	PollChoice int            `json:"poll_choice,omitempty"`
	PollLabel  string         `json:"poll_label,omitempty"`
}

// ResolvedPost deliberately excludes raw responses and any storage/job metadata.
type ResolvedPost struct {
	ID        string          `json:"id"`
	Username  string          `json:"username"`
	Name      string          `json:"name"`
	Text      string          `json:"text"`
	CreatedAt string          `json:"created_at"`
	URL       string          `json:"url"`
	Media     []ResolvedMedia `json:"media"`
	Quote     *ResolvedPost   `json:"quote,omitempty"`
}

func directMediaURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" && u.Port() != "443" || u.Fragment != "" {
		return ""
	}
	switch strings.ToLower(u.Hostname()) {
	case "pbs.twimg.com", "video.twimg.com", "video-s.twimg.com":
		return u.String()
	}
	return ""
}

func resolvedPost(p Post) ResolvedPost {
	name, _ := AuthorDetails(p.Raw)
	r := ResolvedPost{ID: p.ID, Username: p.Username, Name: name, Text: p.Text, CreatedAt: p.CreatedAt, URL: p.URL, Media: []ResolvedMedia{}}
	var raw object
	_ = json.Unmarshal(p.Raw, &raw)
	legacy := at(raw, "legacy")
	if rt := at(legacy, "retweeted_status_result", "result"); rt != nil {
		if wrapped := at(rt, "tweet"); wrapped != nil {
			rt = wrapped
		}
		legacy = at(rt, "legacy")
	}
	items := array(at(legacy, "extended_entities", "media"))
	if len(items) == 0 {
		items = array(at(legacy, "entities", "media"))
	}
	for _, item := range items {
		m := ResolvedMedia{ID: first(str(at(item, "media_key")), str(at(item, "id_str"))), Kind: str(at(item, "type"))}
		if m.Kind != "photo" && m.Kind != "video" && m.Kind != "animated_gif" {
			continue
		}
		m.PreviewURL = directMediaURL(str(at(item, "media_url_https")))
		w, _ := at(item, "original_info", "width").(float64)
		h, _ := at(item, "original_info", "height").(float64)
		m.Width, m.Height = int(w), int(h)
		if m.Kind == "photo" {
			if m.PreviewURL != "" {
				u, _ := url.Parse(m.PreviewURL)
				q := u.Query()
				q.Set("name", "orig")
				u.RawQuery = q.Encode()
				m.URL = u.String()
			}
		} else {
			duration, _ := at(item, "video_info", "duration_millis").(float64)
			m.DurationMS = int64(duration)
			seen := map[string]bool{}
			for _, variant := range array(at(item, "video_info", "variants")) {
				link := directMediaURL(str(at(variant, "url")))
				if str(at(variant, "content_type")) != "video/mp4" || link == "" || seen[link] {
					continue
				}
				seen[link] = true
				bitrate, _ := at(variant, "bitrate").(float64)
				m.Variants = append(m.Variants, MediaVariant{URL: link, Bitrate: int64(bitrate)})
			}
			sort.SliceStable(m.Variants, func(i, j int) bool { return m.Variants[i].Bitrate > m.Variants[j].Bitrate })
			if len(m.Variants) > 0 {
				m.URL = m.Variants[0].URL
			}
		}
		r.Media = append(r.Media, m)
	}
	// Poll choice images live in the card, not in the post's media entities.
	_, images := parsePollCard(raw)
	for _, image := range images {
		if link := directMediaURL(image.url); link != "" {
			r.Media = append(r.Media, ResolvedMedia{ID: PollChoiceAssetID(image.choice), Kind: "photo", URL: link, PreviewURL: link, Width: image.width, Height: image.height, PollChoice: image.choice, PollLabel: image.label})
		}
	}
	if p.Quote != nil {
		q := resolvedPost(*p.Quote)
		r.Quote = &q
	}
	return r
}

// ParseResolvedPost selects the exact requested post, never adjacent replies or
// recommendations returned in the same TweetDetail response.
func ParseResolvedPost(data []byte, id string) (ResolvedPost, error) {
	p, err := ParseDetailPost(data, id)
	if err != nil {
		return ResolvedPost{}, err
	}
	return resolvedPost(p), nil
}

// ParseDetailPost returns the requested post in the same archive form as a
// timeline page, including raw JSON, media assets and nested quotes.
func ParseDetailPost(data []byte, id string) (Post, error) {
	var root object
	if len(data) > 20<<20 || json.Unmarshal(data, &root) != nil {
		return Post{}, errors.New("推文响应无法解析，请稍后重试")
	}
	var found any
	var walk func(any)
	walk = func(v any) {
		if found != nil {
			return
		}
		switch x := v.(type) {
		case map[string]any:
			if first(str(x["rest_id"]), str(at(x, "legacy", "id_str"))) == id && at(x, "legacy") != nil && at(x, "core", "user_results") != nil {
				found = x
				return
			}
			for _, child := range x {
				walk(child)
			}
		case []any:
			for _, child := range x {
				walk(child)
			}
		}
	}
	walk(root["data"])
	if found != nil {
		p, err := parsePost(found)
		if err != nil {
			return Post{}, errors.New("推文数据不完整，无法解析媒体")
		}
		return p, nil
	}
	if len(array(root["errors"])) > 0 {
		_, err := ParsePage(data, "TweetDetail")
		return Post{}, err
	}
	return Post{}, fail("access", "未找到这条推文，可能已删除、无权访问，或 X 响应结构已变化")
}
