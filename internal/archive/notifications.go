package archive

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

type NotificationChannel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Enabled     bool   `json:"enabled"`
	Updates     bool   `json:"updates"`
	Alerts      bool   `json:"alerts"`
	UseProxy    bool   `json:"use_proxy"`
	BotToken    string `json:"bot_token"`
	ChatID      string `json:"chat_id"`
	ThreadID    int64  `json:"thread_id"`
	WebhookURL  string `json:"webhook_url"`
	BearerToken string `json:"bearer_token"`
	// MutedEvents lists event types this channel does not push, even when
	// their group (Updates or Alerts) is on. New types default to on.
	MutedEvents []string `json:"muted_events,omitempty"`
}

var botTokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)

func (c NotificationChannel) Validate() error {
	if !storageID.MatchString(c.ID) || strings.TrimSpace(c.Name) == "" || len(c.Name) > 100 {
		return errors.New("通知渠道名称或标识无效")
	}
	if c.Kind == "telegram" {
		if !botTokenPattern.MatchString(c.BotToken) || len(c.BotToken) > 256 || strings.TrimSpace(c.ChatID) == "" || len(c.ChatID) > 128 || c.ThreadID < 0 {
			return errors.New("请填写有效的 Bot Token、Chat ID 和非负的 Topic ID")
		}
	} else if c.Kind == "webhook" {
		u, e := url.Parse(c.WebhookURL)
		if e != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Fragment != "" {
			return errors.New("Webhook 必须为 HTTP(S) URL，不允许内嵌用户名密码或片段")
		}
		if strings.ContainsAny(c.BearerToken, "\r\n") {
			return errors.New("Bearer Token 不能包含换行")
		}
	} else {
		return errors.New("通知渠道仅支持 Telegram 或通用 Webhook")
	}
	if _, err := NormalizeMutedEvents(c.MutedEvents); err != nil {
		return err
	}
	return nil
}
func (c Config) ValidateNotifications() error {
	if len(c.NotificationChannels) > 16 {
		return errors.New("最多配置 16 个通知渠道")
	}
	seen := map[string]bool{}
	for _, v := range c.NotificationChannels {
		if err := v.Validate(); err != nil {
			return err
		}
		if seen[v.ID] {
			return errors.New("通知渠道 ID 重复")
		}
		seen[v.ID] = true
	}
	return nil
}

// NotificationEventType describes one kind of automatic notification. Group
// "updates" follows the channel's Updates switch, "alerts" follows Alerts.
type NotificationEventType struct {
	Type        string `json:"type"`
	Group       string `json:"group"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// NotificationEventTypes lists every automatic notification in display order.
// Test messages are always delivered and are not listed.
var NotificationEventTypes = []NotificationEventType{
	{"new_posts", "updates", "新动态", "监控账号有新归档的动态，附正文摘要，每个账号每轮合并一条"},
	{"username_changed", "alerts", "账号改名", "监控账号修改了用户名，归档继续使用原账号"},
	{"auth", "alerts", "Cookie 失效", "X 登录状态失效或受限，自动采集已暂停"},
	{"identity", "alerts", "身份校验失败", "账号身份无法确认或与绑定用户 ID 不符"},
	{"access", "alerts", "账号无法访问", "账号被冻结、设为保护、未找到或无权访问"},
	{"checkpoint", "alerts", "采集断点失效", "断点无法继续使用，账号监控已暂停，需要重置断点"},
	{"rate", "alerts", "X 请求限流", "X 返回限流，采集进入冷却期"},
	{"media_failed", "alerts", "媒体归档未完成", "部分图片或视频尚未归档"},
	{"collection_failed", "alerts", "连续采集失败", "同一账号连续失败 3 次及以上"},
	{"recovered", "alerts", "采集恢复", "上述异常解除后恢复正常采集"},
}

func notificationEventType(kind string) (NotificationEventType, bool) {
	for _, t := range NotificationEventTypes {
		if t.Type == kind {
			return t, true
		}
	}
	return NotificationEventType{}, false
}

// Wants reports whether this channel should push an event of the given type.
func (c NotificationChannel) Wants(kind string) bool {
	if kind == "test" {
		return true
	}
	if !c.Enabled {
		return false
	}
	for _, m := range c.MutedEvents {
		if m == kind {
			return false
		}
	}
	if t, ok := notificationEventType(kind); ok && t.Group == "updates" {
		return c.Updates
	}
	return c.Alerts
}

// NormalizeMutedEvents keeps known types once each, in display order.
func NormalizeMutedEvents(list []string) ([]string, error) {
	muted := map[string]bool{}
	for _, v := range list {
		if _, ok := notificationEventType(v); !ok {
			return nil, errors.New("未知的通知类型：" + v)
		}
		muted[v] = true
	}
	var out []string
	for _, t := range NotificationEventTypes {
		if muted[t.Type] {
			out = append(out, t.Type)
		}
	}
	return out, nil
}

func encodeMutedEvents(list []string) string { return strings.Join(list, ",") }
func decodeMutedEvents(raw string) []string {
	var out []string
	for _, v := range strings.Split(raw, ",") {
		// Drop types a newer or older version wrote that this one doesn't know.
		if _, ok := notificationEventType(v); ok {
			out = append(out, v)
		}
	}
	return out
}
