// Package config holds the notification plugin configuration model, defaults,
// validation and host-pushed settings merging rules.
package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// DefaultTimeoutSeconds bounds outbound push requests when unset.
	DefaultTimeoutSeconds = 10
	// MinTimeoutSeconds and MaxTimeoutSeconds bound timeoutSeconds.
	MinTimeoutSeconds = 1
	MaxTimeoutSeconds = 60
	// DefaultTelegramAPIBase is the official Telegram Bot API endpoint.
	DefaultTelegramAPIBase = "https://api.telegram.org"
	// MaxSecretRunes bounds secret field values.
	MaxSecretRunes = 4096
)

const (
	ChannelTelegram   = "telegram"
	ChannelQQ         = "qq"
	ChannelWeChat     = "wechat"
	ChannelVoceChat   = "vocechat"
	ChannelFeishu     = "feishu"
	ChannelWeCom      = "wecom"
	ChannelDingTalk   = "dingtalk"
	ChannelBark       = "bark"
	ChannelServerChan = "serverchan"
	ChannelWebhook    = "webhook"
)

// ChannelInfo describes a push channel supported or planned by this plugin.
// Future channels reuse the plugin-level fields (enabled, channel,
// timeoutSeconds, proxy) and only need their own credentials/target fields and
// sender implementation. Cross-plugin routing settings (recipient scope, kind
// filter, site URL) live in the host notification center.
type ChannelInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Implemented bool   `json:"implemented"`
}

// Channels is the canonical channel registry exposed to the host UI and RPC.
var Channels = []ChannelInfo{
	{ID: ChannelTelegram, Label: "Telegram", Implemented: true},
	{ID: ChannelQQ, Label: "QQ", Implemented: false},
	{ID: ChannelWeChat, Label: "微信", Implemented: false},
	{ID: ChannelVoceChat, Label: "VoceChat", Implemented: false},
	{ID: ChannelFeishu, Label: "飞书", Implemented: false},
	{ID: ChannelWeCom, Label: "企业微信", Implemented: false},
	{ID: ChannelDingTalk, Label: "钉钉", Implemented: false},
	{ID: ChannelBark, Label: "Bark", Implemented: false},
	{ID: ChannelServerChan, Label: "Server酱", Implemented: false},
	{ID: ChannelWebhook, Label: "通用 Webhook", Implemented: false},
}

// Config is the persisted plugin configuration. Shared notification routing
// preferences (recipient scope, kind filter, site URL) are configured in the
// host notification center and applied by the host before events arrive.
type Config struct {
	Enabled                       bool   `json:"enabled"`
	Channel                       string `json:"channel"`
	TimeoutSeconds                int    `json:"timeoutSeconds"`
	Proxy                         string `json:"proxy"`
	TelegramBotToken              string `json:"telegramBotToken"`
	TelegramChatID                string `json:"telegramChatId"`
	TelegramAPIBase               string `json:"telegramApiBase"`
	TelegramParseMode             string `json:"telegramParseMode"`
	TelegramMessageThreadID       int    `json:"telegramMessageThreadId"`
	TelegramDisableNotification   bool   `json:"telegramDisableNotification"`
	TelegramDisableWebPagePreview bool   `json:"telegramDisableWebPagePreview"`
	UpdatedAt                     string `json:"updatedAt,omitempty"`
}

// Default returns the default configuration used on first start.
func Default() Config {
	return Config{
		Enabled:                       true,
		Channel:                       ChannelTelegram,
		TimeoutSeconds:                DefaultTimeoutSeconds,
		TelegramAPIBase:               DefaultTelegramAPIBase,
		TelegramParseMode:             "HTML",
		TelegramDisableWebPagePreview: true,
	}
}

// EffectiveAPIBase returns the configured Telegram API base or the default.
func (c Config) EffectiveAPIBase() string {
	base := strings.TrimSpace(c.TelegramAPIBase)
	if base == "" {
		return DefaultTelegramAPIBase
	}
	return strings.TrimRight(base, "/")
}

// EffectiveTimeout returns the outbound request timeout.
func (c Config) EffectiveTimeout() time.Duration {
	seconds := c.TimeoutSeconds
	if seconds < MinTimeoutSeconds || seconds > MaxTimeoutSeconds {
		seconds = DefaultTimeoutSeconds
	}
	return time.Duration(seconds) * time.Second
}

