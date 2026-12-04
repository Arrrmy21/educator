package migrations_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/migrations"
	"educator/pkg/migrate"
	"educator/pkg/testdb"
)

const pgCheckViolation = "23514"

func TestCoursesMigration(t *testing.T) {
	ctx := context.Background()
	dsn := testdb.DSN(t)
	pool := testdb.Pool(t, dsn)

	if err := migrate.Up(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("Up: %v", err)
	}

	t.Run("defaults", func(t *testing.T) {
		var id, status, description string
		err := pool.QueryRow(ctx,
			`INSERT INTO courses (title) VALUES ('Go basics') RETURNING id, status, description`).Scan(&id, &status, &description)
		if err != nil {
			t.Fatalf("insert: %v", err)
		}
		if id == "" || status != "draft" || description != "" {
			t.Errorf("defaults: id=%q status=%q description=%q, want generated id, draft, empty", id, status, description)
		}
	})

	t.Run("soft delete column", func(t *testing.T) {
		var deletedAt *string
		if err := pool.QueryRow(ctx, `INSERT INTO courses (title) VALUES ('x') RETURNING deleted_at::text`).Scan(&deletedAt); err != nil {
			t.Fatalf("insert: %v", err)
		}
		if deletedAt != nil {
			t.Errorf("deleted_at = %v, want NULL for a new course", *deletedAt)
		}
	})

	t.Run("constraints", func(t *testing.T) {
		rejected := []struct{ name, sql string }{
			{"unknown status", `INSERT INTO courses (title, status) VALUES ('x', 'archived')`},
			{"empty title", `INSERT INTO courses (title) VALUES ('')`},
			{"blank title", `INSERT INTO courses (title) VALUES ('   ')`},
		}
		for _, r := range rejected {
			_, err := pool.Exec(ctx, r.sql)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != pgCheckViolation {
				t.Errorf("%s: err = %v, want SQLSTATE %s", r.name, err, pgCheckViolation)
			}
		}
	})

	if err := migrate.Down(ctx, dsn, migrations.FS); err != nil { // reverts 000002, then 000001
		t.Fatalf("Down: %v", err)
	}
	if coursesTableExists(t, pool) {
		t.Fatal("courses table still present after Down")
	}
	if err := migrate.Up(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("Up after Down: %v", err)
	}
	if !coursesTableExists(t, pool) {
		t.Fatal("courses table missing after re-applying Up")
	}
}

func coursesTableExists(t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	var exists bool
	if err := pool.QueryRow(context.Background(),
		`SELECT to_regclass('public.courses') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatalf("check courses table: %v", err)
	}
	return exists
}
