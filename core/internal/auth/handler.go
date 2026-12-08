package auth

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"educator/core/internal/user"
	"educator/pkg/httpx"
)

const (
	refreshCookieName = "refresh_token"
	// The browser sees Core's /auth routes under the gateway's /api/v1 prefix;
	// scoping the cookie there keeps it off every other request.
	refreshCookiePath = "/api/v1/auth"
	// maxValidationCache bounds how long the gateway may reuse a "token valid" answer
	// (X-Accel-Expires). It is never longer than the token's remaining lifetime.
	maxValidationCache = 60 * time.Second
)

// Handler serves the auth endpoints: the public ones and the gateway-internal /auth/validate.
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
	mux.HandleFunc("GET /auth/validate", h.validate)
}

type credentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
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
	h.resp.JSON(w, http.StatusCreated, user.NewView(u))
}

// validate answers the gateway's auth_request subrequest: 200 with the identity in
// X-User-ID / X-User-Role for a valid Bearer token, 401 otherwise. The gateway copies
// those headers onto the request it forwards to the protected route.
func (h *Handler) validate(w http.ResponseWriter, r *http.Request) {
	raw, ok := bearerToken(r)
	if !ok {
		h.resp.Error(w, r, ErrInvalidToken)
		return
	}
	claims, err := h.svc.ValidateAccessToken(raw)
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	w.Header().Set("X-User-ID", claims.Subject)
	w.Header().Set("X-User-Role", string(claims.Role))
	if secs := cacheSeconds(claims, time.Now()); secs > 0 {
		w.Header().Set("X-Accel-Expires", strconv.Itoa(secs))
	}
	w.WriteHeader(http.StatusOK)
}

// cacheSeconds is how long the gateway may cache this token's validation: at most
// maxValidationCache, and never past the token's expiry, so caching cannot extend a
// token's life. Whole seconds rounded down; 0 means do not cache.
func cacheSeconds(claims *Claims, now time.Time) int {
	if claims.ExpiresAt == nil {
		return 0
	}
	return max(0, int(min(maxValidationCache, claims.ExpiresAt.Sub(now))/time.Second))
}

func bearerToken(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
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
