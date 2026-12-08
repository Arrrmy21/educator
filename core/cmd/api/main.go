// Command api runs the Core Service: auth, users and progress tracking.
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
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"educator/core/internal/apierr"
	"educator/core/internal/auth"
	"educator/core/internal/config"
	"educator/core/internal/course"
	"educator/core/internal/enrollment"
	"educator/core/internal/presence"
	"educator/core/internal/progress"
	"educator/core/internal/stats"
	"educator/core/internal/user"
	"educator/core/migrations"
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
	consumerGroup      = "core"
	relayInterval      = time.Second
	relayBatch         = 100
	// A student counts as online for onlineWindow after their last authenticated request.
	onlineWindow        = 5 * time.Minute
	onlineTouchInterval = time.Minute
	onlineCountTTL      = 10 * time.Second
	onlineQueueSize     = 1024
)

func main() {
	// Info until the config is loaded; run then applies LOG_LEVEL.
	level := new(slog.LevelVar)
	log := logging.New(os.Stdout, level)
	if err := run(log, level); err != nil {
		log.Error("core service stopped with error", "error", err)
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

	// Short timeouts, one dial attempt, one command retry: Redis is optional, so when it
	// is down requests should fall back quickly. The client defaults (5 dial attempts
	// per connection) made each request wait over 5s with Redis stopped.
	rdb := redis.NewClient(&redis.Options{
		Addr:          cfg.RedisAddr,
		DialTimeout:   time.Second,
		DialerRetries: 1,
		ReadTimeout:   time.Second,
		WriteTimeout:  time.Second,
		MaxRetries:    1,
	})
	defer func() {
		if err := rdb.Close(); err != nil {
			log.Warn("close redis client", "error", err)
		}
	}()

	kcl, err := kafka.NewClient(cfg.KafkaBrokers)
	if err != nil {
		return err
	}
	defer kcl.Close()
	consumer, err := kafka.NewConsumer(cfg.KafkaBrokers, consumerGroup,
		kafka.TopicUserEnrolled, kafka.TopicCoursePublished, kafka.TopicCourseDeleted, kafka.TopicLessonDeleted)
	if err != nil {
		return err
	}
	defer consumer.Close()

	required := map[string]health.Checker{"postgres": db}
	// Redis is a cache and Kafka carries only async events: per docs/architecture.md
	// the service keeps running without either.
	redisCheck := health.CheckerFunc(func(ctx context.Context) error { return rdb.Ping(ctx).Err() })
	optional := map[string]health.Checker{"redis": redisCheck, "kafka": kcl}
	if err := pingAll(ctx, required); err != nil {
		return err
	}
	// Kafka is left out: it usually starts after this service, and the topic loop
	// below already logs while it is unreachable.
	if err := pingAll(ctx, map[string]health.Checker{"redis": redisCheck}); err != nil {
		log.Warn("starting without optional dependency", "error", err)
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
			kafka.TopicLessonCompleted, kafka.DeadLetterTopic(consumerGroup))
	})

	if err := migrate.Up(ctx, cfg.DatabaseURL, migrations.FS); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	log.Info("database migrations applied")

	// After migrations: the handlers write to the cache tables.
	enrollments := enrollment.NewService(enrollment.NewRepository(db))
	courses := course.NewService(course.NewRepository(db))
	bg.Go(func() { outbox.NewRelay(db, kcl, log, relayInterval, relayBatch).Run(bgCtx) })
	bg.Go(func() {
		kafka.Consume(bgCtx, consumer, log, kafka.Options{DeadLetterTopic: kafka.DeadLetterTopic(consumerGroup)}, map[string]kafka.Handler{
			kafka.TopicUserEnrolled:    kafka.HandlerFor(enrollments.HandleUserEnrolled),
			kafka.TopicCoursePublished: kafka.HandlerFor(courses.HandleCoursePublished),
			kafka.TopicCourseDeleted:   kafka.HandlerFor(courses.HandleCourseDeleted),
			kafka.TopicLessonDeleted:   kafka.HandlerFor(courses.HandleLessonDeleted),
		})
	})

	presenceSvc, err := presence.NewService(presence.NewRedisStore(rdb, onlineWindow), presence.Options{
		Window:        onlineWindow,
		TouchInterval: onlineTouchInterval,
		CountTTL:      onlineCountTTL,
		QueueSize:     onlineQueueSize,
	}, log)
	if err != nil {
		return fmt.Errorf("init presence service: %w", err)
	}
	bg.Go(func() { presenceSvc.Run(bgCtx) })

	users := user.NewRepository(db)
	authSvc, err := auth.NewService(
		users,
		auth.NewTokenIssuer([]byte(cfg.JWTSecret), cfg.AccessTokenTTL),
		auth.NewRedisRefreshStore(rdb),
		auth.Options{RefreshTTL: cfg.RefreshTokenTTL, BcryptCost: bcrypt.DefaultCost, Activity: presenceSvc},
		log,
	)
	if err != nil {
		return fmt.Errorf("init auth service: %w", err)
	}
	resp := httpx.NewResponder(apierr.Map, log)

	tracing, err := telemetry.NewTracing(ctx, "core", cfg.TracesEndpoint, log)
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
	auth.NewHandler(authSvc, resp, cfg.RefreshCookieSecure).Register(mux)
	user.NewHandler(user.NewService(users), resp).Register(mux)
	presence.NewHandler(presenceSvc, resp).Register(mux)
	stats.NewHandler(stats.NewService(stats.NewRepository(db)), resp).Register(mux)
	progressSvc := progress.NewService(course.NewRepository(db), enrollment.NewRepository(db), progress.NewRepository(db))
	progress.NewHandler(progressSvc, resp).Register(mux)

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
		log.Info("core service listening", "addr", cfg.HTTPAddr)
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
	log.Info("core service stopped")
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
