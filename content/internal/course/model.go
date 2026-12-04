// Package course manages courses: admins create, update, publish and soft-delete them.
package course

import (
	"errors"
	"time"
)

// Status is a course's visibility: drafts are hidden from students.
type Status string

const (
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
)

// Course is a course that has not been deleted.
type Course struct {
	ID          string
	Title       string
	Description string
	Status      Status
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// View is the JSON form of a course.
type View struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Status      Status    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// NewView returns the JSON form of c. The conversion stops compiling if the two types
// drift apart, so a new Course field cannot be exposed (or dropped) by accident.
func NewView(c Course) View {
	return View(c)
}

// ErrNotFound is returned for a course that does not exist or was deleted.
var ErrNotFound = errors.New("course not found")
