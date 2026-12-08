// Package stats gives admins enrollment and progress figures per course, computed
// from Core's copies of enrollments and published lessons and its progress records.
package stats

// CourseTotals are the raw counts of one course. Only students count; only
// published lessons count, so a student is complete once they finish all of them.
type CourseTotals struct {
	CourseID     string
	TotalLessons int
	Enrolled     int
	NotStarted   int // no published lesson started or completed
	InProgress   int // some lessons started or completed, not all completed
	Completed    int // every published lesson completed (never for a course without lessons)
	// CompletedLessons is the sum over enrolled students of their completed lessons.
	CompletedLessons int
}

// LessonTotals are the counts of one published lesson among enrolled students.
type LessonTotals struct {
	LessonID  string
	Title     string
	Started   int // started, not yet completed
	Completed int
}

// CourseStats is one course with its per-lesson figures.
type CourseStats struct {
	CourseTotals
	Lessons []LessonTotals
}

// Share is a number of students and its percentage of the enrolled ones, rounded
// down like completion_percent elsewhere, so 100 means all of them.
type Share struct {
	Count   int `json:"count"`
	Percent int `json:"percent"`
}

func share(n, of int) Share {
	if of == 0 {
		return Share{Count: n}
	}
	return Share{Count: n, Percent: n * 100 / of}
}

// SummaryView is a course's figures in the list response.
type SummaryView struct {
	CourseID     string `json:"course_id"`
	TotalLessons int    `json:"total_lessons"`
	Enrolled     int    `json:"enrolled"`
	NotStarted   Share  `json:"not_started"`
	InProgress   Share  `json:"in_progress"`
	Completed    Share  `json:"completed"`
	// AverageCompletionPercent is the mean of the students' completion percentages.
	AverageCompletionPercent int `json:"average_completion_percent"`
}

// NewSummaryView returns the response form of t.
func NewSummaryView(t CourseTotals) SummaryView {
	v := SummaryView{
		CourseID:     t.CourseID,
		TotalLessons: t.TotalLessons,
		Enrolled:     t.Enrolled,
		NotStarted:   share(t.NotStarted, t.Enrolled),
		InProgress:   share(t.InProgress, t.Enrolled),
		Completed:    share(t.Completed, t.Enrolled),
	}
	if possible := t.Enrolled * t.TotalLessons; possible > 0 {
		v.AverageCompletionPercent = t.CompletedLessons * 100 / possible
	}
	return v
}

// LessonView is one lesson in the course response.
type LessonView struct {
	LessonID  string `json:"lesson_id"`
	Title     string `json:"title"`
	Started   Share  `json:"started"`
	Completed Share  `json:"completed"`
}

// CourseView is the response of the per-course endpoint.
type CourseView struct {
	SummaryView
	Lessons []LessonView `json:"lessons"`
}

// NewCourseView returns the response form of s.
func NewCourseView(s CourseStats) CourseView {
	v := CourseView{SummaryView: NewSummaryView(s.CourseTotals), Lessons: make([]LessonView, 0, len(s.Lessons))}
	for _, l := range s.Lessons {
		v.Lessons = append(v.Lessons, LessonView{
			LessonID:  l.LessonID,
			Title:     l.Title,
			Started:   share(l.Started, s.Enrolled),
			Completed: share(l.Completed, s.Enrolled),
		})
	}
	return v
}
