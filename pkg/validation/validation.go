// Package validation holds the error type services return for invalid input. Each
// service's apierr maps it to 400 validation_failed with the per-field messages.
package validation

import "fmt"

// Error lists invalid input fields with a message for each. Messages are fragments
// meant to follow the field name, e.g. "is required".
type Error struct {
	Fields map[string]string
}

func (e *Error) Error() string {
	return fmt.Sprintf("validation failed: %v", e.Fields)
}
