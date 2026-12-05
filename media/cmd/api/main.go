// Command api runs the Media Service: media upload, HLS transcoding and streaming.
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

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/media/internal/apierr"
	"educator/media/internal/config"
	"educator/media/internal/media"
	"educator/media/internal/storage"
	"educator/media/migrations"
	"educator/pkg/health"
	"educator/pkg/httpx"
	"educator/pkg/kafka"
	"educator/pkg/migrate"
)

const (
	startupPingTimeout = 5 * time.Second
	readyCheckTimeout  = 2 * time.Second
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("media service stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("create postgres pool: %w", err)
	}
	defer db.Close()

	store, err := storage.New(cfg.MinIO)
	if err != nil {
		return err
	}

	kcl, err := kafka.NewClient(cfg.KafkaBrokers)
	if err != nil {
		return err
	}
	defer kcl.Close()

	// Upload and streaming need both; Kafka carries only async events, so the
	// service works without it (degraded, not unavailable), as in docs/architecture.md.
	required := map[string]health.Checker{"postgres": db, "minio": store}
	optional := map[string]health.Checker{"kafka": kcl}
	if err := pingPostgres(ctx, db); err != nil {
		return err
	}
	if err := ensureBucket(ctx, store); err != nil {
		return err
	}

	if err := migrate.Up(ctx, cfg.DatabaseURL, migrations.FS); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	log.Info("database migrations applied")

	mux := http.NewServeMux()
	health.NewHandler(required, optional, readyCheckTimeout, log).Register(mux)
	resp := httpx.NewResponder(apierr.Map, log)
	media.NewHandler(media.NewService(store, media.NewRepository(db), log), resp).Register(mux)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		// Uploads lift the read and write timeouts per request (media.Handler).
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Info("media service listening", "addr", cfg.HTTPAddr)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}
	// Restore default signal handling so a second Ctrl+C kills the process immediately.
	stop()

	log.Info("shutting down", "timeout", cfg.ShutdownTimeout.String())
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http server: %w", err)
	}
	log.Info("media service stopped")
	return nil
}

// pingPostgres and ensureBucket fail startup early when a required dependency is
// unreachable, so a misconfigured container exits instead of serving 503s forever.
func pingPostgres(ctx context.Context, db *pgxpool.Pool) error {
	ctx, cancel := context.WithTimeout(ctx, startupPingTimeout)
	defer cancel()
	if err := db.Ping(ctx); err != nil {
		return fmt.Errorf("ping postgres: %w", err)
	}
	return nil
}

func ensureBucket(ctx context.Context, store *storage.Store) error {
	ctx, cancel := context.WithTimeout(ctx, startupPingTimeout)
	defer cancel()
	return store.EnsureBucket(ctx)
}
