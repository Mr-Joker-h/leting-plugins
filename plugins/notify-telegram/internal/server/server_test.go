package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type testClient struct {
	t      *testing.T
	base   string
	token  string
	admin  bool
	client *http.Client
}

func (c *testClient) do(method, path string, body any, headers map[string]string) (int, []byte) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		c.t.Fatal(err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.admin {
		req.Header.Set("X-Leting-User-Id", "1")
		req.Header.Set("X-Leting-User-Role", "admin")
		req.Header.Set("X-Leting-User-Perms", `{"admin":true,"contentEdit":true,"novelAccess":true,"bookEdit":true}`)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func TestServerConfigEventsStatusAndTestSend(t *testing.T) {
	var mu sync.Mutex
	var calls []map[string]any
	fakeTelegram := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		calls = append(calls, body)
		n := len(calls)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":     true,
			"result": map[string]any{"message_id": n},
		})
	}))
	defer fakeTelegram.Close()

	pluginToken := "plugin-secret-token"
	srv, err := New(Options{
		DataDir:      t.TempDir(),
		PluginToken:  pluginToken,
		ManifestJSON: []byte(`{"ok":true}`),
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.Start(ctx)
	defer srv.Stop()
	httpSrv := httptest.NewServer(srv.Handler())
	defer httpSrv.Close()

	c := &testClient{t: t, base: httpSrv.URL, token: pluginToken, client: httpSrv.Client()}

	if code, _ := c.do(http.MethodGet, "/v1/health", nil, nil); code != 200 {
		t.Fatalf("health = %d", code)
	}
	unauth := &testClient{t: t, base: httpSrv.URL, client: httpSrv.Client()}
	if code, _ := unauth.do(http.MethodGet, "/v1/config", nil, nil); code != 401 {
		t.Fatalf("unauthorized config = %d", code)
	}

	// Simulate host first-install push: defaults only, no credentials yet.
	code, raw := c.do(http.MethodPut, "/v1/config", map[string]any{"values": map[string]any{
		"enabled":                       true,
		"timeoutSeconds":                10,
		"proxy":                         "",
		"telegramApiBase":               "https://api.telegram.org",
		"telegramParseMode":             "HTML",
		"telegramMessageThreadId":       0,
		"telegramDisableNotification":   false,
		"telegramDisableWebPagePreview": true,
	}}, nil)
	if code != 200 {
		t.Fatalf("initial install config push = %d %s", code, raw)
	}

	putBody := map[string]any{"values": map[string]any{
		"enabled":                       true,
		"timeoutSeconds":                10,
		"proxy":                         "",
		"telegramBotToken":              "123456789:AAHabcdefghijklmnopqrstuvwxyz",
		"telegramChatId":                "-1001234567890",
		"telegramApiBase":               fakeTelegram.URL,
		"telegramParseMode":             "HTML",
		"telegramMessageThreadId":       0,
		"telegramDisableNotification":   false,
		"telegramDisableWebPagePreview": true,
	}}
	code, raw = c.do(http.MethodPut, "/v1/config", putBody, nil)
	if code != 200 {
		t.Fatalf("put config = %d %s", code, raw)
	}
	var cfgResp struct {
		Values  map[string]any `json:"values"`
		Secrets map[string]struct {
			Set   bool   `json:"set"`
			Last4 string `json:"last4"`
		} `json:"secrets"`
	}
	if err := json.Unmarshal(raw, &cfgResp); err != nil {
		t.Fatal(err)
	}
	if !cfgResp.Secrets["telegramBotToken"].Set || cfgResp.Secrets["telegramBotToken"].Last4 != "wxyz" {
		t.Fatalf("secret masking wrong: %+v", cfgResp.Secrets)
	}
	if strings.Contains(string(raw), "AAHabcdef") {
		t.Fatalf("token leaked in config GET response")
	}

	// Invalid token syntax is rejected with a field error.
	badBody := map[string]any{"values": map[string]any{
		"enabled":        true,
		"timeoutSeconds": 10, "telegramBotToken": "not-a-token",
		"telegramChatId": "-1001234567890", "telegramApiBase": fakeTelegram.URL,
	}}
	code, raw = c.do(http.MethodPut, "/v1/config", badBody, nil)
	if code != 422 || !strings.Contains(string(raw), `"telegramBotToken"`) {
		t.Fatalf("bad token = %d %s", code, raw)
	}

	// Notification event is accepted and delivered asynchronously.
	event := map[string]any{
		"eventId": "evt-1",
		"event":   "notification.created",
		"payload": map[string]any{
			"notificationId": 12,
			"kind":           "library_scan",
			"title":          "有声书库扫描完成",
			"content":        "「书库」扫描完成：新增 2 本",
			"link":           "/libraries/1",
			"audience":       "admin",
			"siteUrl":        "https://leting.example.com",
		},
	}
	code, raw = c.do(http.MethodPost, "/v1/events", event, nil)
	if code != 200 || !strings.Contains(string(raw), `"accepted":true`) {
		t.Fatalf("event = %d %s", code, raw)
	}
	waitPending(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(calls) == 1
	})
	mu.Lock()
	first := calls[0]
	mu.Unlock()
	if first["chat_id"] != "-1001234567890" {
		t.Fatalf("chat_id = %#v", first["chat_id"])
	}
	text, _ := first["text"].(string)
	if !strings.Contains(text, "有声书库扫描完成") || !strings.Contains(text, "https://leting.example.com/libraries/1") {
		t.Fatalf("message text = %q", text)
	}

	// Duplicate event is acknowledged without resending.
	code, raw = c.do(http.MethodPost, "/v1/events", event, nil)
	if code != 200 || !strings.Contains(string(raw), `"duplicate":true`) {
		t.Fatalf("duplicate event = %d %s", code, raw)
	}

	// Ignored event types are acknowledged.
	code, raw = c.do(http.MethodPost, "/v1/events", map[string]any{"event": "book.ingested"}, nil)
	if code != 200 || !strings.Contains(string(raw), `"ignored":true`) {
		t.Fatalf("ignored event = %d %s", code, raw)
	}

	// RPC reports Telegram channel status.
	rpcBody := map[string]any{"method": "notify.telegram.status"}
	code, raw = c.do(http.MethodPost, "/v1/rpc", rpcBody, nil)
	if code != 200 || !strings.Contains(string(raw), `"channel":"telegram"`) || !strings.Contains(string(raw), `"configured":true`) {
		t.Fatalf("rpc = %d %s", code, raw)
	}

	// Status requires admin context.
	code, _ = c.do(http.MethodGet, "/plugin/notify/status", nil, nil)
	if code != 401 {
		t.Fatalf("status without user context = %d", code)
	}
	code, _ = c.do(http.MethodGet, "/plugin/notify/status", nil, map[string]string{
		"X-Leting-User-Id":    "2",
		"X-Leting-User-Role":  "user",
		"X-Leting-User-Perms": `{"admin":false}`,
	})
	if code != 403 {
		t.Fatalf("status as user = %d", code)
	}
	admin := &testClient{t: t, base: httpSrv.URL, token: pluginToken, admin: true, client: httpSrv.Client()}
	code, raw = admin.do(http.MethodGet, "/plugin/notify/status", nil, nil)
	if code != 200 || strings.Contains(string(raw), "AAHabcdef") {
		t.Fatalf("admin status = %d %s", code, raw)
	}
	var status struct {
		Config map[string]any   `json:"config"`
		Logs   []map[string]any `json:"logs"`
	}
	if err := json.Unmarshal(raw, &status); err != nil {
		t.Fatal(err)
	}
	if status.Config["telegramTokenSet"] != true || len(status.Logs) < 1 {
		t.Fatalf("unexpected status: %s", raw)
	}

	// Test send endpoint uses saved config and records a test log.
	code, raw = admin.do(http.MethodPost, "/plugin/notify/test", map[string]any{"title": "测试标题"}, nil)
	if code != 200 || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("test send = %d %s", code, raw)
	}
	waitPending(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(calls) == 2
	})
	code, raw = admin.do(http.MethodGet, "/plugin/notify/logs?limit=10", nil, nil)
	if code != 200 || !strings.Contains(string(raw), `"test":true`) {
		t.Fatalf("logs = %d %s", code, raw)
	}
}

func waitPending(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for async delivery")
}
