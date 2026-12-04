package config

import (
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	const dsn = "postgres://u:p@db:5432/content_db"

	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr string
	}{
		{
			name: "defaults applied",
			env:  map[string]string{"DATABASE_URL": dsn},
			want: Config{HTTPAddr: ":8082", DatabaseURL: dsn, ShutdownTimeout: 10 * time.Second},
		},
		{
			name: "overrides",
			env:  map[string]string{"DATABASE_URL": dsn, "HTTP_ADDR": ":9000", "SHUTDOWN_TIMEOUT": "3s"},
			want: Config{HTTPAddr: ":9000", DatabaseURL: dsn, ShutdownTimeout: 3 * time.Second},
		},
		{name: "missing database URL", env: map[string]string{}, wantErr: "missing required environment variables: DATABASE_URL"},
		{name: "invalid timeout", env: map[string]string{"DATABASE_URL": dsn, "SHUTDOWN_TIMEOUT": "soon"}, wantErr: `parse SHUTDOWN_TIMEOUT: time: invalid duration "soon"`},
		{name: "non-positive timeout", env: map[string]string{"DATABASE_URL": dsn, "SHUTDOWN_TIMEOUT": "0s"}, wantErr: "SHUTDOWN_TIMEOUT must be positive"},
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
			if got != tt.want {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
