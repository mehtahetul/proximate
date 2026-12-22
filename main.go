package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/mehtahetul/proximate/internal/config"
	"github.com/mehtahetul/proximate/internal/db"
	"github.com/mehtahetul/proximate/internal/handlers"
	"github.com/mehtahetul/proximate/internal/middleware"
	"github.com/mehtahetul/proximate/internal/routes"
	"github.com/mehtahetul/proximate/internal/web"
	"github.com/mehtahetul/proximate/internal/worker"
)

const (
	cleanupInterval = 10 * time.Minute
	shutdownTimeout = 10 * time.Second
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("server failed", "error", err)
		os.Exit(1)
	}
	slog.Info("server stopped")
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// Schema first: bring the database up to the latest migration
	// before anything tries to query it.
	if err := db.RunMigrations(); err != nil {
		return err
	}
	if err := db.Connect(); err != nil {
		return err
	}
	if err := db.ConnectRedis(); err != nil {
		return err
	}

	// Our own logger and recovery instead of gin.Default()'s, which print
	// full URLs. The logger goes first so it also sees requests that panic.
	r := gin.New()
	r.Use(middleware.RequestLogger, middleware.Recovery())

	// ClientIP() believes X-Forwarded-For only when the request comes from
	// one of these addresses, because any client can forge that header.
	// Empty locally; in Docker it is the network that Caddy is on.
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return fmt.Errorf("configure trusted proxies: %w", err)
	}
	var google *handlers.Google
	if cfg.GoogleClientID != "" {
		google = handlers.NewGoogle(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.PublicURL)
	}
	routes.RegisterRoutes(r, google)

	if err := web.Register(r); err != nil {
		return fmt.Errorf("load frontend: %w", err)
	}

	// ctx is cancelled by Ctrl+C, or by the SIGTERM a host sends on redeploy.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.RunCleanup(ctx, db.DB, cleanupInterval)
	}()

	srv := &http.Server{Addr: ":" + cfg.Port, Handler: r, ReadHeaderTimeout: 10 * time.Second}
	srvErr := make(chan error, 1)
	go func() { srvErr <- srv.ListenAndServe() }()
	slog.Info("server started", "addr", srv.Addr)

	select {
	case err := <-srvErr: // e.g. the port is already in use
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
	}
	stop() // a second Ctrl+C now kills the process at once
	slog.Info("shutting down")

	// One deadline shared by all three steps below.
	deadline, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	// Shutdown stops new requests and waits for running ones. It ignores
	// WebSockets, so those are closed separately.
	err = srv.Shutdown(deadline)
	err = errors.Join(err, handlers.CloseChats(deadline))
	select {
	case <-workerDone:
	case <-deadline.Done():
		err = errors.Join(err, errors.New("cleanup worker did not stop in time"))
	}
	return err
}
