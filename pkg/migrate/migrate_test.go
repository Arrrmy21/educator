package migrate

import (
	"strings"
	"testing"
)

func TestPgx5URL(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr string
	}{
		{name: "postgres scheme", in: "postgres://u:p@db:5432/core_db?sslmode=disable", want: "pgx5://u:p@db:5432/core_db?sslmode=disable"},
		{name: "postgresql scheme", in: "postgresql://u:p@db/core_db", want: "pgx5://u:p@db/core_db"},
		{name: "unsupported scheme", in: "mysql://u:p@db/core_db", wantErr: `unsupported database URL scheme "mysql"`},
		{name: "invalid URL hides input", in: "postgres://u:s3cret@db:bad port/x", wantErr: "parse database URL: invalid URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pgx5URL(tt.in)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("pgx5URL() error = %v, want %q", err, tt.wantErr)
				}
				if strings.Contains(err.Error(), "s3cret") {
					t.Errorf("error leaks password: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("pgx5URL() unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("pgx5URL() = %q, want %q", got, tt.want)
			}
		})
	}
}
