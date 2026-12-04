// Package httpx holds the JSON request/response helpers shared by all handlers.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"reflect"
)

const maxBodyBytes = 1 << 20

// Problem is an error that is safe to show to API clients.
// It is rendered as {"error": {"code": ..., "message": ..., "fields": ...}}.
type Problem struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (p *Problem) Error() string { return p.Code + ": " + p.Message }

// Mapper translates a domain error into a Problem. It returns false for errors it does not know.
type Mapper func(error) (*Problem, bool)

// Responder writes JSON responses and turns errors into Problems in one place.
type Responder struct {
	mapErr Mapper
	log    *slog.Logger
}

// NewResponder returns a Responder that maps domain errors with mapErr.
func NewResponder(mapErr Mapper, log *slog.Logger) Responder {
	return Responder{mapErr: mapErr, log: log}
}

// JSON writes v as the response body with the given status.
func (Responder) JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Error writes err as a Problem. Unknown errors become a generic 500 and are logged,
// so internal details never reach the client.
func (rs Responder) Error(w http.ResponseWriter, r *http.Request, err error) {
	var p *Problem
	if !errors.As(err, &p) {
		mapped, ok := rs.mapErr(err)
		if !ok {
			rs.log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "error", err)
			mapped = &Problem{Status: http.StatusInternalServerError, Code: "internal", Message: "internal server error"}
		}
		p = mapped
	}
	rs.JSON(w, p.Status, map[string]*Problem{"error": p})
}

// DecodeJSON reads exactly one JSON object from the request body into dst.
// Unknown fields are rejected so client typos fail loudly instead of being ignored.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return &Problem{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "Content-Type must be application/json"}
	}

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return &Problem{Status: http.StatusRequestEntityTooLarge, Code: "body_too_large", Message: "request body is too large"}
		}
		// The default text names Go types (e.g. "Go struct field credentialsRequest.email"); keep only the JSON view.
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return &Problem{Status: http.StatusBadRequest, Code: "invalid_json", Message: fmt.Sprintf("field %q must be a JSON %s, got %s", typeErr.Field, jsonKind(typeErr.Type), typeErr.Value)}
		}
		return &Problem{Status: http.StatusBadRequest, Code: "invalid_json", Message: "request body must be a JSON object with the expected fields: " + err.Error()}
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return &Problem{Status: http.StatusBadRequest, Code: "invalid_json", Message: "request body must contain a single JSON object"}
	}
	return nil
}

func jsonKind(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		return "array"
	default:
		return "object"
	}
}
