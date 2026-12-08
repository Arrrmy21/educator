// Package apierr maps Core's domain errors to HTTP problems. It is the single place
// where error-to-status decisions are made for this service.
package apierr

import (
	"errors"
	"net/http"

	"educator/core/internal/auth"
	"educator/core/internal/course"
	"educator/core/internal/presence"
	"educator/core/internal/progress"
	"educator/core/internal/user"
	"educator/pkg/httpx"
	"educator/pkg/validation"
)

// Map implements httpx.Mapper.
func Map(err error) (*httpx.Problem, bool) {
	var ve *validation.Error
	switch {
	case errors.As(err, &ve):
		return &httpx.Problem{Status: http.StatusBadRequest, Code: "validation_failed", Message: "request validation failed", Fields: ve.Fields}, true
	case errors.Is(err, user.ErrNotFound):
		return &httpx.Problem{Status: http.StatusNotFound, Code: "user_not_found", Message: "user not found"}, true
	case errors.Is(err, auth.ErrInvalidToken):
		return &httpx.Problem{Status: http.StatusUnauthorized, Code: "invalid_token", Message: "missing or invalid access token"}, true
	case errors.Is(err, user.ErrEmailTaken):
		return &httpx.Problem{Status: http.StatusConflict, Code: "email_taken", Message: "email is already registered"}, true
	case errors.Is(err, auth.ErrInvalidCredentials):
		return &httpx.Problem{Status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "invalid email or password"}, true
	case errors.Is(err, auth.ErrInvalidRefreshToken):
		return &httpx.Problem{Status: http.StatusUnauthorized, Code: "invalid_refresh_token", Message: "refresh token is missing, expired or already used; log in again"}, true
	case errors.Is(err, course.ErrLessonNotFound):
		return &httpx.Problem{Status: http.StatusNotFound, Code: "lesson_not_found", Message: "lesson not found"}, true
	case errors.Is(err, progress.ErrNotEnrolled):
		return &httpx.Problem{Status: http.StatusForbidden, Code: "not_enrolled", Message: "you are not enrolled in this lesson's course"}, true
	case errors.Is(err, progress.ErrInvalidCursor):
		return &httpx.Problem{Status: http.StatusBadRequest, Code: "validation_failed", Message: "request validation failed", Fields: map[string]string{"cursor": "is invalid"}}, true
	case errors.Is(err, auth.ErrStoreUnavailable):
		return &httpx.Problem{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "session service is temporarily unavailable, try again later"}, true
	case errors.Is(err, presence.ErrUnavailable):
		return &httpx.Problem{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "online counter is temporarily unavailable"}, true
	}
	return nil, false
}
