// Package identity reads the caller's identity from the headers the gateway sets after
// validating the access token (X-User-ID, X-User-Role) and, on enrollment-restricted
// routes, checking enrollment (X-Enrollment-Verified). Services trust these headers
// only because the gateway always overwrites or clears them; see AGENTS.md.
package identity

import (
	"context"
	"net/http"

	"educator/pkg/httpx"
)

// RoleAdmin is the role allowed to manage content.
const RoleAdmin = "admin"

// Identity is the authenticated caller.
type Identity struct {
	UserID string
	Role   string
}

type ctxKey struct{}

// FromContext returns the identity stored by RequireUser or RequireAdmin.
func FromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(ctxKey{}).(Identity)
	return id, ok
}

func fromRequest(r *http.Request) (Identity, bool) {
	id := Identity{UserID: r.Header.Get("X-User-ID"), Role: r.Header.Get("X-User-Role")}
	return id, id.UserID != ""
}

var (
	errUnauthenticated = &httpx.Problem{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "missing or invalid access token"}
	errForbidden       = &httpx.Problem{Status: http.StatusForbidden, Code: "forbidden", Message: "this action requires the admin role"}
)

// ErrNotEnrolled is the 403 for enrolled-only content, shared with the internal
// enrollment check so both report the condition the same way.
var ErrNotEnrolled = &httpx.Problem{Status: http.StatusForbidden, Code: "not_enrolled", Message: "this content requires enrollment in the course"}

// RequireUser rejects requests without a user (401) and stores the identity in the
// request context. Without the gateway's check this only happens on misrouted requests.
func RequireUser(resp httpx.Responder, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := fromRequest(r)
		if !ok {
			resp.Error(w, r, errUnauthenticated)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, id)))
	}
}

// RequireAdmin is RequireUser plus a 403 for any role other than admin.
func RequireAdmin(resp httpx.Responder, next http.HandlerFunc) http.HandlerFunc {
	return RequireUser(resp, func(w http.ResponseWriter, r *http.Request) {
		if id, _ := FromContext(r.Context()); id.Role != RoleAdmin {
			resp.Error(w, r, errForbidden)
			return
		}
		next(w, r)
	})
}

// RequireEnrollment is RequireUser plus a 403 unless the gateway verified that the caller
// is enrolled in the course named by the request path (X-Enrollment-Verified: true).
// Admins get no bypass: they see what students see.
func RequireEnrollment(resp httpx.Responder, next http.HandlerFunc) http.HandlerFunc {
	return RequireUser(resp, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Enrollment-Verified") != "true" {
			resp.Error(w, r, ErrNotEnrolled)
			return
		}
		next(w, r)
	})
}
