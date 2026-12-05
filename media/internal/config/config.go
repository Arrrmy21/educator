// Package config loads Media Service settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"educator/media/internal/storage"
	"educator/pkg/kafka"
	"educator/pkg/logging"
)

// Config holds all settings the Media Service needs at startup.
type Config struct {
	HTTPAddr        string
	DatabaseURL     string
	KafkaBrokers    []string
	MinIO           storage.Config
	FFmpegPath      string
	ShutdownTimeout time.Duration
	// LogLevel is LOG_LEVEL: debug, info (default), warn or error.
	LogLevel slog.Level
	// TracesEndpoint is OTEL_EXPORTER_OTLP_TRACES_ENDPOINT, the full OTLP/HTTP URL
	// spans are sent to; empty disables tracing.
	TracesEndpoint string
}

const (
	defaultHTTPAddr        = ":8083"
	defaultBucket          = "media"
	defaultFFmpegPath      = "ffmpeg"
	defaultShutdownTimeout = 10 * time.Second
)

// Load reads the configuration using getenv (os.Getenv in production),
// so tests can supply values without mutating the process environment.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:     getenv("HTTP_ADDR"),
		DatabaseURL:  getenv("DATABASE_URL"),
		KafkaBrokers: kafka.ParseBrokers(getenv("KAFKA_BROKERS")),
		MinIO: storage.Config{
			Endpoint:  getenv("MINIO_ENDPOINT"),
			AccessKey: getenv("MINIO_ACCESS_KEY"),
			SecretKey: getenv("MINIO_SECRET_KEY"),
			Bucket:    getenv("MINIO_BUCKET"),
		},
		FFmpegPath:      getenv("FFMPEG_PATH"),
		ShutdownTimeout: defaultShutdownTimeout,
	}
	if cfg.FFmpegPath == "" {
		cfg.FFmpegPath = defaultFFmpegPath
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = defaultHTTPAddr
	}
	if cfg.MinIO.Bucket == "" {
		cfg.MinIO.Bucket = defaultBucket
	}
	var missing []string
	for _, req := range []struct{ name, value string }{
		{"DATABASE_URL", cfg.DatabaseURL},
		{"KAFKA_BROKERS", strings.Join(cfg.KafkaBrokers, ",")},
		{"MINIO_ENDPOINT", cfg.MinIO.Endpoint},
		{"MINIO_ACCESS_KEY", cfg.MinIO.AccessKey},
		{"MINIO_SECRET_KEY", cfg.MinIO.SecretKey},
	} {
		if req.value == "" {
			missing = append(missing, req.name)
		}
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}
	if raw := getenv("MINIO_USE_SSL"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("parse MINIO_USE_SSL: %w", err)
		}
		cfg.MinIO.UseSSL = v
	}
	if raw := getenv("SHUTDOWN_TIMEOUT"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("parse SHUTDOWN_TIMEOUT: %w", err)
		}
		if d <= 0 {
			return Config{}, errors.New("SHUTDOWN_TIMEOUT must be positive")
		}
		cfg.ShutdownTimeout = d
	}
	level, err := logging.ParseLevel(getenv("LOG_LEVEL"))
	if err != nil {
		return Config{}, fmt.Errorf("parse LOG_LEVEL: %w", err)
	}
	cfg.LogLevel = level
	cfg.TracesEndpoint = strings.TrimSpace(getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"))
	if cfg.TracesEndpoint != "" {
		// The exporter would quietly fall back to localhost on a bad URL.
		u, err := url.Parse(cfg.TracesEndpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return Config{}, errors.New("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT must be an http(s) URL with a host")
		}
	}
	return cfg, nil
}
