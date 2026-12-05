package config

import (
	"log/slog"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"
)

const secret32 = "0123456789abcdef0123456789abcdef"

func TestLoad(t *testing.T) {
	required := map[string]string{
		"DATABASE_URL":  "postgres://u:p@db:5432/core_db",
		"REDIS_ADDR":    "redis:6379",
		"JWT_SECRET":    secret32,
		"KAFKA_BROKERS": "kafka:9092",
	}

	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr string
	}{
		{
			name: "defaults applied",
			env:  required,
			want: Config{
				HTTPAddr:            ":8081",
				DatabaseURL:         "postgres://u:p@db:5432/core_db",
				RedisAddr:           "redis:6379",
				KafkaBrokers:        []string{"kafka:9092"},
				ShutdownTimeout:     10 * time.Second,
				JWTSecret:           secret32,
				AccessTokenTTL:      15 * time.Minute,
				RefreshTokenTTL:     7 * 24 * time.Hour,
				RefreshCookieSecure: true,
			},
		},
		{
			name: "overrides",
			env: merge(required, map[string]string{
				"HTTP_ADDR":             ":9000",
				"KAFKA_BROKERS":         "k1:9092,k2:9092",
				"SHUTDOWN_TIMEOUT":      "3s",
				"ACCESS_TOKEN_TTL":      "5m",
				"REFRESH_TOKEN_TTL":     "24h",
				"REFRESH_COOKIE_SECURE": "false",
			}),
			want: Config{
				HTTPAddr:            ":9000",
				DatabaseURL:         "postgres://u:p@db:5432/core_db",
				RedisAddr:           "redis:6379",
				KafkaBrokers:        []string{"k1:9092", "k2:9092"},
				ShutdownTimeout:     3 * time.Second,
				JWTSecret:           secret32,
				AccessTokenTTL:      5 * time.Minute,
				RefreshTokenTTL:     24 * time.Hour,
				RefreshCookieSecure: false,
			},
		},
		{
			name:    "invalid refresh token TTL",
			env:     merge(required, map[string]string{"REFRESH_TOKEN_TTL": "week"}),
			wantErr: "parse REFRESH_TOKEN_TTL",
		},
		{
			name:    "invalid refresh cookie secure flag",
			env:     merge(required, map[string]string{"REFRESH_COOKIE_SECURE": "maybe"}),
			wantErr: "parse REFRESH_COOKIE_SECURE",
		},
		{
			name:    "all required missing",
			env:     map[string]string{},
			wantErr: "DATABASE_URL, REDIS_ADDR, JWT_SECRET, KAFKA_BROKERS",
		},
		{
			name:    "one required missing",
			env:     map[string]string{"DATABASE_URL": "postgres://x", "JWT_SECRET": secret32, "KAFKA_BROKERS": "kafka:9092"},
			wantErr: "missing required environment variables: REDIS_ADDR",
		},
		{
			name:    "short JWT secret",
			env:     merge(required, map[string]string{"JWT_SECRET": secret32[:31]}),
			wantErr: "JWT_SECRET must be at least 32 bytes",
		},
		{
			name:    "invalid access token TTL",
			env:     merge(required, map[string]string{"ACCESS_TOKEN_TTL": "-1m"}),
			wantErr: "ACCESS_TOKEN_TTL must be positive",
		},
		{
			name:    "invalid shutdown timeout",
			env:     merge(required, map[string]string{"SHUTDOWN_TIMEOUT": "soon"}),
			wantErr: "parse SHUTDOWN_TIMEOUT",
		},
		{
			name:    "non-positive shutdown timeout",
			env:     merge(required, map[string]string{"SHUTDOWN_TIMEOUT": "0s"}),
			wantErr: "SHUTDOWN_TIMEOUT must be positive",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(func(k string) string { return tt.env[k] })
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func merge(a, b map[string]string) map[string]string {
	out := maps.Clone(a)
	maps.Copy(out, b)
	return out
}

func TestLoadLogLevel(t *testing.T) {
	env := map[string]string{"DATABASE_URL": "postgres://u:p@db:5432/core_db", "REDIS_ADDR": "redis:6379", "JWT_SECRET": secret32, "KAFKA_BROKERS": "kafka:9092"}
	for value, want := range map[string]slog.Level{"": slog.LevelInfo, "debug": slog.LevelDebug, "ERROR": slog.LevelError} {
		env["LOG_LEVEL"] = value
		cfg, err := Load(func(k string) string { return env[k] })
		if err != nil || cfg.LogLevel != want {
			t.Errorf("LOG_LEVEL=%q: level %v, err %v; want %v", value, cfg.LogLevel, err, want)
		}
	}
	env["LOG_LEVEL"] = "verbose"
	if _, err := Load(func(k string) string { return env[k] }); err == nil || !strings.Contains(err.Error(), "parse LOG_LEVEL") {
		t.Errorf("LOG_LEVEL=verbose: err = %v, want a parse LOG_LEVEL error", err)
	}
}

func TestLoadTracesEndpoint(t *testing.T) {
	env := map[string]string{"DATABASE_URL": "postgres://u:p@db:5432/core_db", "REDIS_ADDR": "redis:6379", "JWT_SECRET": secret32, "KAFKA_BROKERS": "kafka:9092"}
	if cfg, err := Load(func(k string) string { return env[k] }); err != nil || cfg.TracesEndpoint != "" {
		t.Fatalf("unset: endpoint %q, err %v; want tracing off", cfg.TracesEndpoint, err)
	}
	env["OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"] = " http://jaeger:4318/v1/traces "
	if cfg, err := Load(func(k string) string { return env[k] }); err != nil || cfg.TracesEndpoint != "http://jaeger:4318/v1/traces" {
		t.Errorf("set: endpoint %q, err %v", cfg.TracesEndpoint, err)
	}
	for _, bad := range []string{"jaeger:4318/v1/traces", "ftp://jaeger/v1/traces", "http:///v1/traces"} {
		env["OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"] = bad
		if _, err := Load(func(k string) string { return env[k] }); err == nil {
			t.Errorf("endpoint %q: want an error", bad)
		}
	}
}
