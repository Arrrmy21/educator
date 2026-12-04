package course

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/snapshot"
	"educator/pkg/events"
	"educator/pkg/kafka"
	"educator/pkg/outbox"
)

// Repository stores courses in PostgreSQL (content_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

const courseColumns = `id, title, description, status, created_at, updated_at`

// Create inserts a draft course and returns it with its generated ID and timestamps.
func (r *Repository) Create(ctx context.Context, title, description string) (Course, error) {
	row := r.db.QueryRow(ctx,
		`INSERT INTO courses (title, description) VALUES ($1, $2) RETURNING `+courseColumns,
		title, description)
	c, err := scanCourse(row)
	if err != nil {
		return Course{}, fmt.Errorf("insert course: %w", err)
	}
	return c, nil
}

// Update replaces the editable fields of an active course and bumps updated_at. If the
// course is published afterwards, a course.published snapshot goes to the outbox in the
// same transaction; the UPDATE's row lock orders it after any concurrent change.
func (r *Repository) Update(ctx context.Context, id, title, description string, status Status) (Course, error) {
	uid, err := parseID(id)
	if err != nil {
		return Course{}, err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Course{}, fmt.Errorf("update course: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	row := tx.QueryRow(ctx,
		`UPDATE courses SET title = $2, description = $3, status = $4, updated_at = now()
		 WHERE id = $1 AND deleted_at IS NULL RETURNING `+courseColumns,
		uid, title, description, status)
	c, err := scanCourse(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Course{}, ErrNotFound
	}
	if err != nil {
		return Course{}, fmt.Errorf("update course: %w", err)
	}
	if err := snapshot.CoursePublished(ctx, tx, c.ID); err != nil {
		return Course{}, fmt.Errorf("update course: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Course{}, fmt.Errorf("update course: %w", err)
	}
	return c, nil
}

// Delete marks an active course as deleted.
func (r *Repository) Delete(ctx context.Context, id string) error {
	uid, err := parseID(id)
	if err != nil {
		return err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("delete course: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Drafts too: Core may still hold a snapshot from before an unpublish.
	var e events.CourseDeleted
	err = tx.QueryRow(ctx, `
		UPDATE courses SET deleted_at = now(), snapshot_version = snapshot_version + 1
		WHERE id = $1 AND deleted_at IS NULL
		RETURNING id, snapshot_version, deleted_at`, uid).Scan(&e.CourseID, &e.Version, &e.DeletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("delete course: %w", err)
	}
	if err := outbox.Add(ctx, tx, kafka.TopicCourseDeleted, e.CourseID, e); err != nil {
		return fmt.Errorf("delete course: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("delete course: %w", err)
	}
	return nil
}

// parseID turns a course ID from a URL into a UUID. A malformed ID cannot name a
// course, so it is ErrNotFound (404) without a database round trip.
func parseID(id string) (pgtype.UUID, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return pgtype.UUID{}, ErrNotFound
	}
	return uid, nil
}

func scanCourse(row pgx.Row) (Course, error) {
	var c Course
	err := row.Scan(&c.ID, &c.Title, &c.Description, &c.Status, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}
