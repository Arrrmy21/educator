package events_test

import (
	"testing"

	"educator/pkg/events"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{"valid", `{"id":"e1","type":"user.enrolled","occurred_at":"2026-12-04T12:00:00Z","data":{"user_id":"u1"}}`, false},
		{"not JSON", `nope`, true},
		{"missing id", `{"type":"user.enrolled","data":{}}`, true},
		{"missing type", `{"id":"e1","data":{}}`, true},
		{"missing data", `{"id":"e1","type":"user.enrolled"}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env, err := events.Parse([]byte(tt.value))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Parse err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && (env.ID != "e1" || env.Type != "user.enrolled" || env.OccurredAt.IsZero()) {
				t.Errorf("env = %+v", env)
			}
		})
	}
}

func TestDecode(t *testing.T) {
	env := events.Envelope{Type: "user.enrolled", Data: []byte(`{"user_id":"u1","course_id":"c1","enrolled_at":"2026-12-04T12:00:00Z"}`)}
	got, err := events.Decode[events.UserEnrolled](env)
	if err != nil || got.UserID != "u1" || got.CourseID != "c1" || got.EnrolledAt.IsZero() {
		t.Errorf("Decode = %+v, %v", got, err)
	}
	env.Data = []byte(`{"user_id": 5}`)
	if _, err := events.Decode[events.UserEnrolled](env); err == nil {
		t.Error("Decode of a mistyped payload succeeded")
	}
}
