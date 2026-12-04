package course

import (
	"errors"
	"strings"
	"testing"

	"educator/pkg/validation"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name        string
		title       string
		description string
		status      Status
		wantFields  map[string]string
	}{
		{name: "valid", title: "Go", status: StatusPublished},
		{name: "title at limit in multibyte characters", title: strings.Repeat("ж", 200), status: StatusDraft},
		{name: "description at limit", title: "Go", description: strings.Repeat("ж", 5000), status: StatusDraft},
		{name: "everything wrong", title: "", description: strings.Repeat("a", 5001), status: "archived", wantFields: map[string]string{
			"title": "is required", "description": "must be at most 5000 characters", "status": "must be draft or published",
		}},
		{name: "title too long", title: strings.Repeat("ж", 201), status: StatusDraft, wantFields: map[string]string{"title": "must be at most 200 characters"}},
		{name: "missing status", title: "Go", wantFields: map[string]string{"status": "is required"}},
		// PostgreSQL text cannot hold NUL; without this check the insert fails with a 500.
		{name: "NUL in title", title: "Go\x00", status: StatusDraft, wantFields: map[string]string{"title": "must not contain NUL characters"}},
		{name: "NUL in description", title: "Go", description: "a\x00b", status: StatusDraft, wantFields: map[string]string{"description": "must not contain NUL characters"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validate(tt.title, tt.description, tt.status)
			if tt.wantFields == nil {
				if err != nil {
					t.Fatalf("validate() = %v, want nil", err)
				}
				return
			}
			var ve *validation.Error
			if !errors.As(err, &ve) {
				t.Fatalf("validate() = %v, want validation.Error", err)
			}
			if len(ve.Fields) != len(tt.wantFields) {
				t.Fatalf("fields = %v, want %v", ve.Fields, tt.wantFields)
			}
			for k, v := range tt.wantFields {
				if ve.Fields[k] != v {
					t.Errorf("fields[%s] = %q, want %q", k, ve.Fields[k], v)
				}
			}
		})
	}
}

func TestCreateTrimsTitleBeforeValidating(t *testing.T) {
	var ve *validation.Error
	if _, err := NewService(nil).Create(t.Context(), "   ", ""); !errors.As(err, &ve) || ve.Fields["title"] != "is required" {
		t.Errorf("blank title: err = %v, want title is required", err)
	}
}
