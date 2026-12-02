package archive

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/chromedp/cdproto"
	"github.com/chromedp/cdproto/cdp"
)

type resolverProtocolSession struct {
	cdp.Session
	call func(string, any) error
}

func (s resolverProtocolSession) Call(_ context.Context, method string, params, result any) error {
	return s.call(method, params)
}

func TestResolverMediaBlockingCompatibility(t *testing.T) {
	invalidParams := &cdproto.Error{Code: -32602, Message: "Invalid parameters: mandatory field urls missing"}
	disconnected := errors.New("connection closed")
	for _, tc := range []struct {
		name          string
		first, second error
		calls         int
	}{
		{"current", nil, nil, 1},
		{"legacy", invalidParams, nil, 2},
		{"legacy_rejected", invalidParams, disconnected, 2},
		{"disconnected", disconnected, nil, 1},
		{"unsupported_method", &cdproto.Error{Code: -32601, Message: "method missing"}, nil, 1},
		{"cancelled", context.Canceled, nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			session := resolverProtocolSession{call: func(method string, params any) error {
				calls++
				if method != "Network.setBlockedURLs" {
					t.Fatal("unexpected command", method)
				}
				raw, err := json.Marshal(params)
				if err != nil {
					t.Fatal(err)
				}
				var payload struct {
					URLs     []string `json:"urls"`
					Patterns []struct {
						URL   string `json:"urlPattern"`
						Block bool   `json:"block"`
					} `json:"urlPatterns"`
				}
				if err := json.Unmarshal(raw, &payload); err != nil {
					t.Fatal(err)
				}
				want := []string{"https://pbs.twimg.com/*", "https://video.twimg.com/*", "https://video-s.twimg.com/*"}
				if calls == 1 {
					if len(payload.URLs) != 0 || len(payload.Patterns) != len(want) {
						t.Fatal("wrong current schema", string(raw))
					}
					for i, p := range payload.Patterns {
						if p.URL != want[i] || !p.Block {
							t.Fatal("media not blocked", string(raw))
						}
					}
					return tc.first
				}
				if len(payload.Patterns) != 0 || len(payload.URLs) != len(want) {
					t.Fatal("wrong legacy schema", string(raw))
				}
				for i, u := range payload.URLs {
					if u != want[i] {
						t.Fatal("legacy media not blocked", string(raw))
					}
				}
				return tc.second
			}}
			got := blockResolverMedia(context.Background(), session)
			want := tc.first
			if tc.calls == 2 {
				want = tc.second
			}
			if !errors.Is(got, want) || calls != tc.calls {
				t.Fatalf("got %v (%d calls), want %v (%d calls)", got, calls, want, tc.calls)
			}
		})
	}
}

func TestResolverSetupFailureDoesNotMislabelOrLeak(t *testing.T) {
	for _, cause := range []error{&cdproto.Error{Code: -32602, Message: "secret-auth-token"}, errors.New("secret-auth-token")} {
		err := resolverSetupFailure("阻止媒体下载", cause)
		if FailureKind(err) != "browser_setup" || !strings.Contains(err.Error(), "阻止媒体下载") || strings.Contains(err.Error(), "secret-auth-token") || strings.Contains(err.Error(), "无法连接 CDP") {
			t.Fatal("incorrect setup diagnostic", err)
		}
	}
}
