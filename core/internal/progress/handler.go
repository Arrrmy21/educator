package progress

import (
	"net/http"

	"educator/pkg/httpx"
	"educator/pkg/identity"
	"educator/pkg/page"
)

// Handler serves the progress endpoints.
type Handler struct {
	svc  *Service
	resp httpx.Responder
}

// NewHandler returns a Handler backed by svc.
func NewHandler(svc *Service, resp httpx.Responder) *Handler {
	return &Handler{svc: svc, resp: resp}
}

// Register adds the progress routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /progress", identity.RequireUser(h.resp, h.record))
	mux.HandleFunc("GET /users/me/progress", identity.RequireUser(h.resp, h.list))
	mux.HandleFunc("GET /users/me/progress/{courseId}", identity.RequireUser(h.resp, h.course))
}

type recordRequest struct {
	LessonID string `json:"lesson_id"`
	Status   Status `json:"status"`
}

func (h *Handler) record(w http.ResponseWriter, r *http.Request) {
	var req recordRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		h.resp.Error(w, r, err)
		return
	}
	caller, _ := identity.FromContext(r.Context())
	p, err := h.svc.Record(r.Context(), caller.UserID, req.LessonID, req.Status)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusOK, NewView(p))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	req, err := page.FromQuery(r.URL.Query())
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	caller, _ := identity.FromContext(r.Context())
	items, next, err := h.svc.List(r.Context(), caller.UserID, req)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	views := make([]CourseView, 0, len(items))
	for _, c := range items {
		views = append(views, NewCourseView(c))
	}
	h.resp.JSON(w, http.StatusOK, page.New(views, next))
}

func (h *Handler) course(w http.ResponseWriter, r *http.Request) {
	caller, _ := identity.FromContext(r.Context())
	c, err := h.svc.Course(r.Context(), caller.UserID, r.PathValue("courseId"))
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusOK, NewCourseView(c))
}
