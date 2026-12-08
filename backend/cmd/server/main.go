package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/api"
	"github.com/akash4sh/containerwatch/backend/internal/auth"
	"github.com/akash4sh/containerwatch/backend/internal/config"
	"github.com/akash4sh/containerwatch/backend/internal/database"
	"github.com/akash4sh/containerwatch/backend/internal/history"
	"github.com/akash4sh/containerwatch/backend/internal/hosts"
	"github.com/akash4sh/containerwatch/backend/internal/workspace"
	"github.com/akash4sh/containerwatch/backend/migrations"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var version = "dev"
var revision = "unknown"

func main() {
	level := new(slog.LevelVar)
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	// net/http emits operational messages through the standard log API.
	stdlog := slog.NewLogLogger(logger.Handler(), slog.LevelError)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	command := "serve"
	if len(os.Args) == 2 {
		command = os.Args[1]
	} else if len(os.Args) > 2 {
		command = ""
	}

	var err error
	switch command {
	case "version":
		fmt.Printf("containerwatch %s (%s, %s %s/%s)\n", version, revision, runtime.Version(), runtime.GOOS, runtime.GOARCH)
	case "probe":
		err = probe(ctx)
	case "serve":
		err = serve(ctx, logger, level, stdlog)
	case "migrate", "bootstrap-admin":
		err = setup(ctx, command, logger)
	default:
		err = errors.New("usage: server [serve|migrate|bootstrap-admin|version|probe]")
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			logger.Error("database command failed", "command", command, "sqlstate", pgErr.Code)
		} else {
			logger.Error("command failed", "error", err)
		}
		stop()
		os.Exit(1)
	}
}

func setup(ctx context.Context, command string, logger *slog.Logger) error {
	dsn, err := config.DatabaseURL()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	pool, err := database.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	if command == "migrate" {
		if err := migrations.Apply(ctx, pool); err != nil {
			return fmt.Errorf("database migration failed: %w", err)
		}
		logger.Info("database migrations verified")
		return nil
	}
	if err := migrations.Verify(ctx, pool); err != nil {
		return fmt.Errorf("database schema verification failed: %w", err)
	}
	password, err := config.FileSecret("BOOTSTRAP_ADMIN_PASSWORD_FILE", os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"))
	if err != nil {
		return err
	}
	if err := auth.Bootstrap(ctx, pool, os.Getenv("BOOTSTRAP_ADMIN_EMAIL"), password); err != nil {
		return err
	}
	logger.Info("initial administrator created")
	return nil
}

func serve(ctx context.Context, logger *slog.Logger, level *slog.LevelVar, stdlog *log.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	level.Set(cfg.LogLevel)
	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pool, err := database.Open(startup, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := migrations.Verify(startup, pool); err != nil {
		return fmt.Errorf("database schema verification failed: %w", err)
	}
	cancel()

	store := auth.New(pool, cfg.SessionTTL)
	cleanupCtx, stopCleanup := context.WithCancel(ctx)
	cleanupDone := make(chan struct{})
	historyDone := make(chan struct{})
	go func() { defer close(historyDone); cleanHistory(cleanupCtx, pool, cfg.HistoryRetention, logger) }()
	go func() {
		defer close(cleanupDone)
		cleanSessions(cleanupCtx, store, logger)
	}()
	defer func() {
		stopCleanup()
		<-cleanupDone
		<-historyDone
	}()

	managed := workspace.New(pool, cfg.HeartbeatTimeout)
	handler := api.New(store, hosts.New(pool, cfg.HeartbeatTimeout), cfg, logger, func(ctx context.Context) error { return migrations.Verify(ctx, pool) }, managed)
	alertDone := make(chan struct{})
	go func() {
		defer close(alertDone)
		managed.Run(cleanupCtx, cfg.AlertEvaluationInterval, handler.NotifyInfrastructure, func(err error) {
			logger.Warn("alert evaluation failed", "error_type", fmt.Sprintf("%T", err))
		})
	}()
	defer func() { stopCleanup(); <-alertDone }()
	diagnosticsDone := make(chan struct{})
	go func() {
		defer close(diagnosticsDone)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-cleanupCtx.Done():
				return
			case <-ticker.C:
				stats := pool.Stat()
				ok, failed := handler.IngestCounts()
				logger.Info("service counters", "db_connections", stats.TotalConns(), "db_in_use", stats.AcquiredConns(),
					"db_wait_count", stats.EmptyAcquireCount(), "db_canceled_acquires", stats.CanceledAcquireCount(),
					"telemetry_accepted", ok, "telemetry_rejected", failed)
			}
		}
	}()
	defer func() { stopCleanup(); <-diagnosticsDone }()
	server := &http.Server{
		Addr:              cfg.Address,
		Handler:           handler,
		ErrorLog:          stdlog,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 * 1024,
	}
	listen := make(chan error, 1)
	go func() {
		logger.Info("starting HTTP server", "address", cfg.Address, "version", version, "revision", revision, "db_pool_max", pool.Stat().MaxConns())
		listen <- server.ListenAndServe()
	}()
	select {
	case err := <-listen:
		return err
	case <-ctx.Done():
		logger.Info("shutting down HTTP server")
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return fmt.Errorf("HTTP shutdown failed: %w", err)
		}
		if err := <-listen; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func cleanSessions(ctx context.Context, store *auth.Store, logger *slog.Logger) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		query, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := store.DeleteExpired(query)
		cancel()
		if err != nil && ctx.Err() == nil {
			logger.WarnContext(ctx, "expired session cleanup failed", "error_type", fmt.Sprintf("%T", err))
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

func cleanHistory(ctx context.Context, pool *pgxpool.Pool, retention history.Retention, logger *slog.Logger) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		work, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := retention.Prune(work, pool, time.Now())
		cancel()
		if err != nil && ctx.Err() == nil {
			logger.WarnContext(ctx, "metric retention cleanup failed", "error_type", fmt.Sprintf("%T", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func probe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8080/readyz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return errors.New("backend readiness probe failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("backend is not ready")
	}
	return nil
}
