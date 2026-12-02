package archive

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPostLink(t *testing.T) {
	for _, link := range []string{"https://x.com/alice/status/123", " https://twitter.com/alice/status/123?s=20 ", "https://mobile.twitter.com/alice/status/123/photo/2", "https://www.x.com/i/status/123/video/1", "https://x.com/i/web/status/123"} {
		id, canonical, err := PostLink(link)
		if err != nil || id != "123" || canonical != "https://x.com/i/status/123" {
			t.Fatalf("%s: %q %q %v", link, id, canonical, err)
		}
	}
	for _, link := range []string{"https://evil.test/a/status/123", "https://x.com.evil.test/a/status/123", "http://x.com/a/status/123", "https://x.com@evil.test/a/status/123", "https://a@x.com/a/status/123", "https://x.com:443/a/status/123", "https://x.com/a", "https://x.com/a/status/0", "https://x.com/a/status/-1", "https://x.com/a/status/123/anything", "https://x.com/a/status/123%2fphoto%2f1", "https://x.com/a/status/123456789012345678901", "123"} {
		if _, _, err := PostLink(link); err == nil {
			t.Fatal("accepted invalid link", link)
		}
	}
}

func TestParseResolvedPost(t *testing.T) {
	data := fixture(t, "timeline.json")
	r, err := ParseResolvedPost(data, "1900000000000000001")
	if err != nil || r.Username != "alice" || r.Text != "完整的长推文 & 中文" || len(r.Media) != 2 {
		t.Fatalf("unexpected result: %+v %v", r, err)
	}
	if r.Media[0].URL != "https://pbs.twimg.com/media/image.jpg?name=orig" || r.Media[1].URL != "https://video.twimg.com/high.mp4" || len(r.Media[1].Variants) != 2 {
		t.Fatal("did not choose original image / highest bitrate MP4", r.Media)
	}
	encoded, _ := json.Marshal(r)
	if strings.Contains(string(encoded), "m3u8") || strings.Contains(string(encoded), "raw") || strings.Contains(string(encoded), "1900000000000000002") {
		t.Fatal("response leaked raw payload or unrelated posts", string(encoded))
	}
	r, err = ParseResolvedPost(data, "1900000000000000002")
	if err != nil || r.Media == nil || len(r.Media) != 0 {
		t.Fatal("text-only tweet not represented as an empty media array", r, err)
	}
	r, err = ParseResolvedPost(data, "1900000000000000003")
	if err != nil || len(r.Media) != 1 || r.Media[0].Kind != "animated_gif" || r.Media[0].URL != "https://video.twimg.com/gif.mp4" {
		t.Fatal("reposted GIF not resolved", r, err)
	}
	if _, err := ParseResolvedPost(data, "999"); FailureKind(err) != "access" {
		t.Fatal("selected another tweet when focal tweet was absent", err)
	}
	for _, tc := range []struct{ body, kind string }{{`{"errors":[{"code":89}]}`, "auth"}, {`{"errors":[{"code":88}]}`, "rate"}, {`{"errors":[{"code":179}]}`, "access"}, {`{"data":{"tweetResult":{"result":{"__typename":"TweetTombstone"}}}}`, "access"}} {
		if _, err := ParseResolvedPost([]byte(tc.body), "123"); FailureKind(err) != tc.kind {
			t.Fatal("lost error classification", tc, err)
		}
	}
}

func TestResolvedMediaRejectsUntrustedURLs(t *testing.T) {
	for _, link := range []string{"javascript:alert(1)", "https://video.twimg.com.evil.test/a.mp4", "https://evil.test/a.jpg", "https://user:password@pbs.twimg.com/a", "https://pbs.twimg.com:444/a", "https://127.0.0.1/a", "http://pbs.twimg.com/a", "https://pbs.twimg.com/a#fragment"} {
		if directMediaURL(link) != "" {
			t.Fatal("unsafe URL", link)
		}
	}
	data := strings.ReplaceAll(string(fixture(t, "timeline.json")), "https://video.twimg.com/", "https://evil.test/")
	r, err := ParseResolvedPost([]byte(data), "1900000000000000001")
	if err != nil || r.Media[1].URL != "" || len(r.Media[1].Variants) != 0 {
		t.Fatal("untrusted variant accepted", r, err)
	}
	data = strings.ReplaceAll(string(fixture(t, "timeline.json")), "https://video.twimg.com/", "https://video-s.twimg.com/")
	r, err = ParseResolvedPost([]byte(data), "1900000000000000001")
	if err != nil || r.Media[1].URL != "https://video-s.twimg.com/high.mp4" {
		t.Fatal("alternate video CDN not supported", r, err)
	}
}
