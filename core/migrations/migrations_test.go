package migrations_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/core/migrations"
	"educator/pkg/migrate"
	"educator/pkg/testdb"
)

const (
	pgUniqueViolation = "23505"
	pgCheckViolation  = "23514"
)

func TestUsersMigration(t *testing.T) {
	ctx := context.Background()
	dsn := testdb.DSN(t)
	pool := testdb.Pool(t, dsn)

	if err := migrate.Up(ctx, dsn, migrations.FS); err != nil {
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

	if err := migrate.Up(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("second Up must be a no-op: %v", err)
	}

	if err := migrate.Down(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("Down: %v", err)
	}
	if usersTableExists(t, pool) {
		t.Fatal("users table still present after Down")
	}

	if err := migrate.Up(ctx, dsn, migrations.FS); err != nil {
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
