package main

import (
	"context"
	"flag"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"
	"time"
)

func main() {
	// 限制 Go 调度并发与内存软上限，配合 Jetsam 控制避免触及 iOS 进程线程数（32）及内存红线
	runtime.GOMAXPROCS(4)
	debug.SetMemoryLimit(96 << 20)
	jetsamMsg := raiseJetsamMemoryLimit(256)

	listenAddr := flag.String("listen", envOrDefault("SINGBOXJB_LISTEN", "127.0.0.1:19099"), "HTTP control listen address")
	dataDir := flag.String("data-dir", envOrDefault("SINGBOXJB_DATA_DIR", "/var/jb/var/db/singboxjb"), "Data and config directory")
	logDir := flag.String("log-dir", envOrDefault("SINGBOXJB_LOG_DIR", "/var/jb/var/log/singboxjb"), "Log output directory")
	flag.Parse()

	svc, err := NewService(*dataDir, *logDir)
	if err != nil {
		_, _ = os.Stderr.WriteString("init service failed: " + err.Error() + "\n")
		os.Exit(1)
	}
	svc.Logs().AppendSystem("info", jetsamMsg)

	ln, err := net.Listen("tcp", *listenAddr)
	if err != nil {
		svc.Logs().AppendSystem("error", "listen control api failed: "+err.Error())
		os.Exit(1)
	}

	srv := &http.Server{
		Handler:           NewAPIHandler(svc),
		ReadHeaderTimeout: 10 * time.Second,
	}

	svc.Logs().AppendSystem("info", "singboxd control API listening on "+*listenAddr)

	errCh := make(chan error, 1)
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && serveErr != http.ErrServerClosed {
			errCh <- serveErr
		}
		close(errCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

	select {
	case sig := <-sigCh:
		svc.Logs().AppendSystem("info", "received signal "+sig.String()+", shutting down")
	case serveErr := <-errCh:
		if serveErr != nil {
			svc.Logs().AppendSystem("error", "control API error: "+serveErr.Error())
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	_ = svc.Stop()
	svc.Logs().Close()
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
