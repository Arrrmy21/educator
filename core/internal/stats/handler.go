package stats

import (
	"net/http"
	"strings"

	"educator/pkg/httpx"
	"educator/pkg/identity"
)

// Handler serves the admin statistics endpoints.
type Handler struct {
	svc  *Service
	resp httpx.Responder
}

// NewHandler returns a Handler backed by svc.
func NewHandler(svc *Service, resp httpx.Responder) *Handler {
	return &Handler{svc: svc, resp: resp}
}

// Register adds the statistics routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /stats/courses", identity.RequireAdmin(h.resp, h.list))
	mux.HandleFunc("GET /stats/courses/{id}", identity.RequireAdmin(h.resp, h.course))
}

type listView struct {
	Data []SummaryView `json:"data"`
}

// list answers ?ids=<id>,<id>,...: the admin course list asks for the courses it shows,
// which come from Content, so Core does not page through courses of its own.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	var ids []string
	if raw := r.URL.Query().Get("ids"); raw != "" {
		ids = strings.Split(raw, ",")
	}
	totals, err := h.svc.Summaries(r.Context(), ids)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	views := make([]SummaryView, 0, len(totals))
	for _, t := range totals {
		views = append(views, NewSummaryView(t))
	}
	h.resp.JSON(w, http.StatusOK, listView{Data: views})
}

func (h *Handler) course(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Course(r.Context(), r.PathValue("id"))
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusOK, NewCourseView(st))
}
