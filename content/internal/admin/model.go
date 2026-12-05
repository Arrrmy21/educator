// Package admin is the admin read side of courses for the web editor (ADR-0006): every
// course that has not been deleted, drafts included, and a course with all its lessons
// and their bodies. Writes stay in the course and lesson packages.
package admin

import (
	"errors"

	"educator/content/internal/course"
	"educator/content/internal/lesson"
)

// Course is a course with all its non-deleted lessons in order.
type Course struct {
	course.Course
	Lessons []lesson.Lesson
}

var (
	// ErrNotFound is returned for a course that does not exist or was deleted.
	ErrNotFound = errors.New("course not found")
	// ErrInvalidCursor is returned for a list cursor this service did not issue.
	ErrInvalidCursor = errors.New("invalid cursor")
)

// CourseView is the JSON form of a course with its lessons.
type CourseView struct {
	course.View
	Lessons []lesson.View `json:"lessons"`
}

// NewCourseView returns the JSON form of c.
func NewCourseView(c Course) CourseView {
	v := CourseView{View: course.NewView(c.Course), Lessons: []lesson.View{}}
	for _, l := range c.Lessons {
		v.Lessons = append(v.Lessons, lesson.NewView(l))
	}
	return v
}
