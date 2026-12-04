package migrate

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"educator/core/migrations"
)

const (
	pgUniqueViolation = "23505"
	pgCheckViolation  = "23514"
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

func TestUpDownAgainstPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test: needs Docker")
	}
	ctx := context.Background()

	ctr, err := postgres.Run(ctx, "postgres:17-alpine",
		postgres.WithDatabase("core_db"),
		postgres.WithUsername("test"),
		postgres.WithPassword("test"),
		postgres.BasicWaitStrategies(),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := Up(cancelled, dsn, migrations.FS); !errors.Is(err, context.Canceled) {
		t.Fatalf("Up with cancelled context: err = %v, want context.Canceled", err)
	}
	if usersTableExists(t, pool) {
		t.Fatal("cancelled Up must not apply migrations")
	}

	if err := Up(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if !usersTableExists(t, pool) {
		t.Fatal("users table missing after Up")
	}

	t.Run("defaults and constraints", func(t *testing.T) {
		var role string
		err := pool.QueryRow(ctx,
			`INSERT INTO users (email, password_hash) VALUES ('a@example.com', 'h') RETURNING role`).Scan(&role)
		if err != nil {
			t.Fatalf("insert: %v", err)
		}
		if role != "student" {
			t.Errorf("default role = %q, want student", role)
		}

		rejected := []struct {
			name     string
			sql      string
			wantCode string
		}{
			{"duplicate email", `INSERT INTO users (email, password_hash) VALUES ('a@example.com', 'h')`, pgUniqueViolation},
			{"duplicate email in other case", `INSERT INTO users (email, password_hash) VALUES ('A@Example.COM', 'h')`, pgUniqueViolation},
			{"unknown role", `INSERT INTO users (email, password_hash, role) VALUES ('b@example.com', 'h', 'root')`, pgCheckViolation},
		}
		for _, r := range rejected {
			_, err := pool.Exec(ctx, r.sql)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != r.wantCode {
				t.Errorf("%s: err = %v, want SQLSTATE %s", r.name, err, r.wantCode)
			}
		}
	})

	if err := Up(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("second Up must be a no-op: %v", err)
	}

	if err := Down(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("Down: %v", err)
	}
	if usersTableExists(t, pool) {
		t.Fatal("users table still present after Down")
	}

	if err := Up(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("Up after Down: %v", err)
	}
	if !usersTableExists(t, pool) {
		t.Fatal("users table missing after re-applying Up")
	}
}

func usersTableExists(t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	var exists bool
	if err := pool.QueryRow(context.Background(),
		`SELECT to_regclass('public.users') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatalf("check users table: %v", err)
	}
	return exists
}
