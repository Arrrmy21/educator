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

// Register adds the enrollment routes to mux. /internal/enrollment-check and
// /internal/media-access are for the gateway only: they are not routable from outside
// (see gateway/nginx.conf).
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /courses/{id}/enroll", identity.RequireUser(h.resp, h.enroll))
	mux.HandleFunc("GET /courses/{id}/enrollment", identity.RequireUser(h.resp, h.status))
	mux.HandleFunc("GET /internal/enrollment-check", h.check)
	mux.HandleFunc("GET /internal/media-access", h.mediaAccess)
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
// With media_id (HLS streaming) the media must also belong to the course; role (from
// the token) lets admins preview videos of lessons students cannot see yet.
func (h *Handler) check(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	userID, courseID, mediaID := q.Get("user_id"), q.Get("course_id"), q.Get("media_id")
	if !h.required(w, r, map[string]string{"user_id": userID, "course_id": courseID}) {
		return
	}
	var (
		ok  bool
		err error
	)
	if q.Has("media_id") {
		ok, err = h.svc.CanStream(r.Context(), userID, q.Get("role"), courseID, mediaID)
	} else {
		ok, err = h.svc.IsEnrolled(r.Context(), userID, courseID)
	}
	h.answerCheck(w, r, ok, err)
}

// mediaAccess answers the gateway's check for a media item's thumbnail, like check.
func (h *Handler) mediaAccess(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	userID, mediaID := q.Get("user_id"), q.Get("media_id")
	if !h.required(w, r, map[string]string{"user_id": userID, "media_id": mediaID}) {
		return
	}
	ok, err := h.svc.CanViewMedia(r.Context(), userID, q.Get("role"), mediaID)
	h.answerCheck(w, r, ok, err)
}

// required writes a 400 naming every empty parameter and reports whether all were set.
func (h *Handler) required(w http.ResponseWriter, r *http.Request, params map[string]string) bool {
	fields := map[string]string{}
	for name, v := range params {
		if v == "" {
			fields[name] = "is required"
		}
	}
	if len(fields) > 0 {
		h.resp.Error(w, r, &validation.Error{Fields: fields})
		return false
	}
	return true
}

func (h *Handler) answerCheck(w http.ResponseWriter, r *http.Request, ok bool, err error) {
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
