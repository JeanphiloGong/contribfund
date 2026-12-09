package identityhttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/JeanphiloGong/contribfund/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
)

type fakeGiteaOAuth struct {
	profile identity.GiteaProfile
}

func (f fakeGiteaOAuth) AuthorizationURL(state string) string {
	return "https://gitea.test/oauth/authorize?state=" + url.QueryEscape(state)
}

func (f fakeGiteaOAuth) ExchangeProfile(_ context.Context, code string) (identity.GiteaProfile, error) {
	if code != "valid-code" {
		return identity.GiteaProfile{}, errors.New("unexpected code")
	}
	return f.profile, nil
}

func TestOAuthCallback(t *testing.T) {
	dsn := os.Getenv("V2_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set V2_TEST_DATABASE_URL to a disposable database")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	now := time.Unix(100, 0).UTC()
	handler := NewHandler(
		identity.NewStore(pool),
		fakeGiteaOAuth{profile: identity.GiteaProfile{ID: 17, Login: "jean", FullName: "Jean", AvatarURL: "https://gitea.test/avatar/17"}},
		time.Minute,
		time.Hour,
	)
	handler.Now = func() time.Time { return now }
	router := handler.Routes()

	invalidReturn := httptest.NewRequest(http.MethodGet, "/api/v1/auth/gitea/start?returnTo=//external.test", nil)
	invalidResponse := httptest.NewRecorder()
	router.ServeHTTP(invalidResponse, invalidReturn)
	if invalidResponse.Code != http.StatusBadRequest {
		t.Fatalf("invalid return status = %d, want %d", invalidResponse.Code, http.StatusBadRequest)
	}

	start := httptest.NewRequest(http.MethodGet, "/api/v1/auth/gitea/start?returnTo=/dashboard", nil)
	startResponse := httptest.NewRecorder()
	router.ServeHTTP(startResponse, start)
	if startResponse.Code != http.StatusFound {
		t.Fatalf("start status = %d, want %d", startResponse.Code, http.StatusFound)
	}
	location, err := url.Parse(startResponse.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	rawState := location.Query().Get("state")
	if rawState == "" {
		t.Fatal("start response did not include state")
	}

	callback := httptest.NewRequest(http.MethodGet, "/api/v1/auth/gitea/callback?code=valid-code&state="+url.QueryEscape(rawState), nil)
	callbackResponse := httptest.NewRecorder()
	router.ServeHTTP(callbackResponse, callback)
	if callbackResponse.Code != http.StatusFound || callbackResponse.Header().Get("Location") != "/dashboard" {
		t.Fatalf("callback response = %d %q", callbackResponse.Code, callbackResponse.Header().Get("Location"))
	}
	cookie := callbackResponse.Header().Get("Set-Cookie")
	if !strings.Contains(cookie, "contribfund_session=") || !strings.Contains(cookie, "HttpOnly") {
		t.Fatalf("session cookie = %q", cookie)
	}

	var userCount, sessionCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE gitea_user_id = 17`).Scan(&userCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sessions`).Scan(&sessionCount); err != nil {
		t.Fatal(err)
	}
	if userCount != 1 || sessionCount != 1 {
		t.Fatalf("user count = %d, session count = %d", userCount, sessionCount)
	}

	replay := httptest.NewRequest(http.MethodGet, "/api/v1/auth/gitea/callback?code=valid-code&state="+url.QueryEscape(rawState), nil)
	replayResponse := httptest.NewRecorder()
	router.ServeHTTP(replayResponse, replay)
	if replayResponse.Code != http.StatusBadRequest {
		t.Fatalf("replay status = %d, want %d", replayResponse.Code, http.StatusBadRequest)
	}
	var replaySessions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sessions`).Scan(&replaySessions); err != nil {
		t.Fatal(err)
	}
	if replaySessions != sessionCount {
		t.Fatalf("replay created a session, count = %d", replaySessions)
	}
}
