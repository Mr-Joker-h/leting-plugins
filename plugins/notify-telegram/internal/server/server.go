// Package server implements the plugin HTTP protocol: /v1/* host control
// endpoints and /plugin/* business routes proxied from the Leting host.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mr-Joker-h/leting-plugins/plugins/notify-telegram/internal/config"
	"github.com/Mr-Joker-h/leting-plugins/plugins/notify-telegram/internal/notify"
	"github.com/Mr-Joker-h/leting-plugins/plugins/notify-telegram/internal/state"
	"github.com/Mr-Joker-h/leting-plugins/plugins/notify-telegram/pluginapi"
)

const (
	maxConfigBody  = 256 << 10
	maxEventBody   = 256 << 10
	maxProxyBody   = 64 << 10
	maxRPCBody     = 64 << 10
	maxMigrateBody = 64 << 10
)

// Options configures a plugin server instance.
type Options struct {
	PluginID      string
	PluginVersion string
	DataDir       string
	PluginToken   string
	HostAPIURL    string
	HostAPIToken  string
	HostVersion   string
	ManifestJSON  []byte
	Shutdown      func()
}

// Server hosts the plugin HTTP endpoints.
type Server struct {
	opts  Options
	store *state.Store
	svc   *notify.Service
	start time.Time
	mux   *http.ServeMux

	shutdownOnce sync.Once
	shutdownCh   chan struct{}
}

// New constructs the plugin server, loading state from opts.DataDir.
func New(opts Options) (*Server, error) {
	if strings.TrimSpace(opts.PluginToken) == "" {
		return nil, errors.New("LETING_PLUGIN_TOKEN 不能为空")
	}
	if strings.TrimSpace(opts.DataDir) == "" {
		return nil, errors.New("LETING_DATA_DIR 不能为空")
	}
	if opts.PluginID == "" {
		opts.PluginID = pluginapi.PluginID
	}
	if opts.PluginVersion == "" {
		opts.PluginVersion = pluginapi.PluginVersion
	}
	st, err := state.Open(opts.DataDir)
	if err != nil {
		return nil, err
	}
	s := &Server{
		opts:       opts,
		store:      st,
		svc:        notify.NewService(st, notify.ServiceOptions{}),
		start:      time.Now(),
		mux:        http.NewServeMux(),
		shutdownCh: make(chan struct{}),
	}
	s.registerRoutes()
	return s, nil
}

// Start launches the background delivery worker.
func (s *Server) Start(ctx context.Context) { s.svc.Start(ctx) }

// Stop stops the background delivery worker.
func (s *Server) Stop() { s.svc.Stop() }

// Handler returns the root HTTP handler with auth middleware applied.
func (s *Server) Handler() http.Handler { return s.withAuth(s.mux) }

// SetShutdown registers the callback invoked by POST /v1/shutdown.
func (s *Server) SetShutdown(fn func()) { s.opts.Shutdown = fn }

// ShutdownChan is closed when /v1/shutdown is requested.
func (s *Server) ShutdownChan() <-chan struct{} { return s.shutdownCh }

func (s *Server) requestShutdown() {
	s.shutdownOnce.Do(func() { close(s.shutdownCh) })
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	expected := []byte(s.opts.PluginToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "缺少或无效的插件令牌")
			return
		}
		got := []byte(strings.TrimSpace(header[len(prefix):]))
		if len(got) != len(expected) || subtle.ConstantTimeCompare(got, expected) != 1 {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "缺少或无效的插件令牌")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) registerRoutes() {
	handle := func(pattern string, h http.HandlerFunc) { s.mux.HandleFunc(pattern, h) }

	handle("GET /v1/health", s.handleHealth)
	handle("GET /v1/manifest", s.handleManifest)
	handle("GET /v1/config", s.handleGetConfig)
	handle("PUT /v1/config", s.handlePutConfig)
	handle("POST /v1/events", s.handleEvents)
	handle("POST /v1/migrate", s.handleMigrate)
	handle("POST /v1/rpc", s.handleRPC)
	handle("POST /v1/shutdown", s.handleShutdown)

	handle("GET /plugin/notify/status", s.handleStatus)
	handle("GET /plugin/notify/logs", s.handleLogs)
	handle("POST /plugin/notify/test", s.handleTest)

	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not_found", "接口不存在")
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}

func writeErr(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, pluginapi.ErrorBody{Code: code, Error: message})
}

func writeFieldErr(w http.ResponseWriter, fields map[string]string) {
	writeJSON(w, http.StatusUnprocessableEntity, pluginapi.ErrorBody{
		Code:   "validation_failed",
		Error:  config.FirstFieldError(fields),
		Fields: fields,
	})
}

