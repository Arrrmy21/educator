package lessonmedia

import (
	"net/http"

	"educator/pkg/httpx"
	"educator/pkg/identity"
)

// Handler serves the lesson media endpoints (admin only).
type Handler struct {
	svc  *Service
	resp httpx.Responder
}

// NewHandler returns a Handler backed by svc.
func NewHandler(svc *Service, resp httpx.Responder) *Handler {
	return &Handler{svc: svc, resp: resp}
}

// Register adds the lesson media routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /lessons/{id}/media", identity.RequireAdmin(h.resp, h.attach))
	mux.HandleFunc("PUT /lessons/{id}/media", identity.RequireAdmin(h.resp, h.reorder))
	mux.HandleFunc("DELETE /lessons/{id}/media/{mediaId}", identity.RequireAdmin(h.resp, h.detach))
}

type attachRequest struct {
	MediaID string `json:"media_id"`
}

type reorderRequest struct {
	MediaIDs []string `json:"media_ids"`
}

type listView struct {
	Media []View `json:"media"`
}

func (h *Handler) attach(w http.ResponseWriter, r *http.Request) {
	var req attachRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		h.resp.Error(w, r, err)
		return
	}
	m, err := h.svc.Attach(r.Context(), r.PathValue("id"), req.MediaID)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusCreated, NewView(m))
}

func (h *Handler) reorder(w http.ResponseWriter, r *http.Request) {
	var req reorderRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		h.resp.Error(w, r, err)
		return
	}
	items, err := h.svc.Reorder(r.Context(), r.PathValue("id"), req.MediaIDs)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusOK, listView{Media: NewViews(items)})
}

func (h *Handler) detach(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Detach(r.Context(), r.PathValue("id"), r.PathValue("mediaId")); err != nil {
		h.resp.Error(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
