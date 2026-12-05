package config

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	const dsn = "postgres://u:p@db:5432/content_db"
	brokers := []string{"kafka:9092", "kafka2:9092"}

	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr string
	}{
		{
			name: "defaults applied",
			env:  map[string]string{"DATABASE_URL": dsn, "KAFKA_BROKERS": "kafka:9092, kafka2:9092"},
			want: Config{HTTPAddr: ":8082", DatabaseURL: dsn, KafkaBrokers: brokers, ShutdownTimeout: 10 * time.Second},
		},
		{
			name: "overrides",
			env:  map[string]string{"DATABASE_URL": dsn, "KAFKA_BROKERS": "kafka:9092,kafka2:9092", "HTTP_ADDR": ":9000", "SHUTDOWN_TIMEOUT": "3s"},
			want: Config{HTTPAddr: ":9000", DatabaseURL: dsn, KafkaBrokers: brokers, ShutdownTimeout: 3 * time.Second},
		},
		{name: "all required missing", env: map[string]string{}, wantErr: "missing required environment variables: DATABASE_URL, KAFKA_BROKERS"},
		{name: "blank broker list", env: map[string]string{"DATABASE_URL": dsn, "KAFKA_BROKERS": " , "}, wantErr: "missing required environment variables: KAFKA_BROKERS"},
		{name: "invalid timeout", env: map[string]string{"DATABASE_URL": dsn, "KAFKA_BROKERS": "kafka:9092", "SHUTDOWN_TIMEOUT": "soon"}, wantErr: `parse SHUTDOWN_TIMEOUT: time: invalid duration "soon"`},
		{name: "non-positive timeout", env: map[string]string{"DATABASE_URL": dsn, "KAFKA_BROKERS": "kafka:9092", "SHUTDOWN_TIMEOUT": "0s"}, wantErr: "SHUTDOWN_TIMEOUT must be positive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(func(k string) string { return tt.env[k] })
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("Load() error = %v, want %q", err, tt.wantErr)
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

func TestLoadLogLevel(t *testing.T) {
	env := map[string]string{"DATABASE_URL": "postgres://u:p@db:5432/content_db", "KAFKA_BROKERS": "kafka:9092"}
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
	env := map[string]string{"DATABASE_URL": "postgres://u:p@db:5432/content_db", "KAFKA_BROKERS": "kafka:9092"}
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
