// Package apierr maps the Media Service's domain errors to HTTP problems. It is the
// single place where error-to-status decisions are made for this service.
package apierr

import (
	"errors"
	"net/http"

	"educator/media/internal/media"
	"educator/pkg/httpx"
)

// Map implements httpx.Mapper.
func Map(err error) (*httpx.Problem, bool) {
	switch {
	case errors.Is(err, media.ErrNotFound):
		return &httpx.Problem{Status: http.StatusNotFound, Code: "media_not_found", Message: "media not found"}, true
	case errors.Is(err, media.ErrNotReady):
		return &httpx.Problem{Status: http.StatusConflict, Code: "media_not_ready", Message: "media is not ready"}, true
	}
	var msg string
	switch {
	case errors.Is(err, media.ErrFileRequired):
		msg = "is required as the first part of the form"
	case errors.Is(err, media.ErrFileEmpty):
		msg = "must not be empty"
	case errors.Is(err, media.ErrFileTooLarge):
		msg = "must be at most 2 GB"
	case errors.Is(err, media.ErrUnsupportedType):
		msg = "must be an MP4 video or a JPEG or PNG image"
	default:
		return nil, false
	}
	return &httpx.Problem{Status: http.StatusBadRequest, Code: "validation_failed", Message: "request validation failed", Fields: map[string]string{"file": msg}}, true
}