// Normalize trims user-editable fields.
func (c Config) Normalize() Config {
	c.Channel = strings.ToLower(strings.TrimSpace(c.Channel))
	if c.Channel == "" {
		c.Channel = ChannelTelegram
	}
	c.Proxy = strings.TrimSpace(c.Proxy)
	c.TelegramBotToken = strings.TrimSpace(c.TelegramBotToken)
	c.TelegramChatID = strings.TrimSpace(c.TelegramChatID)
	c.TelegramAPIBase = strings.TrimRight(strings.TrimSpace(c.TelegramAPIBase), "/")
	c.TelegramParseMode = strings.TrimSpace(c.TelegramParseMode)
	if c.TelegramParseMode == "" {
		c.TelegramParseMode = "HTML"
	}
	if c.TelegramAPIBase == "" {
		c.TelegramAPIBase = DefaultTelegramAPIBase
	}
	return c
}

// IsKnownChannel reports whether id appears in the channel registry.
func IsKnownChannel(id string) bool {
	for _, ch := range Channels {
		if ch.ID == id {
			return true
		}
	}
	return false
}

// ChannelImplemented reports whether id is implemented in this release.
func ChannelImplemented(id string) bool {
	for _, ch := range Channels {
		if ch.ID == id {
			return ch.Implemented
		}
	}
	return false
}

var (
	telegramTokenPattern = regexp.MustCompile(`^[0-9]{5,20}:[A-Za-z0-9_-]{10,128}$`)
	telegramChatPattern  = regexp.MustCompile(`^(?:-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{4,31})$`)
)

// Validate checks configuration fields and returns field -> Chinese message.
func Validate(c Config) map[string]string {
	fields := make(map[string]string)
	c = c.Normalize()

	if !IsKnownChannel(c.Channel) {
		fields["channel"] = "未知的通知渠道"
	} else if !ChannelImplemented(c.Channel) {
		fields["channel"] = "当前版本仅实现 Telegram 渠道，请选择 Telegram 或等待后续版本"
	}
	if c.TimeoutSeconds < MinTimeoutSeconds || c.TimeoutSeconds > MaxTimeoutSeconds {
		fields["timeoutSeconds"] = fmt.Sprintf("请求超时需为 %d 到 %d 秒", MinTimeoutSeconds, MaxTimeoutSeconds)
	}
	if c.Proxy != "" {
		if msg := validateHTTPURL(c.Proxy, true); msg != "" {
			fields["proxy"] = "出站代理" + msg
		}
	}
	if utf8.RuneCountInString(c.TelegramBotToken) > MaxSecretRunes || hasControl(c.TelegramBotToken) {
		fields["telegramBotToken"] = "Bot Token 格式不正确"
	} else if c.TelegramBotToken != "" && !telegramTokenPattern.MatchString(c.TelegramBotToken) {
		fields["telegramBotToken"] = "Bot Token 格式应类似 123456789:AAH...，请向 @BotFather 获取"
	}
	if c.TelegramChatID != "" && !telegramChatPattern.MatchString(c.TelegramChatID) {
		fields["telegramChatId"] = "请填写 Telegram 用户数字 ID（如 123456789）、群组 ID（如 -1001234567890）或 @channelusername"
	}
	if c.TelegramAPIBase != "" {
		if utf8.RuneCountInString(c.TelegramAPIBase) > 300 {
			fields["telegramApiBase"] = "Telegram API 地址最多 300 个字符"
		} else if msg := validateHTTPURL(c.TelegramAPIBase, false); msg != "" {
			fields["telegramApiBase"] = "Telegram API 地址" + msg
		}
	}
	if c.TelegramParseMode != "HTML" && c.TelegramParseMode != "plain" {
		fields["telegramParseMode"] = "消息格式仅支持 HTML 或纯文本"
	}
	if c.TelegramMessageThreadID < 0 || c.TelegramMessageThreadID > 999999999 {
		fields["telegramMessageThreadId"] = "群组话题 ID 需为 0 到 999999999 的整数"
	}

	if c.Enabled {
		if c.Channel == ChannelTelegram {
			if c.TelegramBotToken == "" {
				fields["telegramBotToken"] = "启用 Telegram 推送前请填写 Bot Token"
			}
			if c.TelegramChatID == "" {
				fields["telegramChatId"] = "启用 Telegram 推送前请填写通知对象 ID 或群组 ID"
			}
		}
	}
	return fields
}

