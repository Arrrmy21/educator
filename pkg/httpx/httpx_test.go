package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var errKnown = errors.New("known domain error")

func testResponder(logs io.Writer) Responder {
	return NewResponder(func(err error) (*Problem, bool) {
		if errors.Is(err, errKnown) {
			return &Problem{Status: http.StatusConflict, Code: "known", Message: "known"}, true
		}
		return nil, false
	}, slog.New(slog.NewTextHandler(logs, nil)))
}

func TestResponderError(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		wantCode  int
		wantBody  string
		wantLog   bool
		forbidden string
	}{
		{
			name:     "problem passes through",
			err:      &Problem{Status: http.StatusBadRequest, Code: "validation_failed", Message: "bad", Fields: map[string]string{"email": "required"}},
			wantCode: http.StatusBadRequest,
			wantBody: `{"error":{"code":"validation_failed","message":"bad","fields":{"email":"required"}}}`,
		},
		{
			name:     "mapped domain error, even when wrapped",
			err:      errors.Join(errors.New("context"), errKnown),
			wantCode: http.StatusConflict,
			wantBody: `{"error":{"code":"known","message":"known"}}`,
		},
		{
			name:      "unknown error hides details",
			err:       errors.New("pq: password=s3cret connection failed"),
			wantCode:  http.StatusInternalServerError,
			wantBody:  `{"error":{"code":"internal","message":"internal server error"}}`,
			wantLog:   true,
			forbidden: "s3cret",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			rec := httptest.NewRecorder()
			testResponder(&logs).Error(rec, httptest.NewRequest(http.MethodGet, "/x", nil), tt.err)

			if rec.Code != tt.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantCode)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			if tt.forbidden != "" && strings.Contains(rec.Body.String(), tt.forbidden) {
				t.Errorf("body leaks %q", tt.forbidden)
			}
			if gotLog := logs.Len() > 0; gotLog != tt.wantLog {
				t.Errorf("logged = %v, want %v", gotLog, tt.wantLog)
			}
		})
	}
}

func TestDecodeJSON(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}
	tests := []struct {
		name        string
		contentType string
		body        string
		wantCode    string
		wantName    string
	}{
		{name: "valid", contentType: "application/json", body: `{"name":"a"}`, wantName: "a"},
		{name: "content type with charset", contentType: "application/json; charset=utf-8", body: `{"name":"a"}`, wantName: "a"},
		{name: "wrong content type", contentType: "text/plain", body: `{"name":"a"}`, wantCode: "unsupported_media_type"},
		{name: "missing content type", body: `{"name":"a"}`, wantCode: "unsupported_media_type"},
		{name: "malformed", contentType: "application/json", body: `{"name":`, wantCode: "invalid_json"},
		{name: "unknown field", contentType: "application/json", body: `{"name":"a","admin":true}`, wantCode: "invalid_json"},
		{name: "two objects", contentType: "application/json", body: `{"name":"a"}{"name":"b"}`, wantCode: "invalid_json"},
		{name: "empty body", contentType: "application/json", body: ``, wantCode: "invalid_json"},
		{name: "too large", contentType: "application/json", body: `{"name":"` + strings.Repeat("x", maxBodyBytes) + `"}`, wantCode: "body_too_large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(tt.body))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			var got payload
			err := DecodeJSON(httptest.NewRecorder(), req, &got)

			if tt.wantCode == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got.Name != tt.wantName {
					t.Errorf("name = %q, want %q", got.Name, tt.wantName)
				}
				return
			}
			var p *Problem
			if !errors.As(err, &p) || p.Code != tt.wantCode {
				t.Fatalf("err = %v, want problem %q", err, tt.wantCode)
			}
		})
	}
}

func TestDecodeJSONTypeMismatchHidesGoTypes(t *testing.T) {
	var dst struct {
		Name string `json:"name"`
	}
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"name": 1}`))
	req.Header.Set("Content-Type", "application/json")

	err := DecodeJSON(httptest.NewRecorder(), req, &dst)
	var p *Problem
	if !errors.As(err, &p) || p.Code != "invalid_json" {
		t.Fatalf("err = %v, want invalid_json problem", err)
	}
	if want := `field "name" must be a JSON string, got number`; p.Message != want {
		t.Errorf("message = %q, want %q", p.Message, want)
	}
}

func TestResponderJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	testResponder(io.Discard).JSON(rec, http.StatusCreated, map[string]string{"id": "1"})

	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want 201", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["id"] != "1" {
		t.Errorf("body = %s, err = %v", rec.Body.String(), err)
	}
}
