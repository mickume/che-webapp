// Command server is the che-webapp "editor": a tiny HTTP server that serves a
// Hello World page and a browser terminal into the container it runs in.
//
// It is meant to run inside a dev container of an Eclipse Che / Red Hat
// Dev Spaces workspace, behind the Che gateway. The gateway handles TLS and
// authentication, so the server itself speaks plain HTTP and, by default,
// only listens on the loopback interface.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mickume/che-webapp/internal/terminal"
	"github.com/mickume/che-webapp/web"
)

const (
	defaultHost = "127.0.0.1"
	defaultPort = "3100"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	addr := net.JoinHostPort(envOr("CODE_HOST", defaultHost), envOr("WEBAPP_PORT", defaultPort))
	srv := &http.Server{
		Addr:              addr,
		Handler:           newHandler(terminal.NewHandler(logger)),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// In a workspace the server is started through nohup, i.e. with SIGHUP
	// ignored, and an ignored signal is inherited by child processes. The
	// shells we spawn rely on SIGHUP to shut down when their terminal goes
	// away, so take over the signal here (and drop it) instead: handled
	// signals are reset to their default action in children.
	hangups := make(chan os.Signal, 1)
	signal.Notify(hangups, syscall.SIGHUP)
	go func() {
		for range hangups {
		}
	}()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	logger.Info("che-webapp listening", "addr", "http://"+addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("server failed", "err", err)
		os.Exit(1)
	}
}

// newHandler wires up the three routes of the application.
func newHandler(term http.Handler) http.Handler {
	mux := http.NewServeMux()

	// The Che gateway and the dashboard probe this path (without
	// authentication) to find out whether the editor is up.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})

	mux.Handle("GET /terminal/ws", term)

	// Everything else is the embedded web page and its assets.
	mux.Handle("GET /", http.FileServerFS(web.Assets))

	return mux
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
