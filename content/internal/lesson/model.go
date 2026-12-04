// Package lesson manages the lessons of a course: admins add, update, publish and
// soft-delete them. Lessons of a deleted course behave as if they did not exist.
package lesson

import (
	"errors"
	"time"
)

// Status is a lesson's visibility: drafts are hidden from students.
type Status string

const (
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
)

// Lesson is a lesson of an active course that has not been deleted.
type Lesson struct {
	ID        string
	CourseID  string
	Title     string
	Content   string
	SortOrder int
	Status    Status
	CreatedAt time.Time
	UpdatedAt time.Time
}

// View is the JSON form of a lesson.
type View struct {
	ID        string    `json:"id"`
	CourseID  string    `json:"course_id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	SortOrder int       `json:"sort_order"`
	Status    Status    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// NewView returns the JSON form of l. The conversion stops compiling if the two types
// drift apart, so a new Lesson field cannot be exposed (or dropped) by accident.
func NewView(l Lesson) View {
	return View(l)
}

var (
	// ErrNotFound is returned for a lesson that does not exist, was deleted, or belongs
	// to a deleted course.
	ErrNotFound = errors.New("lesson not found")
	// ErrCourseNotFound is returned when adding a lesson to a missing or deleted course.
	ErrCourseNotFound = errors.New("course not found")
)
