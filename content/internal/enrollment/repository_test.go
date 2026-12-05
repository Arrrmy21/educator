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

	t.Run("media checks", func(t *testing.T) {
		const media = "33333333-3333-3333-3333-333333333333"
		visible := newCourse(t, db, "published", false)
		lessonOf := func(courseID, status string, deleted bool) string {
			t.Helper()
			var id string
			err := db.QueryRow(ctx, `
				INSERT INTO lessons (course_id, title, sort_order, status, deleted_at)
				VALUES ($1, 'L', 0, $2, CASE WHEN $3 THEN now() END) RETURNING id`, courseID, status, deleted).Scan(&id)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		attach := func(lessonID, mediaID string) {
			t.Helper()
			if _, err := db.Exec(ctx, `INSERT INTO lesson_media (lesson_id, media_id, sort_order) VALUES ($1, $2, 0)`, lessonID, mediaID); err != nil {
				t.Fatal(err)
			}
		}
		enroll := func(courseID string) {
			t.Helper()
			if _, err := db.Exec(ctx, `INSERT INTO enrollments (user_id, course_id) VALUES ($1, $2)`, user, courseID); err != nil {
				t.Fatal(err)
			}
		}
		attach(lessonOf(visible, "published", false), media)
		enroll(visible)
		// Each hidden case shows its own media item in a course the user is enrolled in.
		hidden := map[string]string{}
		for name, setup := range map[string]struct {
			courseStatus  string
			courseDeleted bool
			lessonStatus  string
			lessonDeleted bool
		}{
			"draft lesson":       {"published", false, "draft", false},
			"deleted lesson":     {"published", false, "published", true},
			"unpublished course": {"draft", false, "published", false},
			"deleted course":     {"published", true, "published", false},
		} {
			c := newCourse(t, db, "published", false)
			l := lessonOf(c, setup.lessonStatus, setup.lessonDeleted)
			enroll(c)
			if _, err := db.Exec(ctx, `UPDATE courses SET status = $2, deleted_at = CASE WHEN $3 THEN now() END WHERE id = $1`,
				c, setup.courseStatus, setup.courseDeleted); err != nil {
				t.Fatal(err)
			}
			var m string
			if err := db.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&m); err != nil {
				t.Fatal(err)
			}
			attach(l, m)
			hidden[name] = c + "|" + m
		}
		notEnrolled := newCourse(t, db, "published", false)
		const otherMedia = "44444444-4444-4444-4444-444444444444"
		attach(lessonOf(notEnrolled, "published", false), otherMedia)

		tests := []struct {
			name                    string
			userID, courseID, media string
			wantStream, wantView    bool
		}{
			{"visible media of the course", user, visible, media, true, true},
			{"other user", other, visible, media, false, false},
			{"media of a course not enrolled in", user, visible, otherMedia, false, false},
			{"course not enrolled in", user, notEnrolled, otherMedia, false, false},
			{"unattached media", user, visible, "55555555-5555-5555-5555-555555555555", false, false},
			{"malformed media", user, visible, "m1", false, false},
			{"malformed course", user, "c1", media, false, true},
		}
		for name, key := range hidden {
			c, m, _ := strings.Cut(key, "|")
			tests = append(tests, struct {
				name                    string
				userID, courseID, media string
				wantStream, wantView    bool
			}{name, user, c, m, false, false})
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if ok, err := repo.ExistsWithMedia(ctx, tt.userID, tt.courseID, tt.media); err != nil || ok != tt.wantStream {
					t.Errorf("ExistsWithMedia = %v, %v; want %v", ok, err, tt.wantStream)
				}
				if ok, err := repo.EnrolledWithMedia(ctx, tt.userID, tt.media); err != nil || ok != tt.wantView {
					t.Errorf("EnrolledWithMedia = %v, %v; want %v", ok, err, tt.wantView)
				}
			})
		}

		// Admin preview: attached to the course in any status, unless deleted.
		inCourse := []struct {
			name     string
			courseID string
			media    string
			want     bool
		}{
			{"published lesson", visible, media, true},
			{"media of another course", visible, otherMedia, false},
			{"unattached media", visible, "55555555-5555-5555-5555-555555555555", false},
			{"malformed media", visible, "m1", false},
			{"malformed course", "c1", media, false},
		}
		for name, key := range hidden {
			c, m, _ := strings.Cut(key, "|")
			want := name == "draft lesson" || name == "unpublished course"
			inCourse = append(inCourse, struct {
				name     string
				courseID string
				media    string
				want     bool
			}{name, c, m, want})
		}
		for _, tt := range inCourse {
			t.Run("in course: "+tt.name, func(t *testing.T) {
				if ok, err := repo.MediaInCourse(ctx, tt.courseID, tt.media); err != nil || ok != tt.want {
					t.Errorf("MediaInCourse = %v, %v; want %v", ok, err, tt.want)
				}
			})
		}
		if _, err := repo.ExistsWithMedia(ctx, "u1", visible, media); !errors.Is(err, enrollment.ErrInvalidUser) {
			t.Errorf("ExistsWithMedia malformed user: err = %v, want ErrInvalidUser", err)
		}
		if _, err := repo.EnrolledWithMedia(ctx, "u1", media); !errors.Is(err, enrollment.ErrInvalidUser) {
			t.Errorf("EnrolledWithMedia malformed user: err = %v, want ErrInvalidUser", err)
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
