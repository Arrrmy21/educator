// Package keyset encodes the cursors of course lists paged by the (created_at, id) keyset.
package keyset

import (
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// Encode returns the cursor that follows the course created at createdAt with the given
// id: the base64url form of "<created_at RFC 3339>|<id>". It carries no secret: forging
// one only skips around a list the caller may read anyway.
func Encode(createdAt time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(createdAt.UTC().Format(time.RFC3339Nano) + "|" + id))
}

// Decode parses a cursor made by Encode.
func Decode(cursor string) (time.Time, pgtype.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, pgtype.UUID{}, err
	}
	ts, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return time.Time{}, pgtype.UUID{}, fmt.Errorf("cursor %q has no separator", raw)
	}
	createdAt, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return time.Time{}, pgtype.UUID{}, err
	}
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return time.Time{}, pgtype.UUID{}, err
	}
	return createdAt, uid, nil
}
