// Command leting-plugin-template is the minimal Leting plugin process template.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	plugin "github.com/Mr-Joker-h/leting-plugins/sdk/go"
	letingplugintemplate "github.com/example/leting-plugin-template"
)

const (
	defaultPluginID      = "com.example.template"
	defaultPluginVersion = "1.0.0"
	defaultGreeting      = "Hello, LeTing!"
)

type state struct {
	mu       sync.RWMutex
	greeting string
	started  time.Time
}

func (s *state) getGreeting() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.greeting
}

func (s *state) setGreeting(value string) {
	s.mu.Lock()
	s.greeting = value
	s.mu.Unlock()
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	probe, err := os.CreateTemp(dir, ".write-test-*")
	if err != nil {
		return fmt.Errorf("data dir not writable: %w", err)
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}

func buildHandler(token string, st *state, shutdown func()) http.Handler {
	mux := http.NewServeMux()
	auth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !plugin.RequireBearer(w, r, token) {
				return
			}
			next(w, r)
		}
	}

	mux.HandleFunc("GET /v1/health", auth(func(w http.ResponseWriter, r *http.Request) {
		plugin.WriteJSON(w, http.StatusOK, plugin.HealthResponse{
			Status:   "ok",
			Protocol: plugin.ProtocolVersion,
			UptimeMs: time.Since(st.started).Milliseconds(),
		})
	}))

	mux.HandleFunc("GET /v1/manifest", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(letingplugintemplate.ManifestJSON)
	}))

	mux.HandleFunc("GET /v1/config", auth(func(w http.ResponseWriter, r *http.Request) {
		plugin.WriteJSON(w, http.StatusOK, plugin.ConfigView{
			Values:     map[string]any{"greeting": st.getGreeting()},
			Secrets:    map[string]plugin.SecretStatus{},
			Configured: true,
		})
	}))

	mux.HandleFunc("PUT /v1/config", auth(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Values map[string]json.RawMessage `json:"values"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			plugin.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid config payload")
			return
		}
		if raw, ok := body.Values["greeting"]; ok {
			var greeting string
			if err := json.Unmarshal(raw, &greeting); err != nil || len([]rune(greeting)) > 200 ||
				strings.ContainsAny(greeting, "\r\n\t") {
				plugin.WriteJSON(w, http.StatusUnprocessableEntity, plugin.ErrorBody{
					Code:   "validation_failed",
					Error:  "greeting is invalid",
					Fields: map[string]string{"greeting": "must be a string up to 200 characters without control characters"},
				})
				return
			}
			if strings.TrimSpace(greeting) == "" {
				greeting = defaultGreeting
			}
			st.setGreeting(greeting)
		}
		plugin.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("POST /v1/events", auth(func(w http.ResponseWriter, r *http.Request) {
		plugin.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("POST /v1/rpc", auth(func(w http.ResponseWriter, r *http.Request) {
		var req plugin.RPCRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
			plugin.WriteRPCError(w, "invalid_request", "invalid rpc payload")
			return
		}
		switch req.Method {
		case "template.ping":
			plugin.WriteJSON(w, http.StatusOK, plugin.RPCResponse{OK: true, Result: map[string]any{"pong": true}})
		default:
			plugin.WriteRPCError(w, "method_not_found", "unknown rpc method")
		}
	}))

	mux.HandleFunc("POST /v1/shutdown", auth(func(w http.ResponseWriter, r *http.Request) {
		plugin.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
		if shutdown != nil {
			go func() {
				time.Sleep(100 * time.Millisecond)
				shutdown()
			}()
		}
	}))

	// Proxy business route: host forwards /api/plugins/<id>/proxy/<path> here
	// as /plugin/<path> and injects the authenticated user context headers.
	mux.HandleFunc("GET /plugin/hello", auth(func(w http.ResponseWriter, r *http.Request) {
		plugin.WriteJSON(w, http.StatusOK, map[string]any{
			"message":    st.getGreeting(),
			"userId":     r.Header.Get(plugin.HeaderUserID),
			"userRole":   r.Header.Get(plugin.HeaderUserRole),
			"requestId":  r.Header.Get(plugin.HeaderRequestID),
			"authzError": "",
		})
	}))

	return mux
}

func main() {
	log.SetOutput(os.Stderr)
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
	log.SetPrefix("[leting-plugin-template] ")

	listenAddr := flag.String("listen", "127.0.0.1:0", "loopback listen address")
	flag.Parse()
	if err := plugin.ValidateListenAddr(*listenAddr); err != nil {
		log.Printf("%v", err)
		os.Exit(2)
	}

	env, err := plugin.LoadEnv(defaultPluginID, defaultPluginVersion)
	if err != nil {
		log.Printf("%v", err)
		os.Exit(1)
	}
	if abs, err := filepath.Abs(env.DataDir); err == nil {
		env.DataDir = abs
	}
	if err := ensureWritableDir(env.DataDir); err != nil {
		log.Printf("%v", err)
		os.Exit(1)
	}

	st := &state{greeting: defaultGreeting, started: time.Now()}
	shutdownCh := make(chan struct{})
	var once sync.Once
	triggerShutdown := func() { once.Do(func() { close(shutdownCh) }) }

	srv := &http.Server{
		Handler:           buildHandler(env.PluginToken, st, triggerShutdown),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          log.New(os.Stderr, "[http] ", log.LstdFlags),
	}

	ln, err := net.Listen("tcp", *listenAddr)
	if err != nil {
		log.Printf("listen failed: %v", err)
		os.Exit(1)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	serveErr := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()

	if err := plugin.WriteReadyLine(os.Stdout, env.PluginID, env.PluginVersion, port); err != nil {
		log.Printf("write ready line failed: %v", err)
		os.Exit(1)
	}
	log.Printf("started on 127.0.0.1:%d (id=%s version=%s)", port, env.PluginID, env.PluginVersion)

	// Exit when stdin closes (host process gone) to avoid orphan processes.
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		triggerShutdown()
	}()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		triggerShutdown()
	}()

	select {
	case <-shutdownCh:
	case err := <-serveErr:
		if err != nil {
			log.Printf("http server stopped unexpectedly: %v", err)
		}
	}

	time.AfterFunc(2*time.Second, func() { os.Exit(0) })
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
	}
}
