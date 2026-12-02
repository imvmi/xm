package archive

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/chromedp"
)

func TestResolvePostBrowserOffline(t *testing.T) {
	if os.Getenv("XM_BROWSER_TEST") != "1" {
		t.Skip("offline Chrome resolver fixture")
	}
	for _, tc := range []struct {
		name, body, kind string
		status           int64
	}{
		{"media", string(fixture(t, "timeline.json")), "", 200},
		{"auth", `{"errors":[{"code":89}]}`, "auth", 200},
		{"rate", `{"errors":[{"code":88}]}`, "rate", 429},
		{"deleted", `{"data":{"tweetResult":{"result":{"__typename":"TweetTombstone"}}}}`, "access", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup := func(ctx context.Context) error {
				err := chromedp.Do(ctx, chromedp.Func(func(c context.Context, target *chromedp.Target) error {
					_, err := cdp.Call(c, target, fetch.Enable, fetch.EnableParams{Patterns: []*fetch.RequestPattern{{URLPattern: "*"}}})
					return err
				}))
				if err != nil {
					return err
				}
				events := chromedp.Events(ctx, fetch.RequestPaused)
				go func() {
					for event, err := range events {
						if err != nil {
							return
						}
						body, contentType, status := "", "text/html", int64(200)
						switch {
						case strings.Contains(event.Request.URL, "/TweetDetail"):
							body, contentType, status = tc.body, "application/json", tc.status
							if strings.Contains(event.Request.URL, "999") {
								body, status = `{"errors":[{"code":89}]}`, 401
							}
						case strings.Contains(event.Request.URL, "/i/status/"):
							// Noise for another focal post must not fail this request. The
							// real response arrives before the window load event.
							body = `<html><body><script>(async()=>{await fetch('/i/api/graphql/fixture/TweetDetail?variables=%7B%22focalTweetId%22%3A%22999%22%7D');await fetch('/i/api/graphql/fixture/TweetDetail?variables=%7B%22focalTweetId%22%3A%221900000000000000001%22%7D');})()</script></body></html>`
						}
						_ = chromedp.Do(ctx, chromedp.Func(func(c context.Context, target *chromedp.Target) error {
							_, err := cdp.Call(c, target, fetch.FulfillRequest, fetch.FulfillRequestParams{RequestID: event.RequestID, ResponseCode: status, ResponseHeaders: []*fetch.HeaderEntry{{Name: "Content-Type", Value: contentType}}, Body: []byte(body)})
							return err
						}))
					}
				}()
				return nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			r, err := resolvePost(ctx, Config{Headless: true}, Cookies{AuthToken: "synthetic", CSRF: "synthetic"}, "https://x.com/alice/status/1900000000000000001", setup)
			if tc.kind != "" {
				if FailureKind(err) != tc.kind {
					t.Fatalf("wanted %s, got %v", tc.kind, err)
				}
				return
			}
			if err != nil || len(r.Media) != 2 || r.Media[1].URL != "https://video.twimg.com/high.mp4" {
				t.Fatalf("unexpected result %+v %v", r, err)
			}
		})
	}
}
