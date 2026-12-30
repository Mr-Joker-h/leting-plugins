package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Mr-Joker-h/leting-plugins/plugins/notify/internal/config"
	"github.com/Mr-Joker-h/leting-plugins/plugins/notify/internal/state"
)

func testConfig() config.Config {
	cfg := config.Default()
	cfg.TelegramBotToken = "123456789:AAHabcdefghijklmnopqrstuvwxyz"
	cfg.TelegramChatID = "-1001234567890"
	return cfg
}

func TestBuildMessageResolvesSiteLink(t *testing.T) {
	cfg := config.Default()
	msg := BuildMessage(cfg, NotificationEvent{
		Kind:     "library_scan",
		Title:    "扫描完成",
		Content:  "新增 3 本",
		Link:     "/libraries/2",
		Audience: "admin",
		SiteURL:  "https://leting.example.com/",
	})
	if msg.Title != "扫描完成" || msg.Content != "新增 3 本" {
		t.Fatalf("unexpected msg: %+v", msg)
	}
	if msg.Link != "https://leting.example.com/libraries/2" {
		t.Fatalf("link = %q", msg.Link)
	}
	msg = BuildMessage(cfg, NotificationEvent{Link: "https://other.example/x"})
	if msg.Link != "https://other.example/x" || msg.Title != "乐听通知" {
		t.Fatalf("absolute link/title fallback wrong: %+v", msg)
	}
}

func TestNormalizeAudience(t *testing.T) {
	if got := NormalizeAudience(NotificationEvent{Audience: "user"}); got != "user" {
		t.Fatalf("got %q", got)
	}
	if got := NormalizeAudience(NotificationEvent{Audience: "ADMIN"}); got != "admin" {
		t.Fatalf("got %q", got)
	}
	if got := NormalizeAudience(NotificationEvent{Recipient: &Recipient{ID: 1}}); got != "user" {
		t.Fatalf("got %q", got)
	}
	if got := NormalizeAudience(NotificationEvent{}); got != "admin" {
		t.Fatalf("got %q", got)
	}
}

func TestShouldDeliverPluginChecks(t *testing.T) {
	cfg := testConfig()
	if ok, reason := ShouldDeliver(cfg, NotificationEvent{}); !ok || reason != "" {
		t.Fatalf("configured plugin should deliver: %v %q", ok, reason)
	}
	cfg.Enabled = false
	if ok, reason := ShouldDeliver(cfg, NotificationEvent{}); ok || reason != "disabled" {
		t.Fatalf("disabled should skip: %v %q", ok, reason)
	}
	cfg = testConfig()
	cfg.TelegramChatID = ""
	if ok, reason := ShouldDeliver(cfg, NotificationEvent{}); ok || reason != "not_configured" {
		t.Fatalf("missing config should skip: %v %q", ok, reason)
	}
	cfg = testConfig()
	cfg.Channel = config.ChannelFeishu
	if ok, reason := ShouldDeliver(cfg, NotificationEvent{}); ok || reason != "channel_not_implemented" {
		t.Fatalf("unimplemented channel should skip: %v %q", ok, reason)
	}
}

func TestBuildTextHTMLAndPlain(t *testing.T) {
	cfg := testConfig()
	msg := Message{Title: "A <b>", Content: "x & y", Link: "https://e.example/?a=1&b=2"}
	cfg.TelegramParseMode = "HTML"
	html := BuildText(cfg, msg)
	if !strings.Contains(html, "<b>A &lt;b&gt;</b>") || !strings.Contains(html, "x &amp; y") {
		t.Fatalf("html escaping wrong: %q", html)
	}
	if strings.Contains(html, "<b>") == false {
		t.Fatalf("html missing bold title: %q", html)
	}
	cfg.TelegramParseMode = "plain"
	plain := BuildText(cfg, msg)
	if !strings.HasPrefix(plain, "A <b>\nx & y") {
		t.Fatalf("plain formatting wrong: %q", plain)
	}
}

func TestBuildTextTruncatesToTelegramLimit(t *testing.T) {
	cfg := testConfig()
	cfg.TelegramParseMode = "HTML"
	long := strings.Repeat("<&>", 2000)
	text := BuildText(cfg, Message{Title: "标题", Content: long, Link: "https://example.com"})
	if utf8.RuneCountInString(text) > telegramMessageLimit {
		t.Fatalf("text too long: %d", utf8.RuneCountInString(text))
	}
}

