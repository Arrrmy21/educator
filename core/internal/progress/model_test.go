package progress_test

import (
	"testing"

	"educator/core/internal/progress"
)

func TestCompletion(t *testing.T) {
	lessons := func(statuses ...progress.Status) []progress.LessonProgress {
		out := make([]progress.LessonProgress, len(statuses))
		for i, s := range statuses {
			out[i] = progress.LessonProgress{Status: s}
		}
		return out
	}
	const (
		done    = progress.StatusCompleted
		started = progress.StatusStarted
		none    = progress.StatusNotStarted
	)
	tests := []struct {
		name    string
		lessons []progress.LessonProgress
		want    progress.Completion
	}{
		{"no lessons", nil, progress.Completion{}},
		{"nothing completed", lessons(none, started), progress.Completion{TotalLessons: 2}},
		{"one of three, rounded down", lessons(done, started, none), progress.Completion{TotalLessons: 3, CompletedLessons: 1, Percent: 33}},
		{"two of three", lessons(done, done, started), progress.Completion{TotalLessons: 3, CompletedLessons: 2, Percent: 66}},
		{"all completed", lessons(done, done), progress.Completion{TotalLessons: 2, CompletedLessons: 2, Percent: 100, Completed: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := (progress.CourseProgress{Lessons: tt.lessons}).Completion(); got != tt.want {
				t.Errorf("Completion = %+v, want %+v", got, tt.want)
			}
		})
	}
}
