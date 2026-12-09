package identityhttp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/JeanphiloGong/contribfund/internal/identity"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCurrentUser(t *testing.T) {
	dsn := os.Getenv("V3_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set V3_TEST_DATABASE_URL to a disposable database")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	now := time.Now().UTC().Truncate(time.Second)
	userID := uuid.NewString()
	session, err := identity.NewSession(userID, now.Add(-time.Minute), 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (user_id, gitea_user_id, gitea_login, created_at, updated_at)
          VALUES ($1, 17, 'jean', $2, $2)`, userID, now)
	defer exec(`DELETE FROM users WHERE user_id = $1`, userID)
	defer exec(`DELETE FROM sessions WHERE user_id = $1`, userID)
	defer exec(`DELETE FROM wallet_bindings WHERE user_id = $1`, userID)
	exec(`INSERT INTO sessions (session_id_hash, user_id, expires_at, last_seen_at, created_at)
          VALUES ($1, $2, $3, $4, $4)`,
		session.Hash, userID, session.ExpiresAt, now.Add(-time.Minute))

	handler := NewHandler(identity.NewStore(pool), nil, time.Minute, time.Hour)
	handler.Now = func() time.Time { return now }
	router := handler.Routes()
	request := func(token string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: token})
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("status = %d, want %d, body = %s", res.Code, status, res.Body)
		}
		return res
	}
	readProfile := func(wantAddress string) {
		t.Helper()
		res := request(session.Token, http.StatusOK)
		var response struct {
			User struct {
				ID      string `json:"userId"`
				GiteaID string `json:"giteaUserId"`
			} `json:"user"`
			WalletBinding json.RawMessage `json:"walletBinding"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if response.User.ID != userID || response.User.GiteaID != "17" {
			t.Fatalf("unexpected user: %+v", response.User)
		}
		if wantAddress == "" {
			if string(response.WalletBinding) != "null" {
				t.Fatalf("walletBinding = %s, want null", response.WalletBinding)
			}
			return
		}
		var binding walletBindingResponse
		if err := json.Unmarshal(response.WalletBinding, &binding); err != nil {
			t.Fatal(err)
		}
		if binding.ChainID != 44005 || binding.WalletAddress != wantAddress ||
			binding.VerifiedAt != now.Format(time.RFC3339) {
			t.Fatalf("unexpected binding: %+v", binding)
		}
	}

	request("", http.StatusUnauthorized)
	request("unknown-token", http.StatusUnauthorized)
	readProfile("")

	var lastSeen time.Time
	if err := pool.QueryRow(ctx, `SELECT last_seen_at FROM sessions WHERE session_id_hash = $1`,
		session.Hash).Scan(&lastSeen); err != nil || !lastSeen.Equal(now) {
		t.Fatalf("last_seen_at = %v, error = %v", lastSeen, err)
	}

	exec(`INSERT INTO wallet_bindings
          (binding_id, user_id, chain_id, wallet_address, nonce_hash, verified_at, created_at)
          VALUES ($1, $2, 1, '0x0000000000000000000000000000000000000002', repeat('b', 64), $3, $3)`,
		uuid.NewString(), userID, now)
	readProfile("")

	const address = "0x0000000000000000000000000000000000000001"
	exec(`INSERT INTO wallet_bindings
          (binding_id, user_id, chain_id, wallet_address, nonce_hash, verified_at, created_at)
          VALUES ($1, $2, 44005, $3, repeat('a', 64), $4, $4)`,
		uuid.NewString(), userID, address, now)
	readProfile(address)
	exec(`UPDATE wallet_bindings SET revoked_at = $2 WHERE user_id = $1`, userID, now)
	readProfile("")

	exec(`UPDATE sessions SET expires_at = $2 WHERE session_id_hash = $1`, session.Hash, now)
	res := request(session.Token, http.StatusUnauthorized)
	var failure struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &failure); err != nil ||
		failure.Error.Code != "AUTHENTICATION_REQUIRED" {
		t.Fatalf("unexpected authentication response: %s", res.Body)
	}
	unavailable, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	unavailable.Close()
	router = NewHandler(identity.NewStore(unavailable), nil, time.Minute, time.Hour).Routes()
	request(session.Token, http.StatusInternalServerError)
}