func validateHTTPURL(raw string, allowUserInfo bool) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "必须是合法的 http:// 或 https:// 地址"
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "仅支持 http:// 或 https:// 地址"
	}
	if !allowUserInfo && u.User != nil {
		return "不能包含用户名或密码"
	}
	return ""
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// FirstFieldError returns a deterministic summary of validation failures.
func FirstFieldError(fields map[string]string) string {
	order := []string{
		"enabled", "channel", "timeoutSeconds", "proxy",
		"telegramBotToken", "telegramChatId", "telegramApiBase",
		"telegramParseMode", "telegramMessageThreadId",
	}
	for _, key := range order {
		if msg := fields[key]; msg != "" {
			return msg
		}
	}
	for _, msg := range fields {
		if msg != "" {
			return msg
		}
	}
	return "配置校验失败"
}

// Last4 returns the last 4 runes of a secret for masked display.
func Last4(secret string) string {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return ""
	}
	runes := []rune(secret)
	if len(runes) <= 4 {
		return "****"
	}
	return string(runes[len(runes)-4:])
}

type storedState struct {
	Version   int    `json:"version"`
	Config    Config `json:"config"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// ApplyValues merges host-pushed raw JSON values onto cur. The host normally
// pushes the complete settings map (including schema defaults); partial maps
// keep existing values. Unknown keys are ignored for forward compatibility.
func ApplyValues(cur Config, values map[string]json.RawMessage) (Config, map[string]string) {
	next := cur
	fullPush := false
	for _, key := range []string{"enabled", "channel", "timeoutSeconds"} {
		if _, ok := values[key]; ok {
			fullPush = true
			break
		}
	}
	if fullPush {
		next = Default()
		// A full push omits unset/cleared secrets.
		next.TelegramBotToken = ""
	}
	fields := make(map[string]string)
	setErr := func(key, msg string) {
		if _, exists := fields[key]; !exists {
			fields[key] = msg
		}
	}
	decodeString := func(key string, raw json.RawMessage, dst *string, keepOnEmpty bool) {
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "null" {
			*dst = ""
			return
		}
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			setErr(key, "必须为字符串")
			return
		}
		if strings.TrimSpace(v) == "" && keepOnEmpty {
			return
		}
		*dst = v
	}
	decodeBool := func(key string, raw json.RawMessage, dst *bool) {
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "null" {
			return
		}
		var v bool
		if err := json.Unmarshal(raw, &v); err != nil {
			setErr(key, "必须为布尔值")
			return
		}
		*dst = v
	}
	decodeInt := func(key string, raw json.RawMessage, dst *int) {
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "null" {
			*dst = 0
			return
		}
		var v int
		if err := json.Unmarshal(raw, &v); err != nil {
			setErr(key, "必须为整数")
			return
		}
		*dst = v
	}

	for key, raw := range values {
		switch key {
		case "enabled":
			decodeBool(key, raw, &next.Enabled)
		case "channel":
			decodeString(key, raw, &next.Channel, false)
		case "timeoutSeconds":
			decodeInt(key, raw, &next.TimeoutSeconds)
			if next.TimeoutSeconds == 0 && strings.TrimSpace(string(raw)) == "null" {
				next.TimeoutSeconds = DefaultTimeoutSeconds
			}
		case "proxy":
			decodeString(key, raw, &next.Proxy, false)
		case "telegramBotToken":
			trimmed := strings.TrimSpace(string(raw))
			if trimmed == "null" {
				next.TelegramBotToken = ""
				continue
			}
			var v string
			if err := json.Unmarshal(raw, &v); err != nil {
				setErr(key, "Bot Token 必须为字符串")
				continue
			}
			v = strings.TrimSpace(v)
			if v == "__KEEP__" || (v == "" && !fullPush) {
				continue
			}
			next.TelegramBotToken = v
		case "telegramChatId":
			decodeString(key, raw, &next.TelegramChatID, false)
		case "telegramApiBase":
			decodeString(key, raw, &next.TelegramAPIBase, false)
		case "telegramParseMode":
			decodeString(key, raw, &next.TelegramParseMode, false)
		case "telegramMessageThreadId":
			decodeInt(key, raw, &next.TelegramMessageThreadID)
		case "telegramDisableNotification":
			decodeBool(key, raw, &next.TelegramDisableNotification)
		case "telegramDisableWebPagePreview":
			decodeBool(key, raw, &next.TelegramDisableWebPagePreview)
		}
	}
	next = next.Normalize()
	for k, v := range Validate(next) {
		if _, exists := fields[k]; !exists {
			fields[k] = v
		}
	}
	return next, fields
}
