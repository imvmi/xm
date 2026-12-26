package web

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"xm/internal/archive"
)

// The alert and the account page must name the same cause for the same run.
func TestNotificationReasonMatchesAccountPage(t *testing.T) {
	for _, tc := range []struct {
		kind, reason, message, code, event string
		runs                               int
	}{
		{"access", "suspended", archive.AccountSuspendedMessage, "suspended", "access", 1},
		{"access", "not_found", archive.AccountNotFoundMessage, "username_unavailable", "access", 1},
		{"access", "protected", archive.AccountProtectedMessage, "protected", "access", 1},
		{"access", "unavailable", archive.AccountUnavailableMessage, "unavailable", "access", 1},
		{"identity", "identity_conflict", archive.AccountIdentityConflictMessage + "（原 ID：42，当前 ID：99）", "identity_conflict", "identity", 1},
		{"identity", "", "未能确认目标用户 ID，未保存推文", "identity_unresolved", "identity", 1},
		{"auth", "", "采集账号受限或需要人工验证，请在浏览器处理", "auth", "auth", 1},
		{"auth", "", "X 要求重新登录或人工验证，请在浏览器处理后重新导入 Cookie", "auth", "auth", 1},
		{"checkpoint", "", "X 分页断点失效或未能应用，已暂停以避免重复读取；请重置断点后重试", "checkpoint", "checkpoint", 1},
		{"checkpoint", "", "分页断点与目标身份不符，已暂停；请重置断点后重试", "checkpoint", "checkpoint", 1},
		{"transient", "", "未找到 X 用户数据，可能无权访问或页面响应结构已变化", "unavailable", "collection_failed", 3},
	} {
		t.Run(tc.message, func(t *testing.T) {
			a := testApp(t)
			notificationFixture(t, a)
			seedMonitor(t, a, "alice")
			a.scheduler.collect = func(context.Context, archive.Config, archive.Cookies, string, archive.TargetIdentity, int, bool, func(archive.Page) error) (archive.Collection, error) {
				return archive.Collection{}, &archive.Failure{Kind: tc.kind, Reason: tc.reason, Message: tc.message}
			}
			for range tc.runs {
				runCollection(t, a)
			}
			list, err := monitors(a.store.DB)
			if err != nil || len(list) != 1 || list[0].Attention == nil || list[0].Attention.Code != tc.code {
				t.Fatal(list, err)
			}
			all := events(t, a)
			if len(all) != 1 || all[0].Type != tc.event {
				t.Fatal(all)
			}
			text, shown := all[0].Title+"\n"+all[0].Message, list[0].Attention
			if !strings.Contains(text, shown.Label) || !strings.Contains(text, shown.Suggestion) {
				t.Fatalf("alert %q does not match page %+v", text, shown)
			}
		})
	}
}

func TestNotificationReasonChangeAndUnknownReason(t *testing.T) {
	a := testApp(t)
	notificationFixture(t, a)
	m := Monitor{Username: "alice", LastStatus: "failed", LastError: "raw-secret-never-send"}
	if err := a.prepareNotifications(m); err != nil {
		t.Fatal(err)
	}
	record := func(want int) NotificationEvent {
		t.Helper()
		if err := a.recordNotifications(a.Config(), m, false, false, "access", 1); err != nil {
			t.Fatal(err)
		}
		all := events(t, a)
		if len(all) != want {
			t.Fatal(want, all)
		}
		return all[want-1]
	}
	if e := record(1); e.Title != "XM · 账号不可访问，原因未确认" || strings.Contains(e.Message, "secret") {
		t.Fatal(e)
	}
	record(1)
	m.LastError = archive.AccountSuspendedMessage
	if e := record(2); e.Title != "XM · 账号已被冻结" {
		t.Fatal(e)
	}
	record(2)
}

