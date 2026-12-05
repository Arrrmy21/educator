// Package config loads Content Service settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"educator/pkg/kafka"
	"educator/pkg/logging"
)

// Config holds all settings the Content Service needs at startup.
type Config struct {
	HTTPAddr        string
	DatabaseURL     string
	KafkaBrokers    []string
	ShutdownTimeout time.Duration
	// LogLevel is LOG_LEVEL: debug, info (default), warn or error.
	LogLevel slog.Level
	// TracesEndpoint is OTEL_EXPORTER_OTLP_TRACES_ENDPOINT, the full OTLP/HTTP URL
	// spans are sent to; empty disables tracing.
	TracesEndpoint string
}

const (
	defaultHTTPAddr        = ":8082"
	defaultShutdownTimeout = 10 * time.Second
)

// Load reads the configuration using getenv (os.Getenv in production),
// so tests can supply values without mutating the process environment.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:        getenv("HTTP_ADDR"),
		DatabaseURL:     getenv("DATABASE_URL"),
		KafkaBrokers:    kafka.ParseBrokers(getenv("KAFKA_BROKERS")),
		ShutdownTimeout: defaultShutdownTimeout,
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = defaultHTTPAddr
	}
	var missing []string
	if cfg.DatabaseURL == "" {
		missing = append(missing, "DATABASE_URL")
	}
	if len(cfg.KafkaBrokers) == 0 {
		missing = append(missing, "KAFKA_BROKERS")
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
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
