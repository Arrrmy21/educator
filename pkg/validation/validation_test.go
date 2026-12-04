package validation_test

import (
	"strings"
	"testing"

	"educator/pkg/validation"
)

func TestText(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		required bool
		want     string
	}{
		{name: "valid", value: "Go", required: true},
		{name: "empty and required", value: "", required: true, want: "is required"},
		{name: "empty and optional", value: "", required: false},
		{name: "at limit in multibyte characters", value: strings.Repeat("ж", 5), required: true},
		{name: "over limit", value: strings.Repeat("a", 6), required: true, want: "must be at most 5 characters"},
		{name: "NUL", value: "a" + string(rune(0)), required: false, want: "must not contain NUL characters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fields := map[string]string{}
			validation.Text(fields, "title", tt.value, tt.required, 5)
			if got := fields["title"]; got != tt.want {
				t.Errorf("message = %q, want %q", got, tt.want)
			}
			if tt.want == "" && len(fields) != 0 {
				t.Errorf("fields = %v, want none", fields)
			}
		})
	}
}
