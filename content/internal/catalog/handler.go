package catalog

import (
	"net/http"

	"educator/pkg/httpx"
	"educator/pkg/identity"
	"educator/pkg/page"
)

// Handler serves the student course endpoints.
type Handler struct {
	svc  *Service
	resp httpx.Responder
}

// NewHandler returns a Handler backed by svc.
func NewHandler(svc *Service, resp httpx.Responder) *Handler {
	return &Handler{svc: svc, resp: resp}
}

// Register adds the catalog routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /courses", identity.RequireUser(h.resp, h.list))
	mux.HandleFunc("GET /courses/{id}", identity.RequireUser(h.resp, h.preview))
	mux.HandleFunc("GET /courses/{id}/content", identity.RequireEnrollment(h.resp, h.content))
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
	views := make([]SummaryView, 0, len(items))
	for _, s := range items {
		views = append(views, NewSummaryView(s))
	}
	h.resp.JSON(w, http.StatusOK, page.New(views, next))
}

func (h *Handler) preview(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.Preview(r.Context(), r.PathValue("id"))
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusOK, NewPreviewView(c))
}

func (h *Handler) content(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.Content(r.Context(), r.PathValue("id"))
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusOK, NewContentView(c))
}
