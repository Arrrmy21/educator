// Package migrate applies the service's SQL migrations with golang-migrate.
package migrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"

	gomigrate "github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers the pgx5:// driver
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// Up applies all pending migrations from fsys. It is a no-op when the schema is current.
//
// golang-migrate serializes instances with a Postgres advisory lock. An instance that
// cannot get it within the lock timeout (15s) fails, but only after the holder releases
// the lock (the library's lock query is not cancellable), and it ignores ctx meanwhile.
// The service then exits and its restart policy retries.
func Up(ctx context.Context, databaseURL string, fsys fs.FS) error {
	return run(ctx, databaseURL, fsys, (*gomigrate.Migrate).Up)
}

// Down reverts all applied migrations.
func Down(ctx context.Context, databaseURL string, fsys fs.FS) error {
	return run(ctx, databaseURL, fsys, (*gomigrate.Migrate).Down)
}

func run(ctx context.Context, databaseURL string, fsys fs.FS, step func(*gomigrate.Migrate) error) (err error) {
	src, err := iofs.New(fsys, ".")
	if err != nil {
		return fmt.Errorf("open migration source: %w", err)
	}

	dbURL, err := pgx5URL(databaseURL)
	if err != nil {
		return err
	}

	m, err := gomigrate.NewWithSourceInstance("iofs", src, dbURL)
	if err != nil {
		return fmt.Errorf("init migrator: %w", err)
	}
	defer func() {
		srcErr, dbErr := m.Close()
		if closeErr := errors.Join(srcErr, dbErr); closeErr != nil && err == nil {
			err = fmt.Errorf("close migrator: %w", closeErr)
		}
	}()

	// golang-migrate has no context support; GracefulStop lets it finish the
	// current migration and stop before the next one.
	stop := context.AfterFunc(ctx, func() { m.GracefulStop <- true })
	defer stop()

	if err := step(m); err != nil && !errors.Is(err, gomigrate.ErrNoChange) {
		return fmt.Errorf("apply migrations: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("migrations interrupted: %w", err)
	}
	return nil
}

// pgx5URL switches a postgres:// URL to the pgx5:// scheme golang-migrate's pgx v5 driver is registered under.
func pgx5URL(databaseURL string) (string, error) {
	u, err := url.Parse(databaseURL)
	if err != nil {
		// url.Parse errors echo the input, which contains the password.
		return "", errors.New("parse database URL: invalid URL")
	}
	switch u.Scheme {
	case "postgres", "postgresql":
		u.Scheme = "pgx5"
		return u.String(), nil
	default:
		return "", fmt.Errorf("unsupported database URL scheme %q", u.Scheme)
	}
}
