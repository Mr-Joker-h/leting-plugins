package notify

import (
	"strings"

	"github.com/Mr-Joker-h/leting-plugins/plugins/notify/internal/config"
)

// Recipient mirrors the recipient metadata sent by the host.
type Recipient struct {
	ID          int64  `json:"id"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	Role        string `json:"role,omitempty"`
}

// NotificationEvent is the host payload for notification.created.
type NotificationEvent struct {
	NotificationID  int64       `json:"notificationId"`
	NotificationIDs []int64     `json:"notificationIds,omitempty"`
	Kind            string      `json:"kind"`
	Title           string      `json:"title"`
	Content         string      `json:"content"`
	Link            string      `json:"link"`
	CreatedAt       string      `json:"createdAt"`
	Audience        string      `json:"audience"`
	RequestedBy     int64       `json:"requestedBy,omitempty"`
	Recipient       *Recipient  `json:"recipient,omitempty"`
	Recipients      []Recipient `json:"recipients,omitempty"`
	SiteURL         string      `json:"siteUrl,omitempty"`
}

// Message is the normalized push message handed to a channel.
type Message struct {
	EventID  string
	Kind     string
	Title    string
	Content  string
	Link     string
	Audience string
}

// NormalizeAudience derives the notification audience when omitted.
func NormalizeAudience(ev NotificationEvent) string {
	audience := strings.ToLower(strings.TrimSpace(ev.Audience))
	if audience == "user" || audience == "admin" {
		return audience
	}
	if ev.Recipient != nil || ev.RequestedBy > 0 {
		return "user"
	}
	return "admin"
}

// BuildMessage resolves the event fields into a push message.
func BuildMessage(cfg config.Config, ev NotificationEvent) Message {
	title := strings.TrimSpace(ev.Title)
	if title == "" {
		title = "乐听通知"
	}
	content := strings.TrimSpace(ev.Content)
	link := strings.TrimSpace(ev.Link)
	if link != "" && !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") {
		if site := strings.TrimRight(strings.TrimSpace(ev.SiteURL), "/"); site != "" {
			link = site + "/" + strings.TrimLeft(link, "/")
		}
	}
	return Message{
		Kind:     strings.TrimSpace(ev.Kind),
		Title:    title,
		Content:  content,
		Link:     link,
		Audience: NormalizeAudience(ev),
	}
}

// ShouldDeliver applies the plugin's own switch and configuration checks.
// Cross-plugin routing (recipient scope, notification kinds) is handled by the
// host notification center before events are dispatched.
func ShouldDeliver(cfg config.Config, _ NotificationEvent) (bool, string) {
	if !cfg.Enabled {
		return false, "disabled"
	}
	if !config.IsKnownChannel(cfg.Channel) {
		return false, "unknown_channel"
	}
	if !config.ChannelImplemented(cfg.Channel) {
		return false, "channel_not_implemented"
	}
	if cfg.Channel == config.ChannelTelegram &&
		(strings.TrimSpace(cfg.TelegramBotToken) == "" || strings.TrimSpace(cfg.TelegramChatID) == "") {
		return false, "not_configured"
	}
	return true, ""
}

// SkipReasonText returns a human readable Chinese reason for logs/UI.
func SkipReasonText(reason string) string {
	switch reason {
	case "disabled":
		return "通知推送总开关已关闭"
	case "unknown_channel":
		return "未知的通知渠道"
	case "channel_not_implemented":
		return "当前通知渠道尚未实现"
	case "not_configured":
		return "Telegram 凭据或通知对象尚未配置"
	case "invalid_event":
		return "事件内容无效，缺少标题与正文"
	default:
		return reason
	}
}
