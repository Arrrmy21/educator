package media

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/pkg/events"
	"educator/pkg/kafka"
	"educator/pkg/outbox"
)

// Repository stores media metadata in PostgreSQL (media_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// Create inserts it and returns it with its creation time. In the same transaction it
// queues media.uploaded for an item still to be processed, or media.processed for one
// that is final at once (an image).
func (r *Repository) Create(ctx context.Context, it Item) (Item, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Item{}, fmt.Errorf("insert media item: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	err = tx.QueryRow(ctx,
		`INSERT INTO media_items (id, type, storage_key, content_type, size_bytes, status)
		 VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at`,
		it.ID, it.Type, it.StorageKey, it.ContentType, it.SizeBytes, it.Status).Scan(&it.CreatedAt)
	if err != nil {
		return Item{}, fmt.Errorf("insert media item: %w", err)
	}
	if it.Status == StatusProcessing {
		err = outbox.Add(ctx, tx, kafka.TopicMediaUploaded, it.ID, events.MediaUploaded{MediaID: it.ID})
	} else {
		err = addProcessed(ctx, tx, it.ID, it.Type, it.Status)
	}
	if err != nil {
		return Item{}, fmt.Errorf("insert media item: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Item{}, fmt.Errorf("insert media item: %w", err)
	}
	return it, nil
}

func addProcessed(ctx context.Context, tx outbox.Execer, id string, typ Type, status Status) error {
	return outbox.Add(ctx, tx, kafka.TopicMediaProcessed, id,
		events.MediaProcessed{MediaID: id, Type: string(typ), Status: string(status)})
}

// Get returns the item id, or ErrNotFound (also for a malformed ID).
func (r *Repository) Get(ctx context.Context, id string) (Item, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return Item{}, ErrNotFound
	}
	// The canonical form, not the caller's spelling (uppercase, no dashes): storage keys
	// are built from it.
	it := Item{ID: uid.String()}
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

// FinishProcessing sets status on a processing item, queues media.processed in the same
// transaction, and reports whether the item was processing. The status condition makes
// a late or repeated run unable to overwrite the outcome or send a second event.
func (r *Repository) FinishProcessing(ctx context.Context, id string, status Status) (bool, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("update media item status: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var typ Type
	err = tx.QueryRow(ctx,
		`UPDATE media_items SET status = $2 WHERE id = $1 AND status = 'processing' RETURNING type`, id, status).Scan(&typ)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("update media item status: %w", err)
	}
	if err := addProcessed(ctx, tx, id, typ, status); err != nil {
		return false, fmt.Errorf("update media item status: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("update media item status: %w", err)
	}
	return true, nil
}
