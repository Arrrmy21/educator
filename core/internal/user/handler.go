package user

import (
	"net/http"

	"educator/core/internal/httpx"
)

// Handler serves the user endpoints. They sit behind the gateway's JWT check,
// which sets X-User-ID from the validated token.
type Handler struct {
	svc  *Service
	resp httpx.Responder
}

// NewHandler returns a Handler backed by svc.
func NewHandler(svc *Service, resp httpx.Responder) *Handler {
	return &Handler{svc: svc, resp: resp}
}

// Register adds the user routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /users/me", h.me)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	id := r.Header.Get("X-User-ID")
	if id == "" {
		// Only reachable if a request bypassed the gateway's auth check.
		h.resp.Error(w, r, &httpx.Problem{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "missing or invalid access token"})
		return
	}
	u, err := h.svc.Get(r.Context(), id)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusOK, NewView(u))
}
