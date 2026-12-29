package officialplugin

import (
	"context"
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
)

// Run executes one official metadata plugin process. It prints exactly one
// ready JSON line to stdout and logs exclusively to stderr via opts.Logger.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer, opts Options) int {
	if opts.Logger == nil {
		opts.Logger = log.New(stderr, "["+opts.PluginID+"] ", log.LstdFlags)
	}
	fs := flag.NewFlagSet(opts.PluginID, flag.ContinueOnError)
	fs.SetOutput(stderr)
	listenAddr := fs.String("listen", "127.0.0.1:0", "loopback listen address (host:port)")
	showVersion := fs.Bool("version", false, "print version and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Fprintf(stdout, "%s %s\n", opts.PluginID, opts.PluginVersion)
		return 0
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "不支持的参数：%s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	if err := plugin.ValidateListenAddr(*listenAddr); err != nil {
		opts.Logger.Printf("启动失败：%v", err)
		return 2
	}
	env, err := plugin.LoadEnv(opts.PluginID, opts.PluginVersion)
	if err != nil {
		opts.Logger.Printf("启动失败：%v", err)
		return 1
	}
	if env.PluginID != opts.PluginID || env.PluginVersion != opts.PluginVersion {
		opts.Logger.Printf("启动失败：插件标识与环境不一致（期望 %s@%s，实际 %s@%s）",
			opts.PluginID, opts.PluginVersion, env.PluginID, env.PluginVersion)
		return 1
	}
	if abs, err := filepath.Abs(env.DataDir); err == nil {
		env.DataDir = abs
	}
	if err := ensureWritableDir(env.DataDir); err != nil {
		opts.Logger.Printf("启动失败：数据目录不可写：%v", err)
		return 1
	}
	opts.Token = env.PluginToken
	server, err := NewServer(opts)
	if err != nil {
		opts.Logger.Printf("启动失败：%v", err)
		return 1
	}

	httpSrv := &http.Server{
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          log.New(stderr, "["+opts.PluginID+"-http] ", log.LstdFlags),
	}
	listener, err := net.Listen("tcp", *listenAddr)
	if err != nil {
		opts.Logger.Printf("监听失败：%v", err)
		return 1
	}
	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		_ = listener.Close()
		opts.Logger.Printf("启动失败：无法获取监听端口")
		return 1
	}
	serveErr := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()
	if err := plugin.WriteReadyLine(stdout, opts.PluginID, opts.PluginVersion, tcpAddr.Port); err != nil {
		opts.Logger.Printf("写入 ready 行失败：%v", err)
		_ = httpSrv.Close()
		return 1
	}
	opts.Logger.Printf("started on 127.0.0.1:%d (id=%s version=%s)", tcpAddr.Port, opts.PluginID, opts.PluginVersion)

	exitCh := make(chan string, 1)
	var exitOnce sync.Once
	triggerExit := func(reason string) {
		exitOnce.Do(func() { exitCh <- reason })
	}
	go func() {
		_, _ = io.Copy(io.Discard, stdin)
		triggerExit("stdin EOF")
	}()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	reason := ""
	select {
	case <-server.ShutdownChan():
		reason = "/v1/shutdown"
	case r := <-exitCh:
		reason = r
	case sig := <-sigCh:
		reason = "signal " + sig.String()
	case err := <-serveErr:
		if err != nil {
			opts.Logger.Printf("HTTP 服务异常退出：%v", err)
			reason = "serve error"
		} else {
			reason = "serve stopped"
		}
	}
	opts.Logger.Printf("正在退出：%s", reason)

	watchdog := time.AfterFunc(1900*time.Millisecond, func() { os.Exit(0) })
	defer watchdog.Stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		_ = httpSrv.Close()
	}
	if server.client != nil {
		server.client.CloseIdleConnections()
	}
	return 0
}
