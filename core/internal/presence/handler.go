package presence

import (
	"net/http"

	"educator/pkg/httpx"
)

// Handler serves the public online counter.
type Handler struct {
	svc  *Service
	resp httpx.Responder
}

// NewHandler returns a Handler backed by svc.
func NewHandler(svc *Service, resp httpx.Responder) *Handler {
	return &Handler{svc: svc, resp: resp}
}

// Register adds the presence routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /stats/online", h.online)
}

type onlineView struct {
	StudentsOnline int `json:"students_online"`
}

func (h *Handler) online(w http.ResponseWriter, r *http.Request) {
	n, err := h.svc.Online(r.Context())
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusOK, onlineView{StudentsOnline: n})
}
