package stats

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"educator/pkg/validation"
)

type fakeStore struct {
	totals    []CourseTotals
	lessons   []LessonTotals
	gotIDs    []string
	gotCourse string
}

func (f *fakeStore) Totals(_ context.Context, ids []string) ([]CourseTotals, error) {
	f.gotIDs = ids
	return f.totals, nil
}

func (f *fakeStore) Lessons(_ context.Context, courseID string) ([]LessonTotals, error) {
	f.gotCourse = courseID
	return f.lessons, nil
}

const (
	idA = "aaaaaaaa-0000-0000-0000-000000000000"
	idB = "bbbbbbbb-0000-0000-0000-000000000000"
)

func TestSummaries(t *testing.T) {
	many := make([]string, 101)
	for i := range many {
		many[i] = fmt.Sprintf("%08x-0000-0000-0000-000000000000", i)
	}
	tests := []struct {
		name       string
		ids        []string
		wantIDs    []string
		wantResult []CourseTotals
		wantField  string
	}{
		{
			name:    "order kept, duplicates dropped, IDs normalized, unknown course zero",
			ids:     []string{idB, strings.ToUpper(idA), idB},
			wantIDs: []string{idB, idA},
			wantResult: []CourseTotals{
				{CourseID: idB},
				{CourseID: idA, TotalLessons: 2, Enrolled: 3},
			},
		},
		{name: "none", wantField: "is required"},
		{name: "not a UUID", ids: []string{idA, "x"}, wantField: "must be course UUIDs separated by commas"},
		{name: "too many", ids: many, wantField: "must list at most 100 courses"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{totals: []CourseTotals{{CourseID: idA, TotalLessons: 2, Enrolled: 3}}}
			got, err := NewService(store).Summaries(context.Background(), tt.ids)
			if tt.wantField != "" {
				var ve *validation.Error
				if !errors.As(err, &ve) || ve.Fields["ids"] != tt.wantField {
					t.Fatalf("err = %v, want ids: %q", err, tt.wantField)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(store.gotIDs, tt.wantIDs) {
				t.Errorf("store asked for %v, want %v", store.gotIDs, tt.wantIDs)
			}
			if !reflect.DeepEqual(got, tt.wantResult) {
				t.Errorf("Summaries = %+v, want %+v", got, tt.wantResult)
			}
		})
	}
}

func TestCourse(t *testing.T) {
	store := &fakeStore{
		totals:  []CourseTotals{{CourseID: idA, TotalLessons: 1, Enrolled: 2}},
		lessons: []LessonTotals{{LessonID: "l1", Title: "One", Completed: 1}},
	}
	got, err := NewService(store).Course(context.Background(), strings.ToUpper(idA))
	if err != nil {
		t.Fatal(err)
	}
	want := CourseStats{CourseTotals: store.totals[0], Lessons: store.lessons}
	if !reflect.DeepEqual(got, want) || store.gotCourse != idA {
		t.Errorf("Course = %+v (asked %q), want %+v", got, store.gotCourse, want)
	}

	var ve *validation.Error
	if _, err := NewService(store).Course(context.Background(), "nope"); !errors.As(err, &ve) || ve.Fields["id"] != "must be a UUID" {
		t.Errorf("invalid id: err = %v", err)
	}
}

func TestViews(t *testing.T) {
	tests := []struct {
		name string
		in   CourseTotals
		want SummaryView
	}{
		{
			name: "percent of enrolled, rounded down",
			in:   CourseTotals{CourseID: idA, TotalLessons: 2, Enrolled: 3, NotStarted: 1, InProgress: 1, Completed: 1, CompletedLessons: 3},
			want: SummaryView{
				CourseID: idA, TotalLessons: 2, Enrolled: 3,
				NotStarted: Share{1, 33}, InProgress: Share{1, 33}, Completed: Share{1, 33},
				AverageCompletionPercent: 50,
			},
		},
		{
			name: "nobody enrolled",
			in:   CourseTotals{CourseID: idA, TotalLessons: 2},
			want: SummaryView{CourseID: idA, TotalLessons: 2},
		},
		{
			name: "no lessons",
			in:   CourseTotals{CourseID: idA, Enrolled: 2, NotStarted: 2},
			want: SummaryView{CourseID: idA, Enrolled: 2, NotStarted: Share{2, 100}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NewSummaryView(tt.in); got != tt.want {
				t.Errorf("NewSummaryView = %+v, want %+v", got, tt.want)
			}
		})
	}

	cv := NewCourseView(CourseStats{
		CourseTotals: CourseTotals{CourseID: idA, TotalLessons: 1, Enrolled: 4},
		Lessons:      []LessonTotals{{LessonID: "l1", Title: "One", Started: 1, Completed: 2}},
	})
	if want := (LessonView{LessonID: "l1", Title: "One", Started: Share{1, 25}, Completed: Share{2, 50}}); len(cv.Lessons) != 1 || cv.Lessons[0] != want {
		t.Errorf("lessons = %+v, want [%+v]", cv.Lessons, want)
	}
}
