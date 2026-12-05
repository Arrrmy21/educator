package migrations_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/media/migrations"
	"educator/pkg/migrate"
	"educator/pkg/testdb"
)

const (
	pgCheckViolation  = "23514"
	pgUniqueViolation = "23505"
)

func TestMigrations(t *testing.T) {
	ctx := context.Background()
	dsn := testdb.DSN(t)
	pool := testdb.Pool(t, dsn)

	if err := migrate.Up(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("Up: %v", err)
	}

	t.Run("outbox", func(t *testing.T) {
		var id int64
		var eventID string
		err := pool.QueryRow(ctx, `INSERT INTO outbox (topic, key, payload) VALUES ('t', 'k', '{}') RETURNING id, event_id`).Scan(&id, &eventID)
		if err != nil || id == 0 || eventID == "" {
			t.Fatalf("outbox insert: id = %d, event_id = %q, err = %v", id, eventID, err)
		}
	})

	t.Run("media items", func(t *testing.T) {
		const id = "11111111-1111-1111-1111-111111111111"
		var createdAt *string
		err := pool.QueryRow(ctx, `INSERT INTO media_items (id, type, storage_key, content_type, size_bytes, status)
			VALUES ($1, 'video', 'k1', 'video/mp4', 10, 'processing') RETURNING created_at::text`, id).Scan(&createdAt)
		if err != nil || createdAt == nil {
			t.Fatalf("insert: created_at = %v, err = %v; want a default timestamp", createdAt, err)
		}

		const cols = `INSERT INTO media_items (id, type, storage_key, content_type, size_bytes, status) VALUES `
		rejected := []struct{ name, sql, code string }{
			{"duplicate id", cols + `('` + id + `', 'image', 'k2', 'image/png', 1, 'ready')`, pgUniqueViolation},
			{"duplicate storage key", cols + `(gen_random_uuid(), 'image', 'k1', 'image/png', 1, 'ready')`, pgUniqueViolation},
			{"unknown type", cols + `(gen_random_uuid(), 'audio', 'k3', 'audio/mpeg', 1, 'ready')`, pgCheckViolation},
			{"unknown status", cols + `(gen_random_uuid(), 'image', 'k4', 'image/png', 1, 'uploading')`, pgCheckViolation},
			{"empty file", cols + `(gen_random_uuid(), 'image', 'k5', 'image/png', 0, 'ready')`, pgCheckViolation},
			{"empty storage key", cols + `(gen_random_uuid(), 'image', '', 'image/png', 1, 'ready')`, pgCheckViolation},
		}
		for _, r := range rejected {
			_, err := pool.Exec(ctx, r.sql)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != r.code {
				t.Errorf("%s: err = %v, want SQLSTATE %s", r.name, err, r.code)
			}
		}
	})

	if err := migrate.Down(ctx, dsn, migrations.FS); err != nil { // reverts every migration, newest first
		t.Fatalf("Down: %v", err)
	}
	if outboxTableExists(t, pool) {
		t.Fatal("outbox table still present after Down")
	}
	if err := migrate.Up(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("Up after Down: %v", err)
	}
	if !outboxTableExists(t, pool) {
		t.Fatal("outbox table missing after re-applying Up")
	}
}

func outboxTableExists(t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	var exists bool
	if err := pool.QueryRow(context.Background(),
		`SELECT to_regclass('public.outbox') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatalf("check outbox table: %v", err)
	}
	return exists
}
