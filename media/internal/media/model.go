// Package media manages uploaded media files: admins upload videos and images, which
// are stored in MinIO and described by a row in media_items.
package media

import (
	"errors"
	"time"
)

// Type is the kind of media a file holds.
type Type string

const (
	TypeVideo Type = "video"
	TypeImage Type = "image"
)

// Status is where a media item is in its lifecycle.
type Status string

const (
	// StatusProcessing marks a video waiting to be transcoded to HLS.
	StatusProcessing Status = "processing"
	// StatusReady marks an item that can be served.
	StatusReady Status = "ready"
	// StatusFailed marks a video that could not be transcoded.
	StatusFailed Status = "failed"
)

// Item is an uploaded media file.
type Item struct {
	ID          string
	Type        Type
	StorageKey  string
	ContentType string
	SizeBytes   int64
	Status      Status
	CreatedAt   time.Time
}

// View is the JSON form of an item. The storage key stays internal.
type View struct {
	ID          string    `json:"id"`
	Type        Type      `json:"type"`
	Status      Status    `json:"status"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
}

// NewView returns the JSON form of it.
func NewView(it Item) View {
	return View{
		ID:          it.ID,
		Type:        it.Type,
		Status:      it.Status,
		ContentType: it.ContentType,
		SizeBytes:   it.SizeBytes,
		CreatedAt:   it.CreatedAt,
	}
}

// Upload validation errors; apierr maps each to 400 validation_failed on the field "file".
var (
	ErrFileRequired    = errors.New("file is required")
	ErrFileEmpty       = errors.New("file is empty")
	ErrFileTooLarge    = errors.New("file is too large")
	ErrUnsupportedType = errors.New("file type is not supported")
)
