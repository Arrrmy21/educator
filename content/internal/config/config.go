// Package config loads Content Service settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"time"
)

// Config holds all settings the Content Service needs at startup.
type Config struct {
	HTTPAddr        string
	DatabaseURL     string
	ShutdownTimeout time.Duration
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
		ShutdownTimeout: defaultShutdownTimeout,
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = defaultHTTPAddr
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("missing required environment variables: DATABASE_URL")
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
	return cfg, nil
}