type bodyError struct {
	tooLarge bool
	message  string
}

func (e *bodyError) Error() string { return e.message }

func decodeBody(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	err := dec.Decode(dst)
	if err == nil {
		if dec.More() {
			return &bodyError{message: "请求体包含多余内容"}
		}
		var extra any
		if e := dec.Decode(&extra); e != nil && !errors.Is(e, io.EOF) {
			return &bodyError{message: "请求体不是合法 JSON"}
		}
		return nil
	}
	if errors.Is(err, io.EOF) {
		return &bodyError{message: "请求体为空"}
	}
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return &bodyError{tooLarge: true, message: "请求体过大"}
	}
	return &bodyError{message: "请求体不是合法 JSON"}
}

func decodeOptionalBody(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	if r.Body == nil {
		return nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return &bodyError{tooLarge: true, message: "请求体过大"}
		}
		return &bodyError{message: "读取请求体失败"}
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return &bodyError{message: "请求体不是合法 JSON"}
	}
	return nil
}

func writeBodyError(w http.ResponseWriter, err error) {
	var be *bodyError
	if errors.As(err, &be) {
		if be.tooLarge {
			writeErr(w, http.StatusRequestEntityTooLarge, "payload_too_large", be.message)
			return
		}
		writeErr(w, http.StatusBadRequest, "invalid_json", be.message)
		return
	}
	writeErr(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"protocol": pluginapi.ProtocolVersion,
		"uptimeMs": time.Since(s.start).Milliseconds(),
	})
}

func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	if len(s.opts.ManifestJSON) == 0 {
		writeErr(w, http.StatusInternalServerError, "manifest_missing", "插件清单不可用")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.opts.ManifestJSON)
}

func (s *Server) configResponse() pluginapi.ConfigResponse {
	cfg := s.store.Config()
	values := map[string]any{
		"enabled":                       cfg.Enabled,
		"timeoutSeconds":                cfg.TimeoutSeconds,
		"proxy":                         cfg.Proxy,
		"telegramChatId":                cfg.TelegramChatID,
		"telegramApiBase":               cfg.TelegramAPIBase,
		"telegramParseMode":             cfg.TelegramParseMode,
		"telegramMessageThreadId":       cfg.TelegramMessageThreadID,
		"telegramDisableNotification":   cfg.TelegramDisableNotification,
		"telegramDisableWebPagePreview": cfg.TelegramDisableWebPagePreview,
	}
	return pluginapi.ConfigResponse{
		Values: values,
		Secrets: map[string]pluginapi.SecretStatus{
			"telegramBotToken": {
				Set:   strings.TrimSpace(cfg.TelegramBotToken) != "",
				Last4: config.Last4(cfg.TelegramBotToken),
			},
		},
		UpdatedAt: cfg.UpdatedAt,
	}
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.configResponse())
}

