// Package lessonmedia links Media Service items to lessons (ADR-0006): admins attach,
// detach and reorder them, and the media.processed consumer keeps each item's final
// type and status. Media knows nothing about lessons; Content owns the links.
package lessonmedia

import (
	"errors"
)

// Type is a media item's kind. Empty until media.processed has arrived.
type Type string

const (
	TypeVideo Type = "video"
	TypeImage Type = "image"
)

// Status is a media item's processing state as Content knows it.
type Status string

const (
	// StatusProcessing means no media.processed event has arrived for the item yet.
	StatusProcessing Status = "processing"
	StatusReady      Status = "ready"
	StatusFailed     Status = "failed"
)

// Media is a media item attached to a lesson.
type Media struct {
	ID     string
	Type   Type
	Status Status
}

var (
	// ErrAlreadyAttached is returned when attaching a media item the lesson already has.
	ErrAlreadyAttached = errors.New("media already attached to the lesson")
	// ErrNotAttached is returned when detaching a media item the lesson does not have.
	ErrNotAttached = errors.New("media not attached to the lesson")
	// ErrListMismatch is returned when a new order does not list exactly the attached items.
	ErrListMismatch = errors.New("media list does not match the attached media")
)

// View is the JSON form of a lesson's media item. Type is null while unknown.
type View struct {
	ID     string `json:"id"`
	Type   *Type  `json:"type"`
	Status Status `json:"status"`
}

// NewView returns the JSON form of m.
func NewView(m Media) View {
	v := View{ID: m.ID, Status: m.Status}
	if m.Type != "" {
		t := m.Type
		v.Type = &t
	}
	return v
}

// NewViews returns the JSON form of items, never nil.
func NewViews(items []Media) []View {
	views := make([]View, 0, len(items))
	for _, m := range items {
		views = append(views, NewView(m))
	}
	return views
}
