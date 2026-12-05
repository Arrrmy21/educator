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

const (
	pgCheckViolation      = "23514"
	pgForeignKeyViolation = "23503"
	pgUniqueViolation     = "23505"
)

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

	t.Run("lessons", func(t *testing.T) {
		var courseID string
		if err := pool.QueryRow(ctx, `INSERT INTO courses (title) VALUES ('Go') RETURNING id`).Scan(&courseID); err != nil {
			t.Fatal(err)
		}
		var status string
		var deletedAt *string
		err := pool.QueryRow(ctx,
			`INSERT INTO lessons (course_id, title, sort_order) VALUES ($1, 'Intro', 0) RETURNING status, deleted_at::text`,
			courseID).Scan(&status, &deletedAt)
		if err != nil {
			t.Fatalf("insert lesson: %v", err)
		}
		if status != "draft" || deletedAt != nil {
			t.Errorf("defaults: status=%q deleted_at=%v, want draft and NULL", status, deletedAt)
		}

		rejected := []struct{ name, sql, code string }{
			{"unknown course", `INSERT INTO lessons (course_id, title, sort_order) VALUES ('00000000-0000-0000-0000-000000000000', 'x', 0)`, pgForeignKeyViolation},
			{"blank title", `INSERT INTO lessons (course_id, title, sort_order) VALUES ('` + courseID + `', '  ', 0)`, pgCheckViolation},
			{"negative position", `INSERT INTO lessons (course_id, title, sort_order) VALUES ('` + courseID + `', 'x', -1)`, pgCheckViolation},
			{"unknown status", `INSERT INTO lessons (course_id, title, sort_order, status) VALUES ('` + courseID + `', 'x', 0, 'archived')`, pgCheckViolation},
			{"hard-deleting a course with lessons", `DELETE FROM courses WHERE id = '` + courseID + `'`, pgForeignKeyViolation},
		}
		for _, r := range rejected {
			_, err := pool.Exec(ctx, r.sql)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != r.code {
				t.Errorf("%s: err = %v, want SQLSTATE %s", r.name, err, r.code)
			}
		}
	})

	t.Run("enrollments", func(t *testing.T) {
		var courseID string
		if err := pool.QueryRow(ctx, `INSERT INTO courses (title) VALUES ('Go') RETURNING id`).Scan(&courseID); err != nil {
			t.Fatal(err)
		}
		const userID = "11111111-1111-1111-1111-111111111111"
		var enrolledAt *string
		err := pool.QueryRow(ctx,
			`INSERT INTO enrollments (user_id, course_id) VALUES ($1, $2) RETURNING enrolled_at::text`,
			userID, courseID).Scan(&enrolledAt)
		if err != nil || enrolledAt == nil {
			t.Fatalf("insert: enrolled_at = %v, err = %v; want a default timestamp", enrolledAt, err)
		}

		rejected := []struct{ name, sql, code string }{
			{"duplicate", `INSERT INTO enrollments (user_id, course_id) VALUES ('` + userID + `', '` + courseID + `')`, pgUniqueViolation},
			{"unknown course", `INSERT INTO enrollments (user_id, course_id) VALUES ('` + userID + `', '00000000-0000-0000-0000-000000000000')`, pgForeignKeyViolation},
		}
		for _, r := range rejected {
			_, err := pool.Exec(ctx, r.sql)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != r.code {
				t.Errorf("%s: err = %v, want SQLSTATE %s", r.name, err, r.code)
			}
		}
	})

	t.Run("outbox and completions", func(t *testing.T) {
		var eventID string
		var id int64
		err := pool.QueryRow(ctx, `INSERT INTO outbox (topic, key, payload) VALUES ('t', 'k', '{}') RETURNING id, event_id`).Scan(&id, &eventID)
		if err != nil || id == 0 || eventID == "" {
			t.Fatalf("outbox insert: id = %d, event_id = %q, err = %v", id, eventID, err)
		}
		const row = `INSERT INTO lesson_completions (user_id, lesson_id, course_id, completed_at)
			VALUES ('11111111-1111-1111-1111-111111111111', '22222222-2222-2222-2222-222222222222', '33333333-3333-3333-3333-333333333333', now())`
		if _, err := pool.Exec(ctx, row); err != nil {
			t.Fatal(err)
		}
		_, err = pool.Exec(ctx, row)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != pgUniqueViolation {
			t.Errorf("duplicate completion: err = %v, want SQLSTATE %s", err, pgUniqueViolation)
		}
	})

	t.Run("lesson media and media cache", func(t *testing.T) {
		var lessonID string
		err := pool.QueryRow(ctx, `
			WITH c AS (INSERT INTO courses (title) VALUES ('Go') RETURNING id)
			INSERT INTO lessons (course_id, title, sort_order) SELECT id, 'Intro', 0 FROM c RETURNING id`).Scan(&lessonID)
		if err != nil {
			t.Fatal(err)
		}
		const mediaID = "44444444-4444-4444-4444-444444444444"
		if _, err := pool.Exec(ctx, `INSERT INTO lesson_media (lesson_id, media_id, sort_order) VALUES ($1, $2, 0)`, lessonID, mediaID); err != nil {
			t.Fatalf("insert lesson_media: %v", err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO media_cache (media_id, type, status) VALUES ($1, 'video', 'ready')`, mediaID); err != nil {
			t.Fatalf("insert media_cache: %v", err)
		}

		rejected := []struct{ name, sql, code string }{
			{"same media twice", `INSERT INTO lesson_media (lesson_id, media_id, sort_order) VALUES ('` + lessonID + `', '` + mediaID + `', 1)`, pgUniqueViolation},
			{"unknown lesson", `INSERT INTO lesson_media (lesson_id, media_id, sort_order) VALUES ('00000000-0000-0000-0000-000000000000', '` + mediaID + `', 0)`, pgForeignKeyViolation},
			{"negative position", `INSERT INTO lesson_media (lesson_id, media_id, sort_order) VALUES ('` + lessonID + `', '55555555-5555-5555-5555-555555555555', -1)`, pgCheckViolation},
			{"unknown media type", `INSERT INTO media_cache (media_id, type, status) VALUES ('55555555-5555-5555-5555-555555555555', 'audio', 'ready')`, pgCheckViolation},
			{"non-final status", `INSERT INTO media_cache (media_id, type, status) VALUES ('55555555-5555-5555-5555-555555555555', 'video', 'processing')`, pgCheckViolation},
		}
		for _, r := range rejected {
			_, err := pool.Exec(ctx, r.sql)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != r.code {
				t.Errorf("%s: err = %v, want SQLSTATE %s", r.name, err, r.code)
			}
		}
	})

	t.Run("catalog index", func(t *testing.T) {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass('public.courses_catalog_idx') IS NOT NULL`).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if !exists {
			t.Error("courses_catalog_idx missing")
		}
	})

	if err := migrate.Down(ctx, dsn, migrations.FS); err != nil { // reverts every migration, newest first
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
