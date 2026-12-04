// Package testdb starts a throwaway PostgreSQL for integration tests.
package testdb

import (
	"context"
	"io/fs"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"educator/pkg/migrate"
)

// DSN starts PostgreSQL in a container and returns its connection string. The
// container is removed when the test ends. Tests calling it are skipped with -short,
// which runs unit tests only.
func DSN(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: needs Docker")
	}
	ctx := context.Background()

	ctr, err := postgres.Run(ctx, "postgres:17-alpine",
		postgres.WithDatabase("test_db"),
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
	return dsn
}

// Pool opens a connection pool to dsn that is closed when the test ends.
func Pool(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// Migrated starts PostgreSQL, applies the service's migrations from fsys and returns
// a pool to it.
func Migrated(t *testing.T, fsys fs.FS) *pgxpool.Pool {
	t.Helper()
	dsn := DSN(t)
	if err := migrate.Up(context.Background(), dsn, fsys); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	return Pool(t, dsn)
}
