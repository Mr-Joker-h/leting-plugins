package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func validConfig() Config {
	cfg := Default()
	cfg.TelegramBotToken = "123456789:AAHabcdefghijklmnopqrstuvwxyz"
	cfg.TelegramChatID = "-1001234567890"
	return cfg
}

func TestValidateDefaultRequiresTelegramCredentialsWhenEnabled(t *testing.T) {
	fields := Validate(Default())
	if fields["telegramBotToken"] == "" || fields["telegramChatId"] == "" {
		t.Fatalf("expected required credential errors, got %+v", fields)
	}
	if fields := Validate(validConfig()); len(fields) != 0 {
		t.Fatalf("valid config rejected: %+v", fields)
	}
}

func TestValidateAllowsDisabledWithoutCredentials(t *testing.T) {
	cfg := Default()
	cfg.Enabled = false
	if fields := Validate(cfg); len(fields) != 0 {
		t.Fatalf("disabled config with empty credentials should pass: %+v", fields)
	}
}

func TestValidateChannelAndFields(t *testing.T) {
	cfg := validConfig()
	cfg.Channel = ChannelFeishu
	if fields := Validate(cfg); fields["channel"] == "" {
		t.Fatalf("unimplemented channel should be rejected: %+v", fields)
	}
	cfg = validConfig()
	cfg.Proxy = "socks5://127.0.0.1:1080"
	cfg.TelegramChatID = "not a chat"
	cfg.TelegramParseMode = "MarkdownV2"
	cfg.TelegramMessageThreadID = -1
	fields := Validate(cfg)
	for _, key := range []string{"proxy", "telegramChatId", "telegramParseMode", "telegramMessageThreadId"} {
		if fields[key] == "" {
			t.Fatalf("expected %s error, got %+v", key, fields)
		}
	}
	cfg = validConfig()
	cfg.TelegramChatID = "@leting_channel"
	if fields := Validate(cfg); len(fields) != 0 {
		t.Fatalf("@channel target should pass: %+v", fields)
	}
	cfg.TelegramChatID = "123456789"
	if fields := Validate(cfg); len(fields) != 0 {
		t.Fatalf("numeric user target should pass: %+v", fields)
	}
}

func TestApplyValuesFullPushClearsSecretWhenOmitted(t *testing.T) {
	cur := validConfig()
	cur.Proxy = "http://127.0.0.1:7890"
	raw := map[string]json.RawMessage{
		"enabled":        json.RawMessage(`true`),
		"channel":        json.RawMessage(`"telegram"`),
		"proxy":          json.RawMessage(`"http://127.0.0.1:7891"`),
		"telegramChatId": json.RawMessage(`"-100999"`),
	}
	next, fields := ApplyValues(cur, raw)
	if fields["telegramBotToken"] == "" {
		t.Fatalf("expected missing secret validation error, got %+v", fields)
	}
	if next.TelegramBotToken != "" || next.Proxy != "http://127.0.0.1:7891" || next.TelegramChatID != "-100999" {
		t.Fatalf("unexpected full push result: %+v", next)
	}
}

func TestApplyValuesPartialKeepsSecretAndHandlesNullClear(t *testing.T) {
	cur := validConfig()
	next, fields := ApplyValues(cur, map[string]json.RawMessage{
		"proxy": json.RawMessage(`"http://127.0.0.1:7890"`),
	})
	if len(fields) != 0 {
		t.Fatalf("partial update failed: %+v", fields)
	}
	if next.TelegramBotToken != cur.TelegramBotToken || next.Proxy != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected partial result: %+v", next)
	}
	next, fields = ApplyValues(cur, map[string]json.RawMessage{
		"telegramBotToken": json.RawMessage(`null`),
	})
	if fields["telegramBotToken"] == "" {
		t.Fatalf("cleared secret should trigger required validation error")
	}
	if next.TelegramBotToken != "" {
		t.Fatalf("null should clear secret, got %q", next.TelegramBotToken)
	}
}

func TestApplyValuesFullPushPlainSecretAndDefaults(t *testing.T) {
	cur := Config{}
	next, fields := ApplyValues(cur, map[string]json.RawMessage{
		"enabled":                       json.RawMessage(`true`),
		"channel":                       json.RawMessage(`"telegram"`),
		"timeoutSeconds":                json.RawMessage(`10`),
		"telegramBotToken":              json.RawMessage(`"123456789:AAHabcdefghijklmnopqrstuvwxyz"`),
		"telegramChatId":                json.RawMessage(`"123456789"`),
		"telegramDisableNotification":   json.RawMessage(`true`),
		"telegramDisableWebPagePreview": json.RawMessage(`false`),
	})
	if len(fields) != 0 {
		t.Fatalf("unexpected validation errors: %+v", fields)
	}
	if next.TimeoutSeconds != 10 || !next.TelegramDisableNotification || next.TelegramDisableWebPagePreview {
		t.Fatalf("unexpected config: %+v", next)
	}
}

func TestApplyValuesRejectsWrongTypes(t *testing.T) {
	_, fields := ApplyValues(Config{}, map[string]json.RawMessage{
		"channel":        json.RawMessage(`123`),
		"timeoutSeconds": json.RawMessage(`"fast"`),
		"telegramChatId": json.RawMessage(`true`),
	})
	for _, key := range []string{"channel", "timeoutSeconds", "telegramChatId"} {
		if fields[key] == "" {
			t.Fatalf("expected type error for %s, got %+v", key, fields)
		}
	}
}

func TestFirstFieldErrorAndLast4(t *testing.T) {
	if got := FirstFieldError(map[string]string{"channel": "bad channel", "proxy": "bad proxy"}); got != "bad channel" {
		t.Fatalf("FirstFieldError = %q", got)
	}
	if got := Last4("123456789:AAHabcdef"); got != "cdef" {
		t.Fatalf("Last4 = %q", got)
	}
	if got := Last4("ab"); got != "****" {
		t.Fatalf("Last4 short = %q", got)
	}
	if got := Last4("   "); got != "" {
		t.Fatalf("Last4 empty = %q", got)
	}
}

func TestChannelsListCoversRequestedPlatforms(t *testing.T) {
	var ids []string
	for _, ch := range Channels {
		ids = append(ids, ch.ID)
	}
	joined := strings.Join(ids, ",")
	for _, want := range []string{"telegram", "qq", "wechat", "vocechat", "feishu", "wecom", "dingtalk"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("channel registry missing %q: %s", want, joined)
		}
		if IsKnownChannel(want) != true {
			t.Fatalf("IsKnownChannel(%q) false", want)
		}
	}
	if !ChannelImplemented("telegram") || ChannelImplemented("feishu") {
		t.Fatalf("unexpected implemented status")
	}
}