func (s *Server) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	var req pluginapi.ConfigPutRequest
	if err := decodeBody(w, r, maxConfigBody, &req); err != nil {
		writeBodyError(w, err)
		return
	}
	cur := s.store.Config()
	next, fields := config.ApplyValues(cur, req.Values)
	if len(fields) > 0 {
		writeFieldErr(w, fields)
		return
	}
	if _, err := s.store.SaveConfig(next); err != nil {
		writeErr(w, http.StatusInternalServerError, "storage_error", "保存配置失败")
		return
	}
	writeJSON(w, http.StatusOK, s.configResponse())
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	var env pluginapi.EventEnvelope
	if err := decodeBody(w, r, maxEventBody, &env); err != nil {
		writeBodyError(w, err)
		return
	}
	env.Event = strings.TrimSpace(env.Event)
	if env.Event == "" {
		writeErr(w, http.StatusBadRequest, "invalid_params", "event 不能为空")
		return
	}
	if env.Event != pluginapi.EventNotificationCreated {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": true, "event": env.Event})
		return
	}
	var ev notify.NotificationEvent
	if raw := strings.TrimSpace(string(env.Payload)); raw != "" && raw != "null" {
		if err := json.Unmarshal(env.Payload, &ev); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_payload", "通知事件内容格式不正确")
			return
		}
	}
	outcome, err := s.svc.HandleNotificationEvent(env.EventID, ev)
	if err != nil {
		if errors.Is(err, notify.ErrBusy) {
			writeErr(w, http.StatusServiceUnavailable, "busy", err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal_error", "处理通知事件失败")
		return
	}
	resp := map[string]any{
		"ok":        true,
		"accepted":  outcome.Accepted,
		"duplicate": outcome.Duplicate,
		"skipped":   outcome.Skipped,
	}
	if outcome.Reason != "" {
		resp["reason"] = outcome.Reason
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleMigrate(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "imported": map[string]any{}})
}

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	var req pluginapi.RPCRequest
	if err := decodeBody(w, r, maxRPCBody, &req); err != nil {
		writeBodyError(w, err)
		return
	}
	method := strings.TrimSpace(req.Method)
	if method == "" {
		writeJSON(w, http.StatusOK, pluginapi.RPCResponse{OK: false, Error: &pluginapi.RPCError{Code: "invalid_request", Message: "缺少 method"}})
		return
	}
	switch method {
	case "notify.telegram.status":
		cfg := s.store.Config()
		writeJSON(w, http.StatusOK, pluginapi.RPCResponse{OK: true, Result: map[string]any{
			"channel":    config.ChannelID,
			"enabled":    cfg.Enabled,
			"configured": strings.TrimSpace(cfg.TelegramBotToken) != "" && strings.TrimSpace(cfg.TelegramChatID) != "",
		}})
	default:
		writeJSON(w, http.StatusOK, pluginapi.RPCResponse{OK: false, Error: &pluginapi.RPCError{Code: "method_not_found", Message: "不支持的方法：" + truncate(method, 80)}})
	}
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	if s.opts.Shutdown != nil {
		go s.opts.Shutdown()
	}
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

// ---- proxy user context ----

type userPerms struct {
	Admin       bool `json:"admin"`
	ContentEdit bool `json:"contentEdit"`
	NovelAccess bool `json:"novelAccess"`
	BookEdit    bool `json:"bookEdit"`
}

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	idRaw := strings.TrimSpace(r.Header.Get("X-Leting-User-Id"))
	role := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Leting-User-Role")))
	permsRaw := strings.TrimSpace(r.Header.Get("X-Leting-User-Perms"))
	if idRaw == "" && role == "" && permsRaw == "" {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "缺少用户上下文，请重新登录后再试")
		return false
	}
	var perms userPerms
	if permsRaw != "" {
		if err := json.Unmarshal([]byte(permsRaw), &perms); err != nil {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "用户上下文无效，请重新登录后再试")
			return false
		}
	} else if role == "admin" {
		perms.Admin = true
	}
	if !perms.Admin {
		writeErr(w, http.StatusForbidden, "forbidden", "需要管理员权限才能执行此操作")
		return false
	}
	return true
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	cfg := s.store.Config()
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 300 {
			limit = n
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config": map[string]any{
			"enabled":                       cfg.Enabled,
			"channel":                       config.ChannelID,
			"timeoutSeconds":                cfg.TimeoutSeconds,
			"proxyEnabled":                  strings.TrimSpace(cfg.Proxy) != "",
			"telegramChatId":                cfg.TelegramChatID,
			"telegramTokenSet":              strings.TrimSpace(cfg.TelegramBotToken) != "",
			"telegramTokenLast4":            config.Last4(cfg.TelegramBotToken),
			"telegramApiBase":               cfg.TelegramAPIBase,
			"telegramParseMode":             cfg.TelegramParseMode,
			"telegramMessageThreadId":       cfg.TelegramMessageThreadID,
			"telegramDisableNotification":   cfg.TelegramDisableNotification,
			"telegramDisableWebPagePreview": cfg.TelegramDisableWebPagePreview,
			"updatedAt":                     cfg.UpdatedAt,
		},
		"logs": s.store.Logs(limit),
	})
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 300 {
			limit = n
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": s.store.Logs(limit)})
}

func (s *Server) handleTest(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var req struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	if err := decodeOptionalBody(w, r, maxProxyBody, &req); err != nil {
		writeBodyError(w, err)
		return
	}
	res, err := s.svc.TestSend(r.Context(), req.Title, req.Content)
	if err != nil {
		var ce *notify.ConfigError
		if errors.As(err, &ce) {
			writeFieldErr(w, ce.Fields)
			return
		}
		cfg := s.store.Config()
		msg := err.Error()
		if token := strings.TrimSpace(cfg.TelegramBotToken); token != "" {
			msg = strings.ReplaceAll(msg, token, "***")
		}
		writeJSON(w, http.StatusBadGateway, pluginapi.ErrorBody{
			Code:  "delivery_failed",
			Error: "测试消息发送失败：" + truncate(msg, 300),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "messageId": res.MessageID})
}
