// Command leting-plugin-notify-telegram runs the Leting Telegram notification plugin process.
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

	letingpluginnotify "github.com/Mr-Joker-h/leting-plugins/plugins/notify-telegram"
	"github.com/Mr-Joker-h/leting-plugins/plugins/notify-telegram/internal/server"
	"github.com/Mr-Joker-h/leting-plugins/plugins/notify-telegram/pluginapi"
)

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func isLoopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	switch host {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建数据目录失败: %w", err)
	}
	probe, err := os.CreateTemp(dir, ".write-test-*")
	if err != nil {
		return fmt.Errorf("数据目录不可写: %w", err)
	}
	name := probe.Name()
	if _, err := probe.Write([]byte("ok")); err != nil {
		probe.Close()
		os.Remove(name)
		return fmt.Errorf("数据目录不可写: %w", err)
	}
	if err := probe.Close(); err != nil {
		os.Remove(name)
		return fmt.Errorf("数据目录不可写: %w", err)
	}
	_ = os.Remove(name)
	return nil
}

func main() {
	log.SetOutput(os.Stderr)
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
	log.SetPrefix("[leting-plugin-notify-telegram] ")

	listenAddr := flag.String("listen", "127.0.0.1:0", "loopback listen address")
	flag.Parse()

	host, _, err := net.SplitHostPort(*listenAddr)
	if err != nil {
		log.Printf("invalid --listen address: %v", err)
		os.Exit(2)
	}
	if !isLoopbackHost(host) {
		log.Printf("--listen must bind to a loopback address, got %q", host)
		os.Exit(2)
	}

	pluginID := envOr("LETING_PLUGIN_ID", pluginapi.PluginID)
	pluginVersion := envOr("LETING_PLUGIN_VERSION", pluginapi.PluginVersion)
	dataDir := strings.TrimSpace(os.Getenv("LETING_DATA_DIR"))
	pluginToken := strings.TrimSpace(os.Getenv("LETING_PLUGIN_TOKEN"))
	hostAPIURL := strings.TrimSpace(os.Getenv("LETING_HOST_API_URL"))
	hostAPIToken := strings.TrimSpace(os.Getenv("LETING_HOST_API_TOKEN"))
	hostVersion := strings.TrimSpace(os.Getenv("LETING_HOST_VERSION"))

	if dataDir == "" {
		log.Printf("LETING_DATA_DIR is required")
		os.Exit(1)
	}
	if pluginToken == "" {
		log.Printf("LETING_PLUGIN_TOKEN is required")
		os.Exit(1)
	}
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}
	if err := ensureWritableDir(dataDir); err != nil {
		log.Printf("%v", err)
		os.Exit(1)
	}

	srv, err := server.New(server.Options{
		PluginID:      pluginID,
		PluginVersion: pluginVersion,
		DataDir:       dataDir,
		PluginToken:   pluginToken,
		HostAPIURL:    hostAPIURL,
		HostAPIToken:  hostAPIToken,
		HostVersion:   hostVersion,
		ManifestJSON:  letingpluginnotify.ManifestJSON,
	})
	if err != nil {
		log.Printf("initialize server failed: %v", err)
		os.Exit(1)
	}

	ln, err := net.Listen("tcp", *listenAddr)
	if err != nil {
		log.Printf("listen failed: %v", err)
		os.Exit(1)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || tcpAddr.Port <= 0 {
		ln.Close()
		log.Printf("unexpected listener address %s", ln.Addr())
		os.Exit(1)
	}

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          log.New(os.Stderr, "[http] ", log.LstdFlags),
	}

	var once sync.Once
	shutdownCh := make(chan struct{})
	triggerShutdown := func() {
		once.Do(func() { close(shutdownCh) })
	}
	srv.SetShutdown(triggerShutdown)

	workerCtx, cancelWorker := context.WithCancel(context.Background())
	srv.Start(workerCtx)

	serveErr := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()

	ready := pluginapi.ReadyLine{
		Type:     "ready",
		Protocol: pluginapi.ProtocolVersion,
		ID:       pluginID,
		Version:  pluginVersion,
		Port:     tcpAddr.Port,
	}
	line, err := json.Marshal(ready)
	if err != nil {
		log.Printf("marshal ready line failed: %v", err)
		os.Exit(1)
	}
	if _, err := fmt.Fprintln(os.Stdout, string(line)); err != nil {
		log.Printf("write ready line failed: %v", err)
		os.Exit(1)
	}
	log.Printf("started on 127.0.0.1:%d (id=%s version=%s)", tcpAddr.Port, pluginID, pluginVersion)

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
	case <-srv.ShutdownChan():
	case err := <-serveErr:
		if err != nil {
			log.Printf("http server stopped unexpectedly: %v", err)
		}
	}

	time.AfterFunc(2*time.Second, func() {
		log.Printf("shutdown watchdog fired, exiting")
		os.Exit(0)
	})
	cancelWorker()
	srv.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		_ = httpServer.Close()
	}
	os.Exit(0)
}
