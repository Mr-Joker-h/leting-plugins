package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mr-Joker-h/leting-plugins/plugins/notify/internal/config"
)

const (
	telegramMessageLimit = 4096
	telegramBodyLimit    = 96 << 10
)

// SendResult is returned after a channel accepts a message.
type SendResult struct {
	MessageID string
}

// SendError describes a sanitized delivery error.
type SendError struct {
	Message    string
	Retryable  bool
	RetryAfter time.Duration
	StatusCode int
}

func (e *SendError) Error() string { return e.Message }

// Channel is the extensible push channel contract. Future channels (QQ, 微信,
// VoceChat, 飞书, 企业微信, 钉钉, Bark, Server酱, Webhook) can implement this
// interface using their own config fields.
type Channel interface {
	ID() string
	Send(ctx context.Context, cfg config.Config, msg Message) (SendResult, error)
}

// Telegram sends messages through the Telegram Bot API sendMessage endpoint.
type Telegram struct {
	Client *http.Client
}

// NewTelegram creates a Telegram channel sender.
func NewTelegram() *Telegram { return &Telegram{} }

// ID returns the channel identifier.
func (t *Telegram) ID() string { return config.ChannelTelegram }

// BuildText formats a message for Telegram, escaping HTML when needed and
// trimming content to the Bot API's 4096 character limit.
func BuildText(cfg config.Config, msg Message) string {
	parseMode := cfg.TelegramParseMode
	title := strings.TrimSpace(msg.Title)
	if title == "" {
		title = "乐听通知"
	}
	link := strings.TrimSpace(msg.Link)
	content := strings.TrimSpace(msg.Content)
	if parseMode == "HTML" {
		title = escapeHTML(title)
		content = escapeHTML(content)
		link = escapeHTML(link)
	}
	format := func(title, content, link string) string {
		var b strings.Builder
		if parseMode == "HTML" {
			b.WriteString("<b>")
			b.WriteString(title)
			b.WriteString("</b>")
		} else {
			b.WriteString(title)
		}
		if content != "" {
			b.WriteString("\n")
			b.WriteString(content)
		}
		if link != "" {
			b.WriteString("\n")
			b.WriteString(link)
		}
		return b.String()
	}

	text := format(title, content, link)
	if utf8.RuneCountInString(text) <= telegramMessageLimit {
		return text
	}
	contentRunes := []rune(content)
	for len(contentRunes) > 0 && utf8.RuneCountInString(text) > telegramMessageLimit {
		over := utf8.RuneCountInString(text) - telegramMessageLimit
		keep := len(contentRunes) - over - 1
		if keep < 0 {
			keep = 0
		}
		contentRunes = contentRunes[:keep]
		content = string(contentRunes)
		if content != "" {
			content += "…"
		}
		text = format(title, content, link)
		// If content became empty, the next iteration must not loop forever.
		if len(contentRunes) == 0 {
			break
		}
	}
	if utf8.RuneCountInString(text) <= telegramMessageLimit {
		return text
	}
	linkRunes := []rune(link)
	for len(linkRunes) > 0 && utf8.RuneCountInString(text) > telegramMessageLimit {
		over := utf8.RuneCountInString(text) - telegramMessageLimit
		keep := len(linkRunes) - over - 1
		if keep < 0 {
			keep = 0
		}
		linkRunes = linkRunes[:keep]
		link = string(linkRunes)
		if link != "" {
			link += "…"
		}
		text = format(title, content, link)
		if len(linkRunes) == 0 {
			break
		}
	}
	if utf8.RuneCountInString(text) <= telegramMessageLimit {
		return text
	}
	return truncateRunes(text, telegramMessageLimit)
}

func escapeHTML(s string) string {
	if s == "" {
		return s
	}
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max <= 0 {
		return ""
	}
	return string(runes[:max-1]) + "…"
}

