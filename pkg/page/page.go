// Package page holds the cursor pagination contract shared by list endpoints: the
// ?cursor=&limit= query parameters and the {"data": [...], "next_cursor": ...} envelope.
// Cursors are opaque here; each service encodes and decodes its own.
package page

import (
	"fmt"
	"net/url"
	"strconv"

	"educator/pkg/validation"
)

const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// Request is a page request whose limit has been validated.
type Request struct {
	Cursor string
	Limit  int
}

// FromQuery reads cursor and limit from q. A missing limit means DefaultLimit; a limit
// that is not an integer between 1 and MaxLimit is a validation.Error.
func FromQuery(q url.Values) (Request, error) {
	req := Request{Cursor: q.Get("cursor"), Limit: DefaultLimit}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > MaxLimit {
			return Request{}, &validation.Error{Fields: map[string]string{
				"limit": fmt.Sprintf("must be an integer between 1 and %d", MaxLimit),
			}}
		}
		req.Limit = n
	}
	return req, nil
}

// Page is the JSON envelope of one page. NextCursor is null on the last page.
type Page[T any] struct {
	Data       []T     `json:"data"`
	NextCursor *string `json:"next_cursor"`
}

// New returns the envelope for items; an empty next means there is no further page.
// Data is never null, so clients can always iterate it.
func New[T any](items []T, next string) Page[T] {
	p := Page[T]{Data: items}
	if p.Data == nil {
		p.Data = []T{}
	}
	if next != "" {
		p.NextCursor = &next
	}
	return p
}
