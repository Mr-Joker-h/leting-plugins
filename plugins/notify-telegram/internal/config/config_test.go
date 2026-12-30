package config

import (
	"encoding/json"
	"testing"
)

func validConfig() Config {
	cfg := Default()
	cfg.TelegramBotToken = "123456789:AAHabcdefghijklmnopqrstuvwxyz"
	cfg.TelegramChatID = "-1001234567890"
	return cfg
}

func TestDefaultAndInitialPushWithoutSecretsPassValidation(t *testing.T) {
	if fields := Validate(Default()); len(fields) != 0 {
		t.Fatalf("default config must pass initial push validation: %+v", fields)
	}
	// Simulate host first-install push: defaults present, secret/chat omitted.
	next, fields := ApplyValues(Config{}, map[string]json.RawMessage{
		"enabled":                       json.RawMessage(`true`),
		"timeoutSeconds":                json.RawMessage(`10`),
		"proxy":                         json.RawMessage(`""`),
		"telegramApiBase":               json.RawMessage(`"https://api.telegram.org"`),
		"telegramParseMode":             json.RawMessage(`"HTML"`),
		"telegramMessageThreadId":       json.RawMessage(`0`),
		"telegramDisableNotification":   json.RawMessage(`false`),
		"telegramDisableWebPagePreview": json.RawMessage(`true`),
	})
	if len(fields) != 0 {
		t.Fatalf("initial push must not fail: %+v", fields)
	}
	if !next.Enabled || next.TelegramBotToken != "" || next.TelegramChatID != "" {
		t.Fatalf("unexpected config: %+v", next)
	}
	// Explicit enabled with empty credentials is still allowed at config layer.
	if fields := Validate(Config{Enabled: true, TimeoutSeconds: 10, TelegramAPIBase: DefaultTelegramAPIBase, TelegramParseMode: "HTML"}); len(fields) != 0 {
		t.Fatalf("enabled without credentials should pass config validation: %+v", fields)
	}
}

func TestValidateForTestRequiresCredentials(t *testing.T) {
	fields := ValidateForTest(Default())
	if fields["telegramBotToken"] == "" || fields["telegramChatId"] == "" {
		t.Fatalf("test send must require token/chat: %+v", fields)
	}
	if fields := ValidateForTest(validConfig()); len(fields) != 0 {
		t.Fatalf("valid config rejected: %+v", fields)
	}
}

func TestValidateFormatFields(t *testing.T) {
	cfg := validConfig()
	cfg.Proxy = "socks5://127.0.0.1:1080"
	cfg.TelegramChatID = "not a chat"
	cfg.TelegramParseMode = "MarkdownV2"
	cfg.TelegramMessageThreadID = -1
	cfg.TelegramBotToken = "bad token"
	fields := Validate(cfg)
	for _, key := range []string{"proxy", "telegramChatId", "telegramParseMode", "telegramMessageThreadId", "telegramBotToken"} {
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
		"proxy":          json.RawMessage(`"http://127.0.0.1:7891"`),
		"telegramChatId": json.RawMessage(`"-100999"`),
		"timeoutSeconds": json.RawMessage(`10`),
	}
	next, fields := ApplyValues(cur, raw)
	if len(fields) != 0 {
		t.Fatalf("full push without secret should be accepted: %+v", fields)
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
	if len(fields) != 0 || next.TelegramBotToken != "" {
		t.Fatalf("null should clear secret without validation error: %+v %+v", fields, next)
	}
}

func TestApplyValuesRejectsWrongTypes(t *testing.T) {
	_, fields := ApplyValues(Config{}, map[string]json.RawMessage{
		"timeoutSeconds": json.RawMessage(`"fast"`),
		"telegramChatId": json.RawMessage(`true`),
	})
	for _, key := range []string{"timeoutSeconds", "telegramChatId"} {
		if fields[key] == "" {
			t.Fatalf("expected type error for %s, got %+v", key, fields)
		}
	}
}

func TestFirstFieldErrorAndLast4(t *testing.T) {
	if got := FirstFieldError(map[string]string{"proxy": "bad proxy", "telegramChatId": "bad chat"}); got != "bad proxy" {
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
