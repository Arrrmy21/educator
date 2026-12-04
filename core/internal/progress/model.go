// Package progress tracks students' per-lesson progress. Core owns it; lessons and
// enrollments come from Core's copies of Content data (packages course, enrollment).
package progress

import (
	"errors"
	"time"
)

// Status is a lesson's progress for one user. A lesson without a record is not started.
type Status string

const (
	StatusNotStarted Status = "not_started"
	StatusStarted    Status = "started"
	StatusCompleted  Status = "completed"
)

// Progress is a user's recorded progress on a lesson.
type Progress struct {
	UserID      string
	LessonID    string
	CourseID    string
	Status      Status
	CompletedAt *time.Time
	UpdatedAt   time.Time
}

// View is the JSON form of a progress record.
type View struct {
	LessonID    string     `json:"lesson_id"`
	CourseID    string     `json:"course_id"`
	Status      Status     `json:"status"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// NewView returns the JSON form of p.
func NewView(p Progress) View {
	return View{LessonID: p.LessonID, CourseID: p.CourseID, Status: p.Status, CompletedAt: p.CompletedAt, UpdatedAt: p.UpdatedAt}
}

// CourseProgress is a user's progress in one enrolled course: every published lesson
// Core knows of, in order, with its status.
type CourseProgress struct {
	CourseID   string
	Title      string
	EnrolledAt time.Time
	Lessons    []LessonProgress
}

// LessonProgress is a lesson of a CourseProgress.
type LessonProgress struct {
	LessonID    string
	Title       string
	Status      Status
	CompletedAt *time.Time
}

// CourseView is the JSON form of a CourseProgress.
type CourseView struct {
	CourseID   string       `json:"course_id"`
	Title      string       `json:"title"`
	EnrolledAt time.Time    `json:"enrolled_at"`
	Lessons    []LessonView `json:"lessons"`
}

// LessonView is the JSON form of a LessonProgress.
type LessonView struct {
	LessonID    string     `json:"lesson_id"`
	Title       string     `json:"title"`
	Status      Status     `json:"status"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

// NewCourseView returns the JSON form of c.
func NewCourseView(c CourseProgress) CourseView {
	v := CourseView{CourseID: c.CourseID, Title: c.Title, EnrolledAt: c.EnrolledAt, Lessons: []LessonView{}}
	for _, l := range c.Lessons {
		v.Lessons = append(v.Lessons, LessonView(l))
	}
	return v
}

var (
	// ErrNotEnrolled is returned when the user is not enrolled in the lesson's course.
	ErrNotEnrolled = errors.New("not enrolled")
	// ErrInvalidCursor is returned for a list cursor this service did not issue.
	ErrInvalidCursor = errors.New("invalid cursor")
)
