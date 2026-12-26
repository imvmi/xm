package web

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"xm/internal/archive"
	"xm/internal/database"
)

const (
	notificationExcerptPosts = 3
	notificationExcerptRunes = 140
	// Deleted posts are skipped; bound how many are read looking for others.
	notificationExcerptScan = 20
)

// Used when the stored message does not explain a structured failure kind.
var notificationFallbackMessage = map[string]string{
	"auth":       "采集账号受限",
	"access":     archive.AccountUnavailableMessage,
	"identity":   "账号身份",
	"checkpoint": "请重置断点",
}

// notificationAttention returns the diagnosis shown on the account page, so an
// alert never names a different cause. Stored error text itself is not sent.
func notificationAttention(m Monitor, kind string) *MonitorAttention {
	v := monitorAttention(m)
	if fallback := notificationFallbackMessage[kind]; fallback != "" && (v == nil || v.Code == "collection_failed") {
		v = monitorAttention(Monitor{UserID: m.UserID, LastError: fallback, LastStatus: "failed"})
	}
	return v
}

func cookieNotificationText() (title, message string) {
	v := notificationAttention(Monitor{}, "auth")
	return "XM · " + v.Label, "自动采集已暂停。" + v.Suggestion
}

func rateNotificationText(until, now int64) string {
	wait := "采集已进入冷却期"
	if minutes := (until - now + 59) / 60; minutes >= 120 {
		wait = fmt.Sprintf("采集暂停约 %d 小时", (minutes+30)/60)
	} else if minutes > 0 {
		wait = fmt.Sprintf("采集暂停约 %d 分钟", minutes)
	}
	return "X 返回限流，" + wait + "，结束后自动重试。"
}

func collectionFailedText(name string, failures int, v *MonitorAttention) string {
	text := fmt.Sprintf("@%s 已连续失败 %d 次，系统正在退避重试。", name, failures)
	if v == nil || v.Code == "collection_failed" {
		return text + "请在任务中查看错误详情。"
	}
	return text + "\n原因：" + v.Label + "。" + v.Suggestion
}

// newPostsText summarizes the newest posts among ids, which it may reorder.
func newPostsText(tx *database.Tx, ids []string, count int) (string, error) {
	// Post IDs are decimal numbers that grow over time.
	slices.SortFunc(ids, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(b, a)
	})
	excerpts := []string{}
	for _, id := range ids[:min(len(ids), notificationExcerptScan)] {
		if len(excerpts) == notificationExcerptPosts {
			break
		}
		text, err := postExcerpt(tx, id)
		if err != nil {
			return "", err
		}
		if text != "" {
			excerpts = append(excerpts, text)
		}
	}
	head := fmt.Sprintf("本轮新增归档 %d 条动态", count)
	if len(excerpts) == 0 {
		return head + "，请登录 XM 查看正文和媒体。", nil
	}
	if count > 1 {
		for i := range excerpts {
			excerpts[i] = fmt.Sprintf("%d. %s", i+1, excerpts[i])
		}
	}
	foot := "请登录 XM 查看全文和媒体。"
	if count > len(excerpts) {
		foot = fmt.Sprintf("以上为其中 %d 条，%s", len(excerpts), foot)
	}
	return head + "：\n\n" + strings.Join(excerpts, "\n\n") + "\n\n" + foot, nil
}

// postExcerpt returns "" for a post that was deleted from the archive.
func postExcerpt(tx *database.Tx, id string) (string, error) {
	var text, replyTo, raw string
	var hidden int64
	err := tx.QueryRow("SELECT text,reply_to,raw_json,hidden_at FROM posts WHERE id=?", id).Scan(&text, &replyTo, &raw, &hidden)
	if errors.Is(err, sql.ErrNoRows) || err == nil && hidden != 0 {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	details := archive.ParsePostDetails([]byte(raw))
	prefix := ""
	if details.Repost != nil {
		prefix = "转推 @" + details.Repost.Username + "："
		text = strings.TrimPrefix(text, "RT: ")
	} else if replyTo != "" {
		prefix = "回复："
	}
	text = excerptText(text, details.Links)
	if text == "" {
		if text, err = mediaExcerpt(tx, id); err != nil {
			return "", err
		}
	}
	return prefix + text, nil
}

var shortLinkPattern = regexp.MustCompile(`https?://t\.co/[A-Za-z0-9]+`)

// excerptText names the site behind each short link. A short link with no known
// address only points to the post's own media or quote, so it is dropped.
func excerptText(text string, links []archive.TextLink) string {
	text = shortLinkPattern.ReplaceAllStringFunc(text, func(short string) string {
		for _, link := range links {
			if link.URL == short {
				if u, err := url.Parse(link.Expanded); err == nil && u.Host != "" {
					return "[链接 " + strings.TrimPrefix(u.Hostname(), "www.") + "]"
				}
			}
		}
		return ""
	})
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > notificationExcerptRunes {
		return strings.TrimSpace(string(runes[:notificationExcerptRunes])) + "…"
	}
	return string(runes)
}

func mediaExcerpt(tx *database.Tx, id string) (string, error) {
	var photos, videos int
	err := tx.QueryRow("SELECT COALESCE(SUM(CASE WHEN kind='photo' THEN 1 ELSE 0 END),0),COALESCE(SUM(CASE WHEN kind IN ('video','animated_gif') THEN 1 ELSE 0 END),0) FROM media WHERE post_id=?", id).Scan(&photos, &videos)
	parts := []string{}
	if photos > 0 {
		parts = append(parts, fmt.Sprintf("%d 张图片", photos))
	}
	if videos > 0 {
		parts = append(parts, fmt.Sprintf("%d 个视频", videos))
	}
	if len(parts) == 0 {
		return "[无文字内容]", err
	}
	return "[" + strings.Join(parts, "，") + "]", err
}

func rateCooldown(tx *database.Tx) (until, now int64, err error) {
	err = tx.QueryRow("SELECT value FROM web_state WHERE `key`='cooldown_until'").Scan(&until)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return until, time.Now().Unix(), err
}
