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

	t.Run("content caches", func(t *testing.T) {
		const (
			userID   = "11111111-1111-1111-1111-111111111111"
			courseID = "22222222-2222-2222-2222-222222222222"
			lessonID = "33333333-3333-3333-3333-333333333333"
		)
		stmts := []string{
			`INSERT INTO enrollments (user_id, course_id, enrolled_at) VALUES ('` + userID + `', '` + courseID + `', now())`,
			`INSERT INTO course_cache (course_id, title, version) VALUES ('` + courseID + `', 'Go', 1)`,
			`INSERT INTO course_cache_lessons (lesson_id, course_id, title, sort_order) VALUES ('` + lessonID + `', '` + courseID + `', 'Intro', 0)`,
		}
		for _, sql := range stmts {
			if _, err := pool.Exec(ctx, sql); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
		}
		_, err := pool.Exec(ctx, stmts[0])
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != pgUniqueViolation {
			t.Errorf("duplicate enrollment: err = %v, want SQLSTATE %s", err, pgUniqueViolation)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM course_cache WHERE course_id = '`+courseID+`'`); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM course_cache_lessons`).Scan(&n); err != nil || n != 0 {
			t.Errorf("lessons after deleting their course = %d, %v; want 0 (cascade)", n, err)
		}
	})

	t.Run("user progress", func(t *testing.T) {
		var userID string
		if err := pool.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ('progress@example.com', 'x') RETURNING id`).Scan(&userID); err != nil {
			t.Fatal(err)
		}
		const lesson, course = "44444444-4444-4444-4444-444444444444", "22222222-2222-2222-2222-222222222222"
		insert := `INSERT INTO user_progress (user_id, lesson_id, course_id, status, completed_at) VALUES ($1, $2, $3, $4, $5)`
		if _, err := pool.Exec(ctx, insert, userID, lesson, course, "started", nil); err != nil {
			t.Fatal(err)
		}
		tests := []struct {
			name, lesson, status string
			completedAt          any
			want                 string
		}{
			{"second row for the lesson", lesson, "started", nil, pgUniqueViolation},
			{"unknown status", "55555555-5555-5555-5555-555555555555", "paused", nil, pgCheckViolation},
			{"completed without time", "55555555-5555-5555-5555-555555555555", "completed", nil, pgCheckViolation},
			{"started with time", "55555555-5555-5555-5555-555555555555", "started", "2026-12-04T12:00:00Z", pgCheckViolation},
		}
		for _, tt := range tests {
			_, err := pool.Exec(ctx, insert, userID, tt.lesson, course, tt.status, tt.completedAt)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != tt.want {
				t.Errorf("%s: err = %v, want SQLSTATE %s", tt.name, err, tt.want)
			}
		}
		if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_progress`).Scan(&n); err != nil || n != 0 {
			t.Errorf("progress after deleting the user = %d, %v; want 0 (cascade)", n, err)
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
