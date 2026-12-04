package lesson

import (
	"errors"
	"strings"
	"testing"

	"educator/pkg/validation"
)

func TestValidate(t *testing.T) {
	ptr := func(n int) *int { return &n }
	tests := []struct {
		name         string
		title        string
		content      string
		sortOrder    *int
		sortRequired bool
		status       Status
		wantFields   map[string]string
	}{
		{name: "valid create without position", title: "Intro", status: StatusDraft},
		{name: "position bounds", title: "Intro", sortOrder: ptr(1_000_000), status: StatusDraft},
		{name: "content at limit", title: "Intro", content: strings.Repeat("ж", 100_000), sortOrder: ptr(0), sortRequired: true, status: StatusPublished},
		{name: "everything wrong", title: "", content: strings.Repeat("a", 100_001), sortOrder: ptr(-1), status: "archived", wantFields: map[string]string{
			"title": "is required", "content": "must be at most 100000 characters",
			"sort_order": "must be between 0 and 1000000", "status": "must be draft or published",
		}},
		{name: "position required on update", title: "Intro", sortRequired: true, status: StatusDraft, wantFields: map[string]string{"sort_order": "is required"}},
		{name: "NUL in content", title: "Intro", content: "a\x00", status: StatusDraft, wantFields: map[string]string{"content": "must not contain NUL characters"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validate(tt.title, tt.content, tt.sortOrder, tt.sortRequired, tt.status)
			if tt.wantFields == nil {
				if err != nil {
					t.Fatalf("validate() = %v, want nil", err)
				}
				return
			}
			var ve *validation.Error
			if !errors.As(err, &ve) || len(ve.Fields) != len(tt.wantFields) {
				t.Fatalf("validate() = %v, want fields %v", err, tt.wantFields)
			}
			for k, v := range tt.wantFields {
				if ve.Fields[k] != v {
					t.Errorf("fields[%s] = %q, want %q", k, ve.Fields[k], v)
				}
			}
		})
	}
}
