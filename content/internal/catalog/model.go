// Package catalog is the student-facing read side of courses: the list of published
// courses, a course preview, and the full content for enrolled students. Draft and
// deleted courses and lessons do not exist here, for admins as well.
package catalog

import (
	"errors"
	"time"

	"educator/content/internal/lessonmedia"
)

// Summary is a published course as it appears in the course list.
type Summary struct {
	ID          string
	Title       string
	Description string
	CreatedAt   time.Time
}

// Course is a published course with its published lessons in order.
type Course struct {
	ID          string
	Title       string
	Description string
	Lessons     []Lesson
}

// Lesson is a published lesson. Content and Media are empty when the course was loaded
// for a preview. Media holds only ready items.
type Lesson struct {
	ID        string
	Title     string
	Content   string
	SortOrder int
	Media     []lessonmedia.Media
}

var (
	// ErrNotFound is returned for a course that does not exist, is a draft, or was deleted.
	ErrNotFound = errors.New("course not found")
	// ErrInvalidCursor is returned for a list cursor this service did not issue.
	ErrInvalidCursor = errors.New("invalid cursor")
)

// SummaryView is the JSON form of a course in the list.
type SummaryView struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// NewSummaryView returns the JSON form of s.
func NewSummaryView(s Summary) SummaryView {
	return SummaryView{ID: s.ID, Title: s.Title, Description: s.Description}
}

// PreviewView is the JSON form of a course preview: lesson titles, no lesson bodies.
type PreviewView struct {
	ID          string              `json:"id"`
	Title       string              `json:"title"`
	Description string              `json:"description"`
	LessonCount int                 `json:"lesson_count"`
	Lessons     []LessonPreviewView `json:"lessons"`
}

// LessonPreviewView is the JSON form of a lesson in a preview.
type LessonPreviewView struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	SortOrder int    `json:"sort_order"`
}

// NewPreviewView returns the preview JSON form of c.
func NewPreviewView(c Course) PreviewView {
	v := PreviewView{ID: c.ID, Title: c.Title, Description: c.Description, LessonCount: len(c.Lessons), Lessons: []LessonPreviewView{}}
	for _, l := range c.Lessons {
		v.Lessons = append(v.Lessons, LessonPreviewView{ID: l.ID, Title: l.Title, SortOrder: l.SortOrder})
	}
	return v
}

// ContentView is the JSON form of a course's full content.
type ContentView struct {
	ID          string       `json:"id"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Lessons     []LessonView `json:"lessons"`
}

// LessonView is the JSON form of a lesson with its body and ready media.
type LessonView struct {
	ID        string             `json:"id"`
	Title     string             `json:"title"`
	Content   string             `json:"content"`
	SortOrder int                `json:"sort_order"`
	Media     []lessonmedia.View `json:"media"`
}

// NewContentView returns the full-content JSON form of c.
func NewContentView(c Course) ContentView {
	v := ContentView{ID: c.ID, Title: c.Title, Description: c.Description, Lessons: []LessonView{}}
	for _, l := range c.Lessons {
		v.Lessons = append(v.Lessons, LessonView{
			ID: l.ID, Title: l.Title, Content: l.Content, SortOrder: l.SortOrder, Media: lessonmedia.NewViews(l.Media),
		})
	}
	return v
}