func TestTelegramSendSuccess(t *testing.T) {
	var gotPath, gotAuth, gotCT string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		writeJSONTest(w, map[string]any{"ok": true, "result": map[string]any{"message_id": 42}})
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.TelegramAPIBase = srv.URL
	cfg.TelegramMessageThreadID = 7
	cfg.TelegramDisableNotification = true
	sender := NewTelegram()
	res, err := sender.Send(context.Background(), cfg, Message{Title: "标题", Content: "正文", Link: "/x"})
	if err != nil {
		t.Fatalf("send failed: %v", err)
	}
	if res.MessageID != "42" {
		t.Fatalf("messageId = %q", res.MessageID)
	}
	if gotPath != "/bot"+cfg.TelegramBotToken+"/sendMessage" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "" || gotCT == "" {
		t.Fatalf("unexpected headers auth=%q ct=%q", gotAuth, gotCT)
	}
	if gotBody["chat_id"] != cfg.TelegramChatID || gotBody["parse_mode"] != "HTML" ||
		gotBody["message_thread_id"].(float64) != 7 || gotBody["disable_notification"] != true ||
		gotBody["disable_web_page_preview"] != true {
		t.Fatalf("body = %#v", gotBody)
	}
}

func TestTelegramSendErrorsRetryableAndRedaction(t *testing.T) {
	cfg := testConfig()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		writeJSONTest(w, map[string]any{
			"ok":          false,
			"description": "too many requests for token " + cfg.TelegramBotToken,
			"parameters":  map[string]any{"retry_after": 3},
		})
	}))
	defer srv.Close()
	cfg.TelegramAPIBase = srv.URL
	_, err := NewTelegram().Send(context.Background(), cfg, Message{Title: "t"})
	if err == nil {
		t.Fatalf("expected error")
	}
	var se *SendError
	if !errors.As(err, &se) {
		t.Fatalf("error type = %T", err)
	}
	if !se.Retryable || se.RetryAfter != 3*time.Second {
		t.Fatalf("retry metadata = %+v", se)
	}
	if strings.Contains(err.Error(), cfg.TelegramBotToken) || !strings.Contains(err.Error(), "***") {
		t.Fatalf("token not redacted: %q", err.Error())
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		writeJSONTest(w, map[string]any{"ok": false, "description": "chat not found"})
	}))
	defer bad.Close()
	cfg.TelegramAPIBase = bad.URL
	_, err = NewTelegram().Send(context.Background(), cfg, Message{Title: "t"})
	if err == nil || IsRetryable(err) {
		t.Fatalf("400 should be non-retryable error: %v", err)
	}
}

