// Package admin is the admin read side of courses for the web editor (ADR-0006): every
// course that has not been deleted, drafts included, and a course with all its lessons
// and their bodies. Writes stay in the course and lesson packages.
package admin

import (
	"errors"

	"educator/content/internal/course"
	"educator/content/internal/lesson"
	"educator/content/internal/lessonmedia"
)

// Course is a course with all its non-deleted lessons in order.
type Course struct {
	course.Course
	Lessons []Lesson
}

// Lesson is a lesson with all its media items in order, whatever their status.
type Lesson struct {
	lesson.Lesson
	Media []lessonmedia.Media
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
	Lessons []LessonView `json:"lessons"`
}

// LessonView is the JSON form of a lesson with its media.
type LessonView struct {
	lesson.View
	Media []lessonmedia.View `json:"media"`
}

// NewCourseView returns the JSON form of c.
func NewCourseView(c Course) CourseView {
	v := CourseView{View: course.NewView(c.Course), Lessons: []LessonView{}}
	for _, l := range c.Lessons {
		v.Lessons = append(v.Lessons, LessonView{View: lesson.NewView(l.Lesson), Media: lessonmedia.NewViews(l.Media)})
	}
	return v
}
