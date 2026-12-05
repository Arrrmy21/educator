// Package config loads Core Service settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"educator/pkg/kafka"
	"educator/pkg/logging"
)

// Config holds all settings the Core Service needs at startup.
type Config struct {
	HTTPAddr            string
	DatabaseURL         string
	RedisAddr           string
	KafkaBrokers        []string
	ShutdownTimeout     time.Duration
	JWTSecret           string
	AccessTokenTTL      time.Duration
	RefreshTokenTTL     time.Duration
	RefreshCookieSecure bool
	// LogLevel is LOG_LEVEL: debug, info (default), warn or error.
	LogLevel slog.Level
	// TracesEndpoint is OTEL_EXPORTER_OTLP_TRACES_ENDPOINT, the full OTLP/HTTP URL
	// spans are sent to; empty disables tracing.
	TracesEndpoint string
}

const (
	defaultHTTPAddr        = ":8081"
	defaultShutdownTimeout = 10 * time.Second
	defaultAccessTokenTTL  = 15 * time.Minute
	defaultRefreshTokenTTL = 7 * 24 * time.Hour
	minJWTSecretBytes      = 32 // HS256 key should be at least as long as its 256-bit output
)

// Load reads the configuration using getenv (os.Getenv in production),
// so tests can supply values without mutating the process environment.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:            getenv("HTTP_ADDR"),
		DatabaseURL:         getenv("DATABASE_URL"),
		RedisAddr:           getenv("REDIS_ADDR"),
		KafkaBrokers:        kafka.ParseBrokers(getenv("KAFKA_BROKERS")),
		ShutdownTimeout:     defaultShutdownTimeout,
		JWTSecret:           getenv("JWT_SECRET"),
		AccessTokenTTL:      defaultAccessTokenTTL,
		RefreshTokenTTL:     defaultRefreshTokenTTL,
		RefreshCookieSecure: true,
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = defaultHTTPAddr
	}

	var missing []string
	if cfg.DatabaseURL == "" {
		missing = append(missing, "DATABASE_URL")
	}
	if cfg.RedisAddr == "" {
		missing = append(missing, "REDIS_ADDR")
	}
	if cfg.JWTSecret == "" {
		missing = append(missing, "JWT_SECRET")
	}
	if len(cfg.KafkaBrokers) == 0 {
		missing = append(missing, "KAFKA_BROKERS")
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}
	if len(cfg.JWTSecret) < minJWTSecretBytes {
		return Config{}, fmt.Errorf("JWT_SECRET must be at least %d bytes", minJWTSecretBytes)
	}

	var err error
	if cfg.ShutdownTimeout, err = positiveDuration(getenv, "SHUTDOWN_TIMEOUT", cfg.ShutdownTimeout); err != nil {
		return Config{}, err
	}
	if cfg.AccessTokenTTL, err = positiveDuration(getenv, "ACCESS_TOKEN_TTL", cfg.AccessTokenTTL); err != nil {
		return Config{}, err
	}
	if cfg.RefreshTokenTTL, err = positiveDuration(getenv, "REFRESH_TOKEN_TTL", cfg.RefreshTokenTTL); err != nil {
		return Config{}, err
	}
	if raw := getenv("REFRESH_COOKIE_SECURE"); raw != "" {
		if cfg.RefreshCookieSecure, err = strconv.ParseBool(raw); err != nil {
			return Config{}, fmt.Errorf("parse REFRESH_COOKIE_SECURE: %w", err)
		}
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

func positiveDuration(getenv func(string) string, key string, def time.Duration) (time.Duration, error) {
	raw := getenv(key)
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	if d <= 0 {
		return 0, errors.New(key + " must be positive")
	}
	return d, nil
}