func writeJSONTest(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

type fakeChannel struct {
	mu      sync.Mutex
	calls   int
	fail    int
	err     error
	results []Message
	onSend  func(call int) (SendResult, error)
}

func (f *fakeChannel) ID() string { return config.ChannelTelegram }

func (f *fakeChannel) Send(ctx context.Context, cfg config.Config, msg Message) (SendResult, error) {
	f.mu.Lock()
	f.calls++
	call := f.calls
	f.mu.Unlock()
	if f.onSend != nil {
		return f.onSend(call)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if call <= f.fail {
		if f.err != nil {
			return SendResult{}, f.err
		}
		return SendResult{}, &SendError{Message: "temporary", Retryable: true}
	}
	f.results = append(f.results, msg)
	return SendResult{MessageID: "1"}, nil
}

func waitForLog(t *testing.T, st *state.Store, pred func(state.DeliveryLog) bool) state.DeliveryLog {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, entry := range st.Logs(20) {
			if pred(entry) {
				return entry
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for log, logs=%+v", st.Logs(20))
	return state.DeliveryLog{}
}

func newTestService(t *testing.T, ch Channel) (*Service, *state.Store) {
	t.Helper()
	st, err := state.Open(t.TempDir())
	if err != nil {
		t.Fatalf("state open: %v", err)
	}
	if _, err := st.SaveConfig(testConfig()); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if ch == nil {
		ch = &fakeChannel{}
	}
	svc := NewService(st, ServiceOptions{
		RetryDelays: []time.Duration{5 * time.Millisecond, 5 * time.Millisecond},
		Channels:    map[string]Channel{config.ChannelTelegram: ch},
	})
	svc.Start(context.Background())
	t.Cleanup(svc.Stop)
	return svc, st
}

func TestServiceHandleEventDeliversAndDeduplicates(t *testing.T) {
	ch := &fakeChannel{}
	svc, st := newTestService(t, ch)
	ev := NotificationEvent{NotificationID: 11, Kind: "library_scan", Title: "扫描完成", Content: "新增 3 本", Audience: "admin"}
	out, err := svc.HandleNotificationEvent("ev-1", ev)
	if err != nil || !out.Accepted {
		t.Fatalf("handle = %+v err=%v", out, err)
	}
	entry := waitForLog(t, st, func(l state.DeliveryLog) bool { return l.Status == "sent" })
	if entry.EventID != "ev-1" || entry.Title != "扫描完成" || entry.Attempts != 1 {
		t.Fatalf("unexpected log: %+v", entry)
	}
	out, err = svc.HandleNotificationEvent("ev-1", ev)
	if err != nil || !out.Duplicate {
		t.Fatalf("duplicate = %+v err=%v", out, err)
	}
	ch.mu.Lock()
	calls := ch.calls
	ch.mu.Unlock()
	if calls != 1 {
		t.Fatalf("channel calls = %d", calls)
	}
}

func TestServiceSkipsInvalidAndDisabledEvents(t *testing.T) {
	ch := &fakeChannel{}
	svc, st := newTestService(t, ch)
	out, err := svc.HandleNotificationEvent("ev-invalid", NotificationEvent{Kind: "novel_cleanup"})
	if err != nil || !out.Skipped || out.Reason != "invalid_event" {
		t.Fatalf("outcome = %+v err=%v", out, err)
	}
	entry := waitForLog(t, st, func(l state.DeliveryLog) bool { return l.EventID == "ev-invalid" })
	if entry.Status != "skipped" || !strings.Contains(entry.Error, "缺少标题与正文") {
		t.Fatalf("unexpected skip log: %+v", entry)
	}
	cfg := st.Config()
	cfg.Enabled = false
	if _, err := st.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	out, err = svc.HandleNotificationEvent("ev-disabled", NotificationEvent{Kind: "novel_cleanup", Title: "清理完成"})
	if err != nil || !out.Skipped || out.Reason != "disabled" {
		t.Fatalf("outcome = %+v err=%v", out, err)
	}
	ch.mu.Lock()
	defer ch.mu.Unlock()
	if ch.calls != 0 {
		t.Fatalf("channel should not be called")
	}
}

func TestServiceRetriesRetryableErrors(t *testing.T) {
	ch := &fakeChannel{fail: 2, err: &SendError{Message: "temporary", Retryable: true}}
	svc, st := newTestService(t, ch)
	out, err := svc.HandleNotificationEvent("ev-retry", NotificationEvent{Kind: "k", Title: "t", Audience: "admin"})
	if err != nil || !out.Accepted {
		t.Fatalf("outcome = %+v err=%v", out, err)
	}
	entry := waitForLog(t, st, func(l state.DeliveryLog) bool { return l.EventID == "ev-retry" && l.Status == "sent" })
	if entry.Attempts != 3 {
		t.Fatalf("attempts = %d", entry.Attempts)
	}
}

func TestServiceNonRetryableFailureLogged(t *testing.T) {
	ch := &fakeChannel{fail: 99, err: &SendError{Message: "bad request", Retryable: false}}
	svc, st := newTestService(t, ch)
	if _, err := svc.HandleNotificationEvent("ev-fail", NotificationEvent{Kind: "k", Title: "t", Audience: "admin"}); err != nil {
		t.Fatal(err)
	}
	entry := waitForLog(t, st, func(l state.DeliveryLog) bool { return l.EventID == "ev-fail" && l.Status == "failed" })
	if entry.Attempts != 1 || !strings.Contains(entry.Error, "bad request") {
		t.Fatalf("unexpected failed log: %+v", entry)
	}
}

func TestServiceTestSendValidatesAndLogs(t *testing.T) {
	ch := &fakeChannel{}
	svc, st := newTestService(t, ch)
	res, err := svc.TestSend(context.Background(), "", "")
	if err != nil || res.MessageID != "1" {
		t.Fatalf("test send failed: %+v err=%v", res, err)
	}
	entry := waitForLog(t, st, func(l state.DeliveryLog) bool { return l.Test && l.Status == "sent" })
	if entry.Title != "乐听通知测试" || entry.Kind != "test" {
		t.Fatalf("unexpected test log: %+v", entry)
	}

	st2, err := state.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc2 := NewService(st2, ServiceOptions{Channels: map[string]Channel{config.ChannelTelegram: ch}})
	_, err = svc2.TestSend(context.Background(), "", "")
	var ce *ConfigError
	if !errors.As(err, &ce) {
		t.Fatalf("expected ConfigError, got %T %v", err, err)
	}
	if ce.Fields["telegramBotToken"] == "" || ce.Fields["telegramChatId"] == "" {
		t.Fatalf("expected credential errors: %+v", ce.Fields)
	}
}

func TestServiceBusyQueueReturnsError(t *testing.T) {
	st, err := state.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveConfig(testConfig()); err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, ServiceOptions{
		QueueSize: 1,
		Channels: map[string]Channel{
			config.ChannelTelegram: &blockingChannel{},
		},
	})
	// Do not start the worker: first event fills queue, second gets ErrBusy.
	if _, err := svc.HandleNotificationEvent("q1", NotificationEvent{Kind: "k", Title: "t"}); err != nil {
		t.Fatalf("first enqueue failed: %v", err)
	}
	_, err = svc.HandleNotificationEvent("q2", NotificationEvent{Kind: "k", Title: "t"})
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("expected ErrBusy, got %v", err)
	}
}

type blockingChannel struct{}

func (b *blockingChannel) ID() string { return config.ChannelTelegram }
func (b *blockingChannel) Send(ctx context.Context, cfg config.Config, msg Message) (SendResult, error) {
	return SendResult{}, nil
}
