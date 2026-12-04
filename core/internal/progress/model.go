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

// Completion summarizes a course's progress. It is computed on read from the lessons
// of Core's latest course snapshot, so it follows lessons being added or removed.
type Completion struct {
	TotalLessons     int
	CompletedLessons int
	// Percent is CompletedLessons/TotalLessons, rounded down, so 100 means complete.
	Percent int
	// Completed is true when every lesson is completed; a course without lessons
	// is never complete.
	Completed bool
}

// Completion returns the completion of c.
func (c CourseProgress) Completion() Completion {
	cp := Completion{TotalLessons: len(c.Lessons)}
	for _, l := range c.Lessons {
		if l.Status == StatusCompleted {
			cp.CompletedLessons++
		}
	}
	if cp.TotalLessons > 0 {
		cp.Percent = cp.CompletedLessons * 100 / cp.TotalLessons
		cp.Completed = cp.CompletedLessons == cp.TotalLessons
	}
	return cp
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
	CourseID          string       `json:"course_id"`
	Title             string       `json:"title"`
	EnrolledAt        time.Time    `json:"enrolled_at"`
	TotalLessons      int          `json:"total_lessons"`
	CompletedLessons  int          `json:"completed_lessons"`
	CompletionPercent int          `json:"completion_percent"`
	Completed         bool         `json:"completed"`
	Lessons           []LessonView `json:"lessons"`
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
	cp := c.Completion()
	v := CourseView{
		CourseID: c.CourseID, Title: c.Title, EnrolledAt: c.EnrolledAt,
		TotalLessons: cp.TotalLessons, CompletedLessons: cp.CompletedLessons,
		CompletionPercent: cp.Percent, Completed: cp.Completed,
		Lessons: []LessonView{},
	}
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
