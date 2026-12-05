// Command api runs the Media Service: media upload, HLS transcoding and streaming.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/media/internal/apierr"
	"educator/media/internal/config"
	"educator/media/internal/media"
	"educator/media/internal/storage"
	"educator/media/internal/transcode"
	"educator/media/migrations"
	"educator/pkg/health"
	"educator/pkg/httpx"
	"educator/pkg/kafka"
	"educator/pkg/logging"
	"educator/pkg/migrate"
	"educator/pkg/outbox"
	"educator/pkg/telemetry"
)

const (
	startupPingTimeout = 5 * time.Second
	readyCheckTimeout  = 2 * time.Second
	traceFlushTimeout  = 5 * time.Second
	topicRetryInterval = 5 * time.Second
	relayInterval      = time.Second
	relayBatch         = 100
	consumerGroup      = "media"
	// Every attempt redoes the whole transcode, so give up sooner than the default 8.
	consumerAttempts = 3
)

func main() {
	// Info until the config is loaded; run then applies LOG_LEVEL.
	level := new(slog.LevelVar)
	log := logging.New(os.Stdout, level)
	if err := run(log, level); err != nil {
		log.Error("media service stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, level *slog.LevelVar) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	level.Set(cfg.LogLevel)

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
	// Fail at startup rather than dead-lettering every video later.
	ffmpegPath, err := exec.LookPath(cfg.FFmpegPath)
	if err != nil {
		return fmt.Errorf("find ffmpeg: %w", err)
	}

	kcl, err := kafka.NewClient(cfg.KafkaBrokers)
	if err != nil {
		return err
	}
	defer kcl.Close()
	consumer, err := kafka.NewConsumer(cfg.KafkaBrokers, consumerGroup, kafka.TopicMediaUploaded)
	if err != nil {
		return err
	}
	defer consumer.Close()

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
	// Background workers are stopped and waited for before the deferred client Close
	// calls run (defers run in reverse), also when run returns early. Not derived from
	// the signal: on SIGTERM they keep running until the HTTP server has drained, so
	// events from the last uploads are still published. A transcoding cut short then
	// leaves its video processing, and the uncommitted event is redelivered on restart.
	bgCtx, cancelBg := context.WithCancel(context.WithoutCancel(ctx))
	var bg sync.WaitGroup
	defer func() { cancelBg(); bg.Wait() }()
	bg.Go(func() {
		kafka.EnsureTopicsUntilDone(bgCtx, kcl, log, topicRetryInterval,
			kafka.TopicMediaUploaded, kafka.TopicMediaProcessed, kafka.DeadLetterTopic(consumerGroup))
	})

	if err := migrate.Up(ctx, cfg.DatabaseURL, migrations.FS); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	log.Info("database migrations applied")

	// After migrations: both need their tables.
	repo := media.NewRepository(db)
	bg.Go(func() { outbox.NewRelay(db, kcl, log, relayInterval, relayBatch).Run(bgCtx) })
	processor := media.NewProcessor(repo, store, transcode.FFmpeg{Path: ffmpegPath}, log)
	bg.Go(func() {
		kafka.Consume(bgCtx, consumer, log, kafka.Options{DeadLetterTopic: kafka.DeadLetterTopic(consumerGroup), MaxAttempts: consumerAttempts}, map[string]kafka.Handler{
			kafka.TopicMediaUploaded: kafka.HandlerFor(processor.HandleMediaUploaded),
		})
	})

	tracing, err := telemetry.NewTracing(ctx, "media", cfg.TracesEndpoint, log)
	if err != nil {
		return err
	}
	// Runs after the server has drained, so the last requests' spans are sent.
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), traceFlushTimeout)
		defer cancel()
		if err := tracing.Shutdown(flushCtx); err != nil {
			log.Warn("flush traces", "error", err)
		}
	}()
	metrics := telemetry.NewMetrics()

	mux := http.NewServeMux()
	mux.Handle("GET "+telemetry.MetricsPath, metrics.Handler())
	health.NewHandler(required, optional, readyCheckTimeout, log).Register(mux)
	resp := httpx.NewResponder(apierr.Map, log)
	media.NewHandler(media.NewService(store, repo, log), resp).Register(mux)
	media.NewDeliveryHandler(media.NewDelivery(repo, store), resp).Register(mux)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           telemetry.Middleware(mux, metrics, tracing.Provider),
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelError),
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
