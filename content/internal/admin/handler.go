package admin

import (
	"net/http"

	"educator/content/internal/course"
	"educator/pkg/httpx"
	"educator/pkg/identity"
	"educator/pkg/page"
)

// Handler serves the admin read endpoints.
type Handler struct {
	svc  *Service
	resp httpx.Responder
}

// NewHandler returns a Handler backed by svc.
func NewHandler(svc *Service, resp httpx.Responder) *Handler {
	return &Handler{svc: svc, resp: resp}
}

// Register adds the admin read routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/courses", identity.RequireAdmin(h.resp, h.list))
	mux.HandleFunc("GET /admin/courses/{id}", identity.RequireAdmin(h.resp, h.get))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	req, err := page.FromQuery(r.URL.Query())
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	items, next, err := h.svc.List(r.Context(), req)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	views := make([]course.View, 0, len(items))
	for _, c := range items {
		views = append(views, course.NewView(c))
	}
	h.resp.JSON(w, http.StatusOK, page.New(views, next))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusOK, NewCourseView(c))
}
