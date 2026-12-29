package officialplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	plugin "github.com/Mr-Joker-h/leting-plugins/sdk/go"
)

const (
	maxConfigBody = 1 << 20
	maxRPCBody    = 4 << 20
	maxEventsBody = 1 << 20
)

// Options configures one first-party official metadata plugin server.
type Options struct {
	PluginID      string
	PluginVersion string
	ManifestJSON  []byte
	Provider      Provider
	// SecretField is the configSchema secret property name (for example
	// "googleBooksApiKey"); empty means the source needs no API key.
	SecretField string
	// SecretLabel is the human-readable secret name used in validation errors.
	SecretLabel string
	// HasContact adds an optional contactEmail config field used in
	// User-Agent strings for services that request contact information.
	HasContact bool
	Logger     *log.Logger
	Token      string
	Shutdown   func()
}

// Server implements the Leting plugin protocol and scraper RPC contract.
type Server struct {
	opts    Options
	started time.Time

	mu  sync.RWMutex
	cfg runtimeConfig

	clientMu    sync.Mutex
	clientProxy string
	client      *http.Client

	shutdownOnce sync.Once
	shutdownCh   chan struct{}
	handler      http.Handler
}

// NewServer validates options and builds the HTTP handler.
func NewServer(opts Options) (*Server, error) {
	if strings.TrimSpace(opts.PluginID) == "" {
		return nil, errors.New("插件 ID 为空")
	}
	if strings.TrimSpace(opts.PluginVersion) == "" {
		return nil, errors.New("插件版本为空")
	}
	if len(bytes.TrimSpace(opts.ManifestJSON)) == 0 {
		return nil, errors.New("插件清单为空")
	}
	if opts.Provider == nil {
		return nil, errors.New("数据源未初始化")
	}
	if strings.TrimSpace(opts.Token) == "" {
		return nil, errors.New("插件 Token 为空")
	}
	if opts.Logger == nil {
		opts.Logger = log.New(io.Discard, "", 0)
	}
	s := &Server{
		opts:       opts,
		started:    time.Now(),
		cfg:        defaultConfig(),
		shutdownCh: make(chan struct{}),
	}
	s.handler = s.buildHandler()
	return s, nil
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler { return s.handler }

// ShutdownChan is closed once the server should exit.
func (s *Server) ShutdownChan() <-chan struct{} { return s.shutdownCh }

func (s *Server) requestShutdown() {
	s.shutdownOnce.Do(func() {
		close(s.shutdownCh)
		if s.opts.Shutdown != nil {
			s.opts.Shutdown()
		}
	})
}

func (s *Server) config() runtimeConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *Server) buildHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("GET /v1/manifest", s.handleManifest)
	mux.HandleFunc("GET /v1/config", s.handleConfigGet)
	mux.HandleFunc("PUT /v1/config", s.handleConfigPut)
	mux.HandleFunc("POST /v1/events", s.handleEvents)
	mux.HandleFunc("POST /v1/rpc", s.handleRPC)
	mux.HandleFunc("POST /v1/shutdown", s.handleShutdown)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		plugin.WriteError(w, http.StatusNotFound, "not_found", "接口不存在")
	})
	return s.withRecover(s.withAuth(mux))
}

func (s *Server) withRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.opts.Logger.Printf("请求处理异常: %v\n%s", rec, debug.Stack())
				plugin.WriteError(w, http.StatusInternalServerError, "internal_error", "服务器内部错误")
			}
		}()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !plugin.TokenEqual(plugin.BearerToken(r), s.opts.Token) {
			plugin.WriteError(w, http.StatusUnauthorized, "unauthorized", "缺少或无效的认证凭据")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	plugin.WriteJSON(w, http.StatusOK, plugin.HealthResponse{
		Status:   "ok",
		Protocol: plugin.ProtocolVersion,
		UptimeMs: time.Since(s.started).Milliseconds(),
	})
}

func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.opts.ManifestJSON)
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, limit int64, out any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	return dec.Decode(out)
}

func (s *Server) handleConfigGet(w http.ResponseWriter, r *http.Request) {
	plugin.WriteJSON(w, http.StatusOK, s.configView())
}

