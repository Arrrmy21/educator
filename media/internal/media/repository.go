package media

import (
	"context"
	"fmt"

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
