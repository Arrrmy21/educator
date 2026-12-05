package migrations_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/media/migrations"
	"educator/pkg/migrate"
	"educator/pkg/testdb"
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
