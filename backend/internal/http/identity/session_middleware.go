package identityhttp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/JeanphiloGong/contribfund/internal/identity"
)

type authenticatedUserContextKey struct{}

func RequireAuthenticatedSession(store *identity.Store, now func() time.Time) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			cookie, err := r.Cookie("contribfund_session")
			if err != nil || cookie.Value == "" {
				writeAuthenticationRequired(w)
				return
			}
			user, err := store.LoadAuthenticatedUser(r.Context(), cookie.Value, now())
			if errors.Is(err, identity.ErrSessionUnavailable) {
				writeAuthenticationRequired(w)
				return
			}
			if err != nil {
				writeIdentityError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "current user unavailable")
				return
			}
			ctx := context.WithValue(r.Context(), authenticatedUserContextKey{}, user)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func AuthenticatedUserFromContext(ctx context.Context) (identity.AuthenticatedUser, bool) {
	user, ok := ctx.Value(authenticatedUserContextKey{}).(identity.AuthenticatedUser)
	return user, ok
}
