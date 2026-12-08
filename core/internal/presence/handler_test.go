package presence_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"educator/core/internal/apierr"
	"educator/core/internal/presence"
	"educator/pkg/httpx"
)

type countStore struct {
	n   int
	err error
}

func (s countStore) Touch(context.Context, string, time.Time) error { return nil }
func (s countStore) Count(context.Context, time.Time) (int, error)  { return s.n, s.err }

func TestOnlineEndpoint(t *testing.T) {
	tests := []struct {
		name       string
		store      countStore
		wantStatus int
		wantBody   map[string]any
	}{
		{
			name:       "count",
			store:      countStore{n: 7},
			wantStatus: http.StatusOK,
			wantBody:   map[string]any{"students_online": float64(7)},
		},
		{
			name:       "store down",
			store:      countStore{err: presence.ErrUnavailable},
			wantStatus: http.StatusServiceUnavailable,
			wantBody: map[string]any{"error": map[string]any{
				"code": "unavailable", "message": "online counter is temporarily unavailable",
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := slog.New(slog.NewTextHandler(io.Discard, nil))
			svc, err := presence.NewService(tt.store,
				presence.Options{Window: 5 * time.Minute, TouchInterval: time.Minute, CountTTL: 10 * time.Second, QueueSize: 1}, log)
			if err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			presence.NewHandler(svc, httpx.NewResponder(apierr.Map, log)).Register(mux)

			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats/online", nil))

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			var body map[string]any
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(body)
			want, _ := json.Marshal(tt.wantBody)
			if string(got) != string(want) {
				t.Errorf("body = %s, want %s", got, want)
			}
		})
	}
}
