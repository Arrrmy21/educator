package media

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores media metadata in PostgreSQL (media_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// Create inserts it and returns it with its creation time.
func (r *Repository) Create(ctx context.Context, it Item) (Item, error) {
	err := r.db.QueryRow(ctx,
		`INSERT INTO media_items (id, type, storage_key, content_type, size_bytes, status)
		 VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at`,
		it.ID, it.Type, it.StorageKey, it.ContentType, it.SizeBytes, it.Status).Scan(&it.CreatedAt)
	if err != nil {
		return Item{}, fmt.Errorf("insert media item: %w", err)
	}
	return it, nil
}

// Get returns the item id, or ErrNotFound (also for a malformed ID).
func (r *Repository) Get(ctx context.Context, id string) (Item, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return Item{}, ErrNotFound
	}
	it := Item{ID: id}
	err := r.db.QueryRow(ctx,
		`SELECT type, storage_key, content_type, size_bytes, status, created_at FROM media_items WHERE id = $1`, uid).
		Scan(&it.Type, &it.StorageKey, &it.ContentType, &it.SizeBytes, &it.Status, &it.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	if err != nil {
		return Item{}, fmt.Errorf("select media item: %w", err)
	}
	return it, nil
}

// FinishProcessing sets status on a processing item and reports whether it was one.
// The status condition makes a late or repeated run unable to overwrite the outcome.
func (r *Repository) FinishProcessing(ctx context.Context, id string, status Status) (bool, error) {
	tag, err := r.db.Exec(ctx,
		`UPDATE media_items SET status = $2 WHERE id = $1 AND status = 'processing'`, id, status)
	if err != nil {
		return false, fmt.Errorf("update media item status: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}
