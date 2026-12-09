package identityhttp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/JeanphiloGong/contribfund/internal/identity"
	"github.com/go-chi/chi/v5"
)

type Handler struct {
	Store      *identity.Store
	Gitea      identity.GiteaOAuthClient
	StateTTL   time.Duration
	SessionTTL time.Duration
	Now        func() time.Time
}

func NewHandler(store *identity.Store, gitea identity.GiteaOAuthClient, stateTTL, sessionTTL time.Duration) *Handler {
	return &Handler{
		Store:      store,
		Gitea:      gitea,
		StateTTL:   stateTTL,
		SessionTTL: sessionTTL,
		Now:        time.Now,
	}
}

func (h *Handler) Routes() chi.Router {
	r := chi.NewRouter()
	r.Get("/api/v1/auth/gitea/start", h.Start)
	r.Get("/api/v1/auth/gitea/callback", h.Callback)
	r.With(RequireAuthenticatedSession(h.Store, h.Now)).Get("/api/v1/me", h.CurrentUser)
	return r
}

func (h *Handler) Start(w http.ResponseWriter, r *http.Request) {
	returnTo := r.URL.Query().Get("returnTo")
	if returnTo == "" {
		returnTo = "/"
	}
	if !strings.HasPrefix(returnTo, "/") || strings.HasPrefix(returnTo, "//") {
		writeIdentityError(w, http.StatusBadRequest, "INVALID_RETURN_TO", "returnTo must be an internal path")
		return
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		writeIdentityError(w, http.StatusInternalServerError, "OAUTH_CONFIGURATION_ERROR", "oauth is unavailable")
		return
	}
	rawState := hex.EncodeToString(raw)
	now := h.Now()
	state, err := identity.NewOAuthState(rawState, returnTo, now, h.StateTTL)
	if err != nil {
		writeIdentityError(w, http.StatusInternalServerError, "OAUTH_CONFIGURATION_ERROR", "oauth is unavailable")
		return
	}
	if err := h.Store.SaveOAuthState(r.Context(), state, now); err != nil {
		writeIdentityError(w, http.StatusInternalServerError, "OAUTH_CONFIGURATION_ERROR", "oauth is unavailable")
		return
	}
	http.Redirect(w, r, h.Gitea.AuthorizationURL(rawState), http.StatusFound)
}

func (h *Handler) Callback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	rawState := r.URL.Query().Get("state")
	if code == "" || rawState == "" {
		writeIdentityError(w, http.StatusBadRequest, "OAUTH_CALLBACK_INVALID", "code and state are required")
		return
	}

	profile, err := h.Gitea.ExchangeProfile(r.Context(), code)
	if err != nil {
		writeIdentityError(w, http.StatusBadGateway, "OAUTH_CALLBACK_INVALID", "gitea authorization failed")
		return
	}
	state, _, session, err := h.Store.CompleteOAuthCallback(r.Context(), rawState, profile, h.Now(), h.SessionTTL)
	if err != nil {
		if errors.Is(err, identity.ErrStateUnavailable) {
			writeIdentityError(w, http.StatusBadRequest, "OAUTH_CALLBACK_INVALID", "state is invalid or expired")
			return
		}
		writeIdentityError(w, http.StatusInternalServerError, "SESSION_PERSIST_FAILED", "session is unavailable")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "contribfund_session",
		Value:    session.Token,
		Path:     "/",
		Expires:  session.ExpiresAt,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, state.ReturnTo, http.StatusFound)
}

func writeAuthenticationRequired(w http.ResponseWriter) {
	writeIdentityError(w, http.StatusUnauthorized, "AUTHENTICATION_REQUIRED", "authentication required")
}

func writeIdentityError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code": code, "message": message, "details": struct{}{},
		},
	})
}
