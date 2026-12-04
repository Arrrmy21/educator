package lesson

import (
	"net/http"

	"educator/pkg/httpx"
	"educator/pkg/identity"
)

// Handler serves the lesson endpoints.
type Handler struct {
	svc  *Service
	resp httpx.Responder
}

// NewHandler returns a Handler backed by svc.
func NewHandler(svc *Service, resp httpx.Responder) *Handler {
	return &Handler{svc: svc, resp: resp}
}

// Register adds the lesson routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /courses/{id}/lessons", identity.RequireAdmin(h.resp, h.create))
	mux.HandleFunc("PUT /lessons/{id}", identity.RequireAdmin(h.resp, h.update))
	mux.HandleFunc("DELETE /lessons/{id}", identity.RequireAdmin(h.resp, h.delete))
}

// SortOrder is a pointer so an absent field (append on create, required on update)
// can be told apart from 0.
type createRequest struct {
	Title     string `json:"title"`
	Content   string `json:"content"`
	SortOrder *int   `json:"sort_order"`
}

type updateRequest struct {
	Title     string `json:"title"`
	Content   string `json:"content"`
	SortOrder *int   `json:"sort_order"`
	Status    Status `json:"status"`
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		h.resp.Error(w, r, err)
		return
	}
	l, err := h.svc.Create(r.Context(), r.PathValue("id"), req.Title, req.Content, req.SortOrder)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusCreated, NewView(l))
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var req updateRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		h.resp.Error(w, r, err)
		return
	}
	l, err := h.svc.Update(r.Context(), r.PathValue("id"), req.Title, req.Content, req.SortOrder, req.Status)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusOK, NewView(l))
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		h.resp.Error(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
