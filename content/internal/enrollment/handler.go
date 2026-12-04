package enrollment

import (
	"errors"
	"net/http"

	"educator/pkg/httpx"
	"educator/pkg/identity"
	"educator/pkg/validation"
)

// Handler serves the enrollment endpoints.
type Handler struct {
	svc  *Service
	resp httpx.Responder
}

// NewHandler returns a Handler backed by svc.
func NewHandler(svc *Service, resp httpx.Responder) *Handler {
	return &Handler{svc: svc, resp: resp}
}

// Register adds the enrollment routes to mux. /internal/enrollment-check is for the
// gateway only: it is not routable from outside (see gateway/nginx.conf).
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /courses/{id}/enroll", identity.RequireUser(h.resp, h.enroll))
	mux.HandleFunc("GET /courses/{id}/enrollment", identity.RequireUser(h.resp, h.status))
	mux.HandleFunc("GET /internal/enrollment-check", h.check)
}

func (h *Handler) enroll(w http.ResponseWriter, r *http.Request) {
	caller, _ := identity.FromContext(r.Context())
	e, err := h.svc.Enroll(r.Context(), caller.UserID, r.PathValue("id"))
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusCreated, NewView(e))
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	caller, _ := identity.FromContext(r.Context())
	courseID := r.PathValue("id")
	e, err := h.svc.Status(r.Context(), caller.UserID, courseID)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusOK, NewStatusView(courseID, e))
}

// check answers the gateway's auth_request subrequest: 204 lets the request through,
// 403 is passed on to the client, and anything else makes the gateway fail closed.
func (h *Handler) check(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	userID, courseID := q.Get("user_id"), q.Get("course_id")
	fields := map[string]string{}
	if userID == "" {
		fields["user_id"] = "is required"
	}
	if courseID == "" {
		fields["course_id"] = "is required"
	}
	if len(fields) > 0 {
		h.resp.Error(w, r, &validation.Error{Fields: fields})
		return
	}
	ok, err := h.svc.IsEnrolled(r.Context(), userID, courseID)
	if errors.Is(err, ErrInvalidUser) {
		// Elsewhere this is a 401, which the gateway would pass on as "log in again".
		err = &validation.Error{Fields: map[string]string{"user_id": "is invalid"}}
	}
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	if !ok {
		h.resp.Error(w, r, identity.ErrNotEnrolled)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
