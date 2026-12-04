package auth

import (
	"net/http"
	"time"

	"educator/core/internal/httpx"
)

const (
	refreshCookieName = "refresh_token"
	// The browser sees Core's /auth routes under the gateway's /api/v1 prefix;
	// scoping the cookie there keeps it off every other request.
	refreshCookiePath = "/api/v1/auth"
)

// Handler serves the public auth endpoints.
type Handler struct {
	svc          *Service
	resp         httpx.Responder
	secureCookie bool
}

// NewHandler returns a Handler backed by svc. secureCookie sets the Secure attribute on
// the refresh cookie; disable it only for local tools that drop Secure cookies over http.
func NewHandler(svc *Service, resp httpx.Responder, secureCookie bool) *Handler {
	return &Handler{svc: svc, resp: resp, secureCookie: secureCookie}
}

// Register adds the auth routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/register", h.register)
	mux.HandleFunc("POST /auth/login", h.login)
	mux.HandleFunc("POST /auth/refresh", h.refresh)
	mux.HandleFunc("POST /auth/logout", h.logout)
}

type credentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		h.resp.Error(w, r, err)
		return
	}
	u, err := h.svc.Register(r.Context(), req.Email, req.Password)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.resp.JSON(w, http.StatusCreated, userResponse{ID: u.ID, Email: u.Email, Role: string(u.Role), CreatedAt: u.CreatedAt})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		h.resp.Error(w, r, err)
		return
	}
	sess, err := h.svc.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.writeSession(w, sess)
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	sess, err := h.svc.Refresh(r.Context(), refreshCookie(r))
	if err != nil {
		// Leave the cookie alone, even on 401: the loser of two concurrent refreshes
		// gets 401, and clearing here could delete the cookie the winner just set.
		h.resp.Error(w, r, err)
		return
	}
	h.writeSession(w, sess)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Logout(r.Context(), refreshCookie(r)); err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.clearRefreshCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) writeSession(w http.ResponseWriter, sess Session) {
	if sess.RefreshToken != "" {
		h.setRefreshCookie(w, sess.RefreshToken, int(sess.RefreshTTL.Seconds()))
	} else {
		h.clearRefreshCookie(w)
	}
	w.Header().Set("Cache-Control", "no-store")
	h.resp.JSON(w, http.StatusOK, tokenResponse{
		AccessToken: sess.Access.Token,
		TokenType:   "Bearer",
		ExpiresIn:   int(sess.Access.ExpiresIn.Seconds()),
	})
}

func refreshCookie(r *http.Request) string {
	c, err := r.Cookie(refreshCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func (h *Handler) setRefreshCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Value:    value,
		Path:     refreshCookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.secureCookie,
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *Handler) clearRefreshCookie(w http.ResponseWriter) {
	h.setRefreshCookie(w, "", -1)
}
