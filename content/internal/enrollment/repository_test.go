package enrollment_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/enrollment"
	"educator/content/migrations"
	"educator/pkg/events"
	"educator/pkg/testdb"
)

const (
	user  = "11111111-1111-1111-1111-111111111111"
	other = "22222222-2222-2222-2222-222222222222"
)

func newCourse(t *testing.T, db *pgxpool.Pool, status string, deleted bool) string {
	t.Helper()
	var id string
	err := db.QueryRow(context.Background(), `
		INSERT INTO courses (title, status, deleted_at) VALUES ('Go', $1, CASE WHEN $2 THEN now() END) RETURNING id`,
		status, deleted).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// takeEnrolled returns the user.enrolled events in the outbox and empties it.
func takeEnrolled(t *testing.T, db *pgxpool.Pool) []events.UserEnrolled {
	t.Helper()
	rows, err := db.Query(context.Background(), `DELETE FROM outbox RETURNING topic, key, payload`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []events.UserEnrolled
	for rows.Next() {
		var topic, key string
		var payload []byte
		if err := rows.Scan(&topic, &key, &payload); err != nil {
			t.Fatal(err)
		}
		var e events.UserEnrolled
		if err := json.Unmarshal(payload, &e); err != nil {
			t.Fatal(err)
		}
		if topic != "user.enrolled" || key != e.UserID {
			t.Errorf("topic = %q, key = %q; want user.enrolled keyed by the user", topic, key)
		}
		out = append(out, e)
	}
	return out
}

func TestRepository(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := enrollment.NewRepository(db)
	ctx := context.Background()
	course := newCourse(t, db, "published", false)

	t.Run("enroll, then status and check", func(t *testing.T) {
		if e, err := repo.Get(ctx, user, course); err != nil || e != nil {
			t.Fatalf("before: e = %v, err = %v; want not enrolled", e, err)
		}
		created, err := repo.Create(ctx, user, course)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if created.UserID != user || created.CourseID != course || created.EnrolledAt.IsZero() {
			t.Errorf("created = %+v", created)
		}
		got, err := repo.Get(ctx, user, course)
		if err != nil || got == nil || !got.EnrolledAt.Equal(created.EnrolledAt) {
			t.Errorf("Get = %+v, %v; want %+v", got, err, created)
		}
		if ok, err := repo.Exists(ctx, user, course); err != nil || !ok {
			t.Errorf("Exists = %v, %v; want true", ok, err)
		}
		if ok, err := repo.Exists(ctx, other, course); err != nil || ok {
			t.Errorf("Exists(other user) = %v, %v; want false", ok, err)
		}
	})

	t.Run("enrolling emits user.enrolled", func(t *testing.T) {
		got := takeEnrolled(t, db)
		if len(got) != 1 || got[0].UserID != user || got[0].CourseID != course || got[0].EnrolledAt.IsZero() {
			t.Errorf("events = %+v, want one for %s in %s", got, user, course)
		}
	})

	t.Run("duplicate", func(t *testing.T) {
		if _, err := repo.Create(ctx, user, course); !errors.Is(err, enrollment.ErrAlreadyEnrolled) {
			t.Errorf("err = %v, want ErrAlreadyEnrolled", err)
		}
		if got := takeEnrolled(t, db); len(got) != 0 {
			t.Errorf("events = %+v, want none for a rejected enrollment", got)
		}
	})

	t.Run("event IDs are canonical", func(t *testing.T) {
		c := newCourse(t, db, "published", false)
		if _, err := repo.Create(ctx, other, strings.ToUpper(c)); err != nil {
			t.Fatal(err)
		}
		if got := takeEnrolled(t, db); len(got) != 1 || got[0].CourseID != c {
			t.Errorf("events = %+v, want course ID %s", got, c)
		}
	})

	t.Run("concurrent enrolls: exactly one wins", func(t *testing.T) {
		c := newCourse(t, db, "published", false)
		const n = 8
		errs := make(chan error, n)
		var wg sync.WaitGroup
		for range n {
			wg.Go(func() {
				_, err := repo.Create(ctx, other, c)
				errs <- err
			})
		}
		wg.Wait()
		close(errs)
		wins := 0
		for err := range errs {
			switch {
			case err == nil:
				wins++
			case !errors.Is(err, enrollment.ErrAlreadyEnrolled):
				t.Errorf("unexpected err: %v", err)
			}
		}
		if wins != 1 {
			t.Errorf("wins = %d, want 1", wins)
		}
	})

	t.Run("hidden courses", func(t *testing.T) {
		for name, id := range map[string]string{
			"draft":     newCourse(t, db, "draft", false),
			"deleted":   newCourse(t, db, "published", true),
			"unknown":   "00000000-0000-0000-0000-000000000000",
			"malformed": "not-a-uuid",
		} {
			if _, err := repo.Create(ctx, user, id); !errors.Is(err, enrollment.ErrCourseNotFound) {
				t.Errorf("%s: Create err = %v, want ErrCourseNotFound", name, err)
			}
			if _, err := repo.Get(ctx, user, id); !errors.Is(err, enrollment.ErrCourseNotFound) {
				t.Errorf("%s: Get err = %v, want ErrCourseNotFound", name, err)
			}
			if ok, err := repo.Exists(ctx, user, id); err != nil || ok {
				t.Errorf("%s: Exists = %v, %v; want false", name, ok, err)
			}
		}
	})

	t.Run("check ignores later course state", func(t *testing.T) {
		c := newCourse(t, db, "published", false)
		if _, err := repo.Create(ctx, user, c); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `UPDATE courses SET deleted_at = now() WHERE id = $1`, c); err != nil {
			t.Fatal(err)
		}
		if ok, err := repo.Exists(ctx, user, c); err != nil || !ok {
			t.Errorf("Exists = %v, %v; want true (the content endpoint reports the deleted course)", ok, err)
		}
	})

	t.Run("malformed user ID", func(t *testing.T) {
		if _, err := repo.Create(ctx, "u1", course); !errors.Is(err, enrollment.ErrInvalidUser) {
			t.Errorf("Create err = %v, want ErrInvalidUser", err)
		}
		if _, err := repo.Exists(ctx, "u1", course); !errors.Is(err, enrollment.ErrInvalidUser) {
			t.Errorf("Exists err = %v, want ErrInvalidUser", err)
		}
	})
}
