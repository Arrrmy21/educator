// Package apierr maps the Content Service's domain errors to HTTP problems. It is the
// single place where error-to-status decisions are made for this service.
package apierr

import (
	"errors"
	"net/http"

	"educator/content/internal/admin"
	"educator/content/internal/catalog"
	"educator/content/internal/course"
	"educator/content/internal/enrollment"
	"educator/content/internal/lesson"
	"educator/content/internal/lessonmedia"
	"educator/pkg/httpx"
	"educator/pkg/validation"
)

// Map implements httpx.Mapper.
func Map(err error) (*httpx.Problem, bool) {
	var ve *validation.Error
	switch {
	case errors.As(err, &ve):
		return &httpx.Problem{Status: http.StatusBadRequest, Code: "validation_failed", Message: "request validation failed", Fields: ve.Fields}, true
	case errors.Is(err, catalog.ErrInvalidCursor), errors.Is(err, admin.ErrInvalidCursor):
		return &httpx.Problem{Status: http.StatusBadRequest, Code: "validation_failed", Message: "request validation failed", Fields: map[string]string{"cursor": "is invalid"}}, true
	case errors.Is(err, course.ErrNotFound), errors.Is(err, lesson.ErrCourseNotFound), errors.Is(err, catalog.ErrNotFound),
		errors.Is(err, enrollment.ErrCourseNotFound), errors.Is(err, admin.ErrNotFound):
		return &httpx.Problem{Status: http.StatusNotFound, Code: "course_not_found", Message: "course not found"}, true
	case errors.Is(err, enrollment.ErrAlreadyEnrolled):
		return &httpx.Problem{Status: http.StatusConflict, Code: "already_enrolled", Message: "already enrolled in this course"}, true
	case errors.Is(err, enrollment.ErrInvalidUser):
		return &httpx.Problem{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "missing or invalid user identity"}, true
	case errors.Is(err, lesson.ErrNotFound):
		return &httpx.Problem{Status: http.StatusNotFound, Code: "lesson_not_found", Message: "lesson not found"}, true
	case errors.Is(err, lessonmedia.ErrAlreadyAttached):
		return &httpx.Problem{Status: http.StatusConflict, Code: "media_already_attached", Message: "the media is already attached to this lesson"}, true
	case errors.Is(err, lessonmedia.ErrNotAttached):
		return &httpx.Problem{Status: http.StatusNotFound, Code: "media_not_attached", Message: "the media is not attached to this lesson"}, true
	case errors.Is(err, lessonmedia.ErrListMismatch):
		return &httpx.Problem{Status: http.StatusConflict, Code: "media_list_mismatch", Message: "media_ids must list each media item attached to the lesson exactly once"}, true
	}
	return nil, false
}