func TestRateNotificationText(t *testing.T) {
	for until, want := range map[int64]string{0: "进入冷却期", 1300: "约 5 分钟", 1000 + 3*3600: "约 3 小时"} {
		if got := rateNotificationText(until, 1000); !strings.Contains(got, want) {
			t.Fatal(until, got)
		}
	}
}

func TestNewPostsExcerpts(t *testing.T) {
	a := testApp(t)
	notificationFixture(t, a)
	m := Monitor{Username: "alice", LastSuccess: 1}
	if err := a.prepareNotifications(m); err != nil {
		t.Fatal(err)
	}
	send := func(posts ...archive.Post) string {
		t.Helper()
		if err := a.store.SavePosts("alice", posts); err != nil {
			t.Fatal(err)
		}
		if posts[0].ID == "99" {
			if _, err := a.store.DB.Exec("UPDATE posts SET hidden_at=1 WHERE id='99'"); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.recordNotifications(a.Config(), m, true, false, "", 0); err != nil {
			t.Fatal(err)
		}
		all := events(t, a)
		return all[len(all)-1].Message
	}
	long := strings.Repeat("长", notificationExcerptRunes+1)
	got := send(archive.Post{ID: "9", Text: long})
	if want := "本轮新增归档 1 条动态：\n\n" + long[:len("长")*notificationExcerptRunes] + "…\n\n请登录 XM 查看全文和媒体。"; got != want {
		t.Fatal(got)
	}

	link := json.RawMessage(`{"legacy":{"entities":{"urls":[{"url":"https://t.co/a","expanded_url":"https://www.example.com/x?y=1"}]}}}`)
	repost := json.RawMessage(`{"legacy":{"retweeted_status_result":{"result":{"rest_id":"5","core":{"user_results":{"result":{"core":{"screen_name":"bob"}}}},"legacy":{}}}}}`)
	got = send(
		archive.Post{ID: "99", Text: "DELETED"},
		archive.Post{ID: "10", Text: "OLDEST"},
		archive.Post{ID: "98", Text: "first\n\nline https://t.co/a https://t.co/media", Raw: link},
		archive.Post{ID: "100", Text: "RT: shared", RepostID: "5", Raw: repost},
		archive.Post{ID: "97", Text: "https://t.co/media", ReplyTo: "1", Assets: []archive.Asset{{ID: "1", Kind: "photo", URL: "https://pbs.twimg.com/1.jpg"}, {ID: "2", Kind: "video", URL: "https://video.twimg.com/2.mp4"}}},
	)
	want := fmt.Sprintf("本轮新增归档 5 条动态：\n\n%s\n\n%s\n\n%s\n\n以上为其中 3 条，请登录 XM 查看全文和媒体。",
		"1. 转推 @bob：shared", "2. first line [链接 example.com]", "3. 回复：[1 张图片，1 个视频]")
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestCheckpointNotificationAfterResetAndRecovery(t *testing.T) {
	a := testApp(t)
	notificationFixture(t, a)
	seedMonitor(t, a, "alice")
	b := login(t, a)
	failing := true
	a.scheduler.collect = func(context.Context, archive.Config, archive.Cookies, string, archive.TargetIdentity, int, bool, func(archive.Page) error) (archive.Collection, error) {
		if failing {
			return archive.Collection{}, &archive.Failure{Kind: "checkpoint", Message: "请重置断点"}
		}
		return archive.Collection{HistoryComplete: true}, nil
	}
	reset := func() {
		t.Helper()
		ok(t, b.request("POST", "/api/monitors/alice/reset-progress", nil, "http://localhost", true), 200)
	}
	runCollection(t, a)
	reset()
	runCollection(t, a)
	if all := events(t, a); len(all) != 2 || all[1].Type != "checkpoint" {
		t.Fatal("repeat failure after a reset was not reported", all)
	}
	failing = false
	reset()
	runCollection(t, a)
	if all := events(t, a); len(all) != 3 || all[2].Type != "recovered" {
		t.Fatal("recovery was not reported", all)
	}
}
