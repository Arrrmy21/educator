// Package validation holds the error type services return for invalid input. Each
// service's apierr maps it to 400 validation_failed with the per-field messages.
package validation

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Error lists invalid input fields with a message for each. Messages are fragments
// meant to follow the field name, e.g. "is required".
type Error struct {
	Fields map[string]string
}

func (e *Error) Error() string {
	return fmt.Sprintf("validation failed: %v", e.Fields)
}

// Text checks one text field and, if it is invalid, records a message for name in
// fields: empty when required, longer than maxChars characters (runes, not bytes), or
// containing NUL, which PostgreSQL text cannot store. Callers trim values first if
// surrounding whitespace should not count.
func Text(fields map[string]string, name, value string, required bool, maxChars int) {
	switch {
	case value == "":
		if required {
			fields[name] = "is required"
		}
	case utf8.RuneCountInString(value) > maxChars:
		fields[name] = fmt.Sprintf("must be at most %d characters", maxChars)
	case strings.ContainsRune(value, 0):
		fields[name] = "must not contain NUL characters"
	}
}
