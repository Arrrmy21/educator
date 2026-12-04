package migrate_test

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/pkg/migrate"
	"educator/pkg/testdb"
)

var testMigrations = fstest.MapFS{
	"000001_create_items.up.sql":   {Data: []byte("CREATE TABLE items (id int PRIMARY KEY);")},
	"000001_create_items.down.sql": {Data: []byte("DROP TABLE items;")},
}

func TestUpDownAgainstPostgres(t *testing.T) {
	ctx := context.Background()
	dsn := testdb.DSN(t)
	pool := testdb.Pool(t, dsn)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := migrate.Up(cancelled, dsn, testMigrations); !errors.Is(err, context.Canceled) {
		t.Fatalf("Up with cancelled context: err = %v, want context.Canceled", err)
	}
	if itemsTableExists(t, pool) {
		t.Fatal("cancelled Up must not apply migrations")
	}

	steps := []struct {
		name       string
		run        func(context.Context, string, fs.FS) error
		wantExists bool
	}{
		{"Up", migrate.Up, true},
		{"second Up is a no-op", migrate.Up, true},
		{"Down", migrate.Down, false},
		{"Up after Down", migrate.Up, true},
	}
	for _, s := range steps {
		if err := s.run(ctx, dsn, testMigrations); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if got := itemsTableExists(t, pool); got != s.wantExists {
			t.Fatalf("%s: items table exists = %v, want %v", s.name, got, s.wantExists)
		}
	}
}

func TestBrokenMigrationFails(t *testing.T) {
	dsn := testdb.DSN(t)
	broken := fstest.MapFS{
		"000001_broken.up.sql":   {Data: []byte("CREATE TABLE;")},
		"000001_broken.down.sql": {Data: []byte("")},
	}
	if err := migrate.Up(context.Background(), dsn, broken); err == nil {
		t.Fatal("Up with invalid SQL must fail")
	}
}

func itemsTableExists(t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	var exists bool
	if err := pool.QueryRow(context.Background(),
		`SELECT to_regclass('public.items') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatalf("check items table: %v", err)
	}
	return exists
}