func (s *Server) handleConfigPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Values map[string]json.RawMessage `json:"values"`
	}
	if err := decodeStrictJSON(w, r, maxConfigBody, &body); err != nil {
		plugin.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid config payload")
		return
	}
	if fields := s.applyConfigValues(body.Values); len(fields) > 0 {
		plugin.WriteJSON(w, http.StatusUnprocessableEntity, plugin.ErrorBody{
			Code:   "validation_failed",
			Error:  "配置校验失败",
			Fields: fields,
		})
		return
	}
	plugin.WriteJSON(w, http.StatusOK, s.configView())
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	plugin.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	plugin.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
	go func() {
		time.Sleep(20 * time.Millisecond)
		s.requestShutdown()
	}()
}

func rpcError(code, message string) plugin.RPCResponse {
	return plugin.RPCResponse{OK: false, Error: &plugin.RPCError{Code: code, Message: message}}
}

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	var req plugin.RPCRequest
	if err := decodeStrictJSON(w, r, maxRPCBody, &req); err != nil {
		plugin.WriteRPCError(w, "invalid_request", "invalid rpc payload")
		return
	}
	method := strings.ToLower(strings.TrimSpace(req.Method))
	if method == "" {
		plugin.WriteRPCError(w, "invalid_request", "缺少 method")
		return
	}
	switch method {
	case "scraper.providers.list":
		kinds := append([]string(nil), s.opts.Provider.Kinds()...)
		if kinds == nil {
			kinds = []string{}
		}
		plugin.WriteJSON(w, http.StatusOK, plugin.RPCResponse{
			OK: true,
			Result: map[string]any{
				"providers": []ProviderDescriptor{{
					ID:    s.opts.Provider.ID(),
					Label: s.opts.Provider.Label(),
					Kinds: kinds,
				}},
			},
		})
	case "scraper.candidates.search":
		s.handleCandidatesSearch(w, r, req.Params)
	default:
		plugin.WriteRPCError(w, "method_not_found", "不支持的方法："+Truncate(req.Method, 80))
	}
}

func validKind(kind string) bool {
	switch kind {
	case "book", "novel", "author", "narrator":
		return true
	}
	return false
}

func (s *Server) supportsKind(kind string) bool {
	for _, k := range s.opts.Provider.Kinds() {
		if strings.EqualFold(strings.TrimSpace(k), kind) {
			return true
		}
	}
	return false
}

func emptyCandidates(kind string) any {
	switch kind {
	case "author", "narrator":
		return []PersonCandidate{}
	default:
		return []BookCandidate{}
	}
}

func (s *Server) handleCandidatesSearch(w http.ResponseWriter, r *http.Request, rawParams json.RawMessage) {
	if len(bytes.TrimSpace(rawParams)) == 0 || string(bytes.TrimSpace(rawParams)) == "null" {
		plugin.WriteRPCError(w, "invalid_params", "缺少查询参数")
		return
	}
	var params searchParams
	if err := json.Unmarshal(rawParams, &params); err != nil {
		plugin.WriteRPCError(w, "invalid_params", "参数格式不正确")
		return
	}
	kind := strings.ToLower(strings.TrimSpace(params.Kind))
	if !validKind(kind) {
		plugin.WriteRPCError(w, "invalid_params", "kind 必须为 book、novel、author 或 narrator")
		return
	}
	providerID := strings.ToLower(strings.TrimSpace(s.opts.Provider.ID()))
	requested := make([]string, 0, len(params.Providers))
	for _, item := range params.Providers {
		if id := strings.ToLower(strings.TrimSpace(item)); id != "" {
			requested = append(requested, id)
		}
	}
	selected := len(requested) == 0
	for _, id := range requested {
		if id == providerID {
			selected = true
			break
		}
	}
	results := make([]providerResult, 0, 1)
	if selected {
		results = append(results, s.searchOne(r.Context(), kind, params.Query))
	}
	plugin.WriteJSON(w, http.StatusOK, plugin.RPCResponse{
		OK: true,
		Result: map[string]any{
			"results": results,
		},
	})
}