// Send posts a sendMessage request to the Telegram Bot API.
func (t *Telegram) Send(ctx context.Context, cfg config.Config, msg Message) (SendResult, error) {
	token := strings.TrimSpace(cfg.TelegramBotToken)
	chatID := strings.TrimSpace(cfg.TelegramChatID)
	if token == "" {
		return SendResult{}, &SendError{Message: "未配置 Telegram Bot Token"}
	}
	if chatID == "" {
		return SendResult{}, &SendError{Message: "未配置 Telegram 通知对象 ID 或群组 ID"}
	}
	if cfg.Channel != "" && cfg.Channel != config.ChannelTelegram {
		return SendResult{}, &SendError{Message: "当前通知渠道不是 Telegram"}
	}

	text := BuildText(cfg, msg)
	payload := map[string]any{
		"chat_id": chatID,
		"text":    text,
	}
	if strings.TrimSpace(cfg.TelegramParseMode) == "HTML" {
		payload["parse_mode"] = "HTML"
	}
	if cfg.TelegramMessageThreadID > 0 {
		payload["message_thread_id"] = cfg.TelegramMessageThreadID
	}
	if cfg.TelegramDisableNotification {
		payload["disable_notification"] = true
	}
	if cfg.TelegramDisableWebPagePreview {
		payload["disable_web_page_preview"] = true
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return SendResult{}, &SendError{Message: "构造 Telegram 请求失败"}
	}

	client := t.client(cfg)
	if t.Client == nil {
		defer client.CloseIdleConnections()
	}
	endpoint := cfg.EffectiveAPIBase() + "/bot" + url.PathEscape(token) + "/sendMessage"
	reqCtx, cancel := context.WithTimeout(ctx, cfg.EffectiveTimeout())
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return SendResult{}, &SendError{Message: "构造 Telegram 请求失败"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		// net/http errors may embed the request URL containing the bot token.
		return SendResult{}, &SendError{
			Message:   "请求 Telegram API 失败：" + redactToken(err.Error(), token),
			Retryable: true,
		}
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, telegramBodyLimit))
	if readErr != nil {
		return SendResult{}, &SendError{Message: "读取 Telegram 响应失败", Retryable: true, StatusCode: resp.StatusCode}
	}
	var parsed struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		ErrorCode   int    `json:"error_code"`
		Result      struct {
			MessageID int64 `json:"message_id"`
		} `json:"result"`
		Parameters struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	_ = json.Unmarshal(raw, &parsed)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && parsed.OK {
		id := ""
		if parsed.Result.MessageID > 0 {
			id = fmt.Sprintf("%d", parsed.Result.MessageID)
		}
		return SendResult{MessageID: id}, nil
	}
	desc := strings.TrimSpace(parsed.Description)
	if desc == "" {
		desc = http.StatusText(resp.StatusCode)
	}
	retryAfter := time.Duration(parsed.Parameters.RetryAfter) * time.Second
	retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 || parsed.ErrorCode == 429 || parsed.ErrorCode >= 500
	if retryable && retryAfter <= 0 {
		retryAfter = time.Second
	}
	return SendResult{}, &SendError{
		Message:    fmt.Sprintf("Telegram API 返回错误（HTTP %d）：%s", resp.StatusCode, redactToken(desc, token)),
		Retryable:  retryable,
		RetryAfter: retryAfter,
		StatusCode: resp.StatusCode,
	}
}

func (t *Telegram) client(cfg config.Config) *http.Client {
	if t.Client != nil {
		return t.Client
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if rawProxy := strings.TrimSpace(cfg.Proxy); rawProxy != "" {
		if u, err := url.Parse(rawProxy); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	} else {
		transport.Proxy = http.ProxyFromEnvironment
	}
	return &http.Client{
		Transport: transport,
		Timeout:   cfg.EffectiveTimeout(),
	}
}

func redactToken(text, token string) string {
	if token == "" {
		return text
	}
	return strings.ReplaceAll(text, token, "***")
}

// IsRetryable reports whether a delivery error should be retried.
func IsRetryable(err error) bool {
	var se *SendError
	if errors.As(err, &se) {
		return se.Retryable
	}
	return false
}

// RetryAfter returns the server-provided retry delay when available.
func RetryAfter(err error) time.Duration {
	var se *SendError
	if errors.As(err, &se) {
		return se.RetryAfter
	}
	return 0
}
