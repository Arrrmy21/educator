// Command api runs the Content Service: courses, lessons and enrollment.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/admin"
	"educator/content/internal/apierr"
	"educator/content/internal/catalog"
	"educator/content/internal/completion"
	"educator/content/internal/config"
	"educator/content/internal/course"
	"educator/content/internal/enrollment"
	"educator/content/internal/lesson"
	"educator/content/internal/lessonmedia"
	"educator/content/migrations"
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
	consumerGroup      = "content"
)

func main() {
	// Info until the config is loaded; run then applies LOG_LEVEL.
	level := new(slog.LevelVar)
	log := logging.New(os.Stdout, level)
	if err := run(log, level); err != nil {
		log.Error("content service stopped with error", "error", err)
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

	kcl, err := kafka.NewClient(cfg.KafkaBrokers)
	if err != nil {
		return err
	}
	defer kcl.Close()
	consumer, err := kafka.NewConsumer(cfg.KafkaBrokers, consumerGroup, kafka.TopicLessonCompleted, kafka.TopicMediaProcessed)
	if err != nil {
		return err
	}
	defer consumer.Close()

	required := map[string]health.Checker{"postgres": db}
	// Kafka carries only async events: per docs/architecture.md the synchronous API
	// keeps working while it is down, so it is optional (degraded, not unavailable).
	optional := map[string]health.Checker{"kafka": kcl}
	if err := pingAll(ctx, required); err != nil {
		return err
	}
	// Background workers are stopped and waited for before the deferred client Close
	// calls run (defers run in reverse), also when run returns early. Not derived from
	// the signal: on SIGTERM they keep running until the HTTP server has drained, so
	// events from the last requests are still published.
	bgCtx, cancelBg := context.WithCancel(context.WithoutCancel(ctx))
	var bg sync.WaitGroup
	defer func() { cancelBg(); bg.Wait() }()
	bg.Go(func() {
		kafka.EnsureTopicsUntilDone(bgCtx, kcl, log, topicRetryInterval,
			kafka.TopicUserEnrolled, kafka.TopicCoursePublished, kafka.TopicLessonDeleted, kafka.TopicCourseDeleted,
			kafka.DeadLetterTopic(consumerGroup))
	})

	if err := migrate.Up(ctx, cfg.DatabaseURL, migrations.FS); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	log.Info("database migrations applied")

	// After migrations: both need their tables.
	bg.Go(func() { outbox.NewRelay(db, kcl, log, relayInterval, relayBatch).Run(bgCtx) })
	completions := completion.NewService(completion.NewRepository(db))
	lessonMedia := lessonmedia.NewService(lessonmedia.NewRepository(db))
	bg.Go(func() {
		kafka.Consume(bgCtx, consumer, log, kafka.Options{DeadLetterTopic: kafka.DeadLetterTopic(consumerGroup)}, map[string]kafka.Handler{
			kafka.TopicLessonCompleted: kafka.HandlerFor(completions.HandleLessonCompleted),
			kafka.TopicMediaProcessed:  kafka.HandlerFor(lessonMedia.HandleMediaProcessed),
		})
	})

	tracing, err := telemetry.NewTracing(ctx, "content", cfg.TracesEndpoint, log)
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
	course.NewHandler(course.NewService(course.NewRepository(db)), resp).Register(mux)
	lesson.NewHandler(lesson.NewService(lesson.NewRepository(db)), resp).Register(mux)
	lessonmedia.NewHandler(lessonMedia, resp).Register(mux)
	catalog.NewHandler(catalog.NewService(catalog.NewRepository(db)), resp).Register(mux)
	enrollment.NewHandler(enrollment.NewService(enrollment.NewRepository(db)), resp).Register(mux)
	admin.NewHandler(admin.NewService(admin.NewRepository(db)), resp).Register(mux)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           telemetry.Middleware(mux, metrics, tracing.Provider),
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelError),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Info("content service listening", "addr", cfg.HTTPAddr)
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
	log.Info("content service stopped")
	return nil
}

// pingAll fails startup early when a dependency is unreachable, so a
// misconfigured container exits instead of serving 503s forever.
func pingAll(ctx context.Context, checks map[string]health.Checker) error {
	ctx, cancel := context.WithTimeout(ctx, startupPingTimeout)
	defer cancel()
	for name, c := range checks {
		if err := c.Ping(ctx); err != nil {
			return fmt.Errorf("ping %s: %w", name, err)
		}
	}
	return nil
}