func (s *Server) searchOne(parent context.Context, kind string, q Query) providerResult {
	res := providerResult{
		Provider:   s.opts.Provider.ID(),
		Label:      s.opts.Provider.Label(),
		Candidates: emptyCandidates(kind),
	}
	if !s.supportsKind(kind) {
		res.Error = "该平台不支持此类型"
		return res
	}
	cfg := s.config()
	if kind == "book" || kind == "novel" {
		if strings.TrimSpace(q.Title) == "" && strings.TrimSpace(q.Query) == "" {
			res.Error = "书名为空，无法搜索"
			return res
		}
	} else {
		if strings.TrimSpace(q.Name) == "" && strings.TrimSpace(q.Query) == "" {
			res.Error = "名称不能为空，无法搜索"
			return res
		}
	}
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultTimeoutSeconds * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cc := CallContext{
		Client:       s.clientFor(cfg.Proxy),
		Secret:       cfg.Secret,
		ContactEmail: cfg.ContactEmail,
		Version:      s.opts.PluginVersion,
	}
	raw, err := s.opts.Provider.Search(ctx, cc, kind, q)
	if err != nil {
		res.Error = s.sanitizeError(err)
		return res
	}
	candidates, nerr := normalizeCandidates(res.Provider, kind, raw)
	if nerr != nil {
		res.Error = "平台返回的数据格式不正确"
		return res
	}
	res.Candidates = candidates
	return res
}

func (s *Server) sanitizeError(err error) string {
	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		msg = "平台搜索失败，请稍后重试"
	}
	cfg := s.config()
	if cfg.Secret != "" {
		msg = strings.ReplaceAll(msg, cfg.Secret, "[已隐藏]")
	}
	msg = strings.NewReplacer("\r", " ", "\n", " ").Replace(msg)
	return Truncate(msg, 300)
}

func (s *Server) clientFor(proxy string) *http.Client {
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	if s.client != nil && s.clientProxy == proxy {
		return s.client
	}
	if s.client != nil {
		s.client.CloseIdleConnections()
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 0,
	}
	if proxy != "" {
		if u, err := url.Parse(proxy); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	s.client = &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("unsupported redirect scheme")
			}
			return nil
		},
	}
	s.clientProxy = proxy
	return s.client
}

func normalizeCandidates(providerID, kind string, raw any) (any, error) {
	switch kind {
	case "book", "novel":
		var in []BookCandidate
		switch v := raw.(type) {
		case nil:
		case []BookCandidate:
			in = v
		default:
			return nil, errors.New("unexpected candidate type")
		}
		out := make([]BookCandidate, 0, len(in))
		seen := make(map[string]bool)
		for _, c := range in {
			if len(out) >= 10 {
				break
			}
			c.Provider = providerID
			c.Title = Truncate(strings.TrimSpace(c.Title), 300)
			if c.Title == "" {
				continue
			}
			c.Author = Truncate(strings.TrimSpace(c.Author), 200)
			c.Narrator = Truncate(strings.TrimSpace(c.Narrator), 200)
			c.Description = Truncate(strings.TrimSpace(c.Description), 4000)
			c.CoverURL = NormalizeURL(c.CoverURL)
			c.SourceURL = NormalizeURL(c.SourceURL)
			c.Genres = NormalizeList(c.Genres)
			c.Styles = NormalizeList(c.Styles)
			c.Tags = NormalizeList(c.Tags)
			key := c.Title + "\x00" + c.SourceURL
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, c)
		}
		return out, nil
	case "author", "narrator":
		var in []PersonCandidate
		switch v := raw.(type) {
		case nil:
		case []PersonCandidate:
			in = v
		default:
			return nil, errors.New("unexpected candidate type")
		}
		out := make([]PersonCandidate, 0, len(in))
		seen := make(map[string]bool)
		for _, c := range in {
			if len(out) >= 10 {
				break
			}
			c.Provider = providerID
			c.Name = Truncate(strings.TrimSpace(c.Name), 200)
			if c.Name == "" {
				continue
			}
			c.Bio = Truncate(strings.TrimSpace(c.Bio), 5000)
			c.AvatarURL = NormalizeURL(c.AvatarURL)
			c.SourceURL = NormalizeURL(c.SourceURL)
			key := c.Name + "\x00" + c.SourceURL
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, c)
		}
		return out, nil
	default:
		return nil, errors.New("unexpected kind")
	}
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".write-test-*")
	if err != nil {
		return err
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}
