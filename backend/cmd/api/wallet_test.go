package main

import (
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	projecthttp "github.com/JeanphiloGong/contribfund/internal/http/project"
	wallethttp "github.com/JeanphiloGong/contribfund/internal/http/wallet"
	"github.com/JeanphiloGong/contribfund/internal/identity"
	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestWalletBinding(t *testing.T) {
	dsn := os.Getenv("WALLET_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set WALLET_TEST_DATABASE_URL to a disposable database with migrations 000002-000004")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	const origin = "https://contribfund.test"
	handler := identityhttp.NewHandler(identity.NewStore(pool), nil, time.Minute, time.Hour)
	router := apiRoutes(handler, wallethttp.Handler{Pool: pool, Origin: origin}, projecthttp.Handler{Pool: pool})

	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	aliceID, bobID := uuid.NewString(), uuid.NewString()
	defer exec(`DELETE FROM users WHERE user_id IN ($1,$2)`, aliceID, bobID)
	defer exec(`DELETE FROM sessions WHERE user_id IN ($1,$2)`, aliceID, bobID)
	defer exec(`DELETE FROM wallet_nonces WHERE user_id IN ($1,$2)`, aliceID, bobID)
	defer exec(`DELETE FROM wallet_bindings WHERE user_id IN ($1,$2)`, aliceID, bobID)
	login := func(id, name string, giteaID int64) string {
		t.Helper()
		session, err := identity.NewSession(id, time.Now(), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO users (user_id, gitea_user_id, gitea_login, created_at, updated_at)
		      VALUES ($1,$2,$3,now(),now())`, id, giteaID, name)
		exec(`INSERT INTO sessions (session_id_hash, user_id, expires_at, last_seen_at, created_at)
		      VALUES ($1,$2,$3,now(),now())`, session.Hash, id, session.ExpiresAt)
		return session.Token
	}
	alice := login(aliceID, "alice", 501)
	bob := login(bobID, "bob", 502)

	const issue = "/api/v1/wallet-bindings/nonce"
	const verify = "/api/v1/wallet-bindings/verify"
	const me = "/api/v1/me"
	request := func(path, token, site, body string) *httptest.ResponseRecorder {
		method := http.MethodPost
		if path == me {
			method = http.MethodGet
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: token})
		}
		req.Header.Set("Origin", site)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	expectError := func(res *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		var body struct{ Error struct{ Code string } }
		if json.Unmarshal(res.Body.Bytes(), &body) != nil || res.Code != status || body.Error.Code != code {
			t.Fatalf("got %d %q, want %d %q", res.Code, body.Error.Code, status, code)
		}
	}
	checkBinding := func(res *httptest.ResponseRecorder, wantAddress string) {
		t.Helper()
		var profile struct{ WalletBinding json.RawMessage }
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &profile) != nil {
			t.Fatalf("invalid binding response: %d", res.Code)
		}
		if wantAddress == "" {
			if string(profile.WalletBinding) != "null" {
				t.Fatal("expected an unbound profile")
			}
			return
		}
		var binding struct {
			ChainID       int64
			WalletAddress string
			VerifiedAt    time.Time
		}
		if json.Unmarshal(profile.WalletBinding, &binding) != nil || binding.ChainID != 44005 ||
			binding.WalletAddress != wantAddress || binding.VerifiedAt.IsZero() {
			t.Fatal("wrong wallet binding in response")
		}
	}

	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	address := crypto.PubkeyToAddress(key.PublicKey).Hex()
	body := fmt.Sprintf(`{"chainId":44005,"walletAddress":%q}`, strings.ToLower(address))
	for _, path := range []string{issue, verify} {
		expectError(request(path, "", origin, body), 401, "AUTHENTICATION_REQUIRED")
		expectError(request(path, alice, "https://other.test", body), 403, "ORIGIN_DENIED")
		expectError(request(path, alice, origin, body+`{}`), 400, "INVALID_JSON")
		expectError(request(path, alice, origin, body+strings.Repeat(" ", 4096)), 400, "INVALID_JSON")
		expectError(request(path, alice, origin, strings.Replace(body, "44005", "1", 1)), 422, "UNSUPPORTED_CHAIN")
		expectError(request(path, alice, origin, `{"chainId":44005,"walletAddress":"0x0000000000000000000000000000000000000000"}`), 422, "INVALID_WALLET_ADDRESS")
	}
	signedProof := func(token, userID string, signingKey *ecdsa.PrivateKey) string {
		t.Helper()
		walletAddress := crypto.PubkeyToAddress(signingKey.PublicKey).Hex()
		payload := fmt.Sprintf(`{"chainId":44005,"walletAddress":%q}`, strings.ToLower(walletAddress))
		res := request(issue, token, origin, payload)
		var challenge struct {
			Nonce, Message, WalletAddress string
			ChainID                       int64
			ExpiresAt                     time.Time
		}
		if res.Code != http.StatusCreated || json.Unmarshal(res.Body.Bytes(), &challenge) != nil {
			t.Fatalf("invalid challenge response: %d", res.Code)
		}
		expected := fmt.Sprintf("ContribFund wallet binding\nOrigin: %s\nUser: %s\nChain ID: 44005\nWallet: %s\nNonce: %s\nExpires at: %s",
			origin, userID, walletAddress, challenge.Nonce, challenge.ExpiresAt.Format(time.RFC3339))
		if challenge.Message != expected || challenge.ChainID != 44005 || challenge.WalletAddress != walletAddress || len(challenge.Nonce) != 64 {
			t.Fatal("challenge did not bind the session, chain, wallet, nonce and expiry")
		}
		signature, err := crypto.Sign(accounts.TextHash([]byte(challenge.Message)), signingKey)
		if err != nil {
			t.Fatal(err)
		}
		signature[crypto.RecoveryIDOffset] += 27
		return fmt.Sprintf(`{"chainId":44005,"walletAddress":%q,"nonce":%q,"signature":"0x%s"}`,
			walletAddress, challenge.Nonce, hex.EncodeToString(signature))
	}
	proof := signedProof(alice, aliceID, key)
	checkBinding(request(me, alice, origin, ""), "")
	expectError(request(verify, bob, origin, proof), 422, "SIGNATURE_INVALID")
	expectError(request(verify, alice, origin, strings.Replace(proof, `"signature":"0x`, `"signature":"0xff`, 1)), 422, "SIGNATURE_INVALID")

	// Race the same signed proof through two independent requests.
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			<-start
			results <- request(verify, alice, origin, proof)
		}()
	}
	close(start)
	first, second := <-results, <-results
	if second.Code == http.StatusOK {
		first, second = second, first
	}
	checkBinding(first, address)
	expectError(second, 422, "NONCE_ALREADY_USED")
	checkBinding(request(me, alice, origin, ""), address)

	secondKey, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	replacement := signedProof(alice, aliceID, secondKey)
	expectError(request(verify, alice, origin, replacement), 409, "WALLET_ALREADY_BOUND")
	checkBinding(request(me, alice, origin, ""), address)

	// Bob can sign a new challenge with the same test key, but cannot claim Alice's binding.
	other := signedProof(bob, bobID, key)
	expectError(request(verify, bob, origin, other), 409, "WALLET_ALREADY_BOUND")
	checkBinding(request(me, bob, origin, ""), "")
	exec(`UPDATE wallet_nonces SET expires_at=now() WHERE user_id=$1`, bobID)
	expectError(request(verify, bob, origin, other), 422, "NONCE_EXPIRED")
	var total, used int
	err = pool.QueryRow(ctx, `SELECT count(*), count(consumed_at) FROM wallet_nonces WHERE user_id IN ($1,$2)`, aliceID, bobID).Scan(&total, &used)
	if err != nil || total != 3 || used != 1 {
		t.Fatalf("challenges = %d, consumed = %d, error = %v", total, used, err)
	}
}
