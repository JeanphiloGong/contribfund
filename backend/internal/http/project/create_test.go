package projecthttp

import (
	"encoding/json"
	"github.com/JeanphiloGong/contribfund/internal/integration/aevum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/identity"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCreateReplay(t *testing.T) {
	dsn := os.Getenv("CREATE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a fresh cf_create_test database")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var fresh bool
	err = pool.QueryRow(ctx, `SELECT current_database()='cf_create_test'
        AND inet_server_addr() IS NULL AND NOT EXISTS (SELECT FROM users)`).Scan(&fresh)
	if err != nil || !fresh {
		t.Fatalf("expected a fresh local test database: %v", err)
	}

	id := uuid.NewString()
	session, err := identity.NewSession(id, time.Now(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (user_id,gitea_user_id,gitea_login,created_at,updated_at)
          VALUES ($1,17,'jean',now(),now())`, id)
	exec(`INSERT INTO sessions (session_id_hash,user_id,expires_at,last_seen_at,created_at)
          VALUES ($1,$2,$3,now(),now())`, session.Hash, id, session.ExpiresAt)
	founderKey, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	owner := crypto.PubkeyToAddress(founderKey.PublicKey)
	deployKey, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	chain := &aevum.Client{DeployKey: deployKey, Settlement: common.HexToAddress("0xdead")}
	exec(`INSERT INTO wallet_bindings (binding_id,user_id,chain_id,wallet_address,nonce_hash,verified_at,created_at)
          VALUES ($1,$2,44005,$3,repeat('a',64),now(),now())`, uuid.New(), id, owner.Hex())

	h := Handler{Pool: pool, Chain: chain, Origin: "http://localhost:3000"}
	router := chi.NewRouter()
	router.With(identityhttp.RequireAuthenticatedSession(identity.NewStore(pool), time.Now)).
		Post("/api/v1/projects", h.Create)
	post := func(body, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/projects", strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: session.Token})
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", h.Origin)
		req.Header.Set("Idempotency-Key", key)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	signed := func(name string) string {
		a := aevum.Allocation{Cap: "1000", Initial: "300", Incentive: "400", Funding: "200", Unallocated: "100"}
		digest, err := chain.PlanDigest("jean/"+name, name+"@jean", owner, a)
		if err != nil {
			t.Fatal(err)
		}
		sig, err := crypto.Sign(digest, founderKey)
		if err != nil {
			t.Fatal(err)
		}
		sig[64] += 27
		raw, _ := json.Marshal(createInput{Name: name, ChainID: 44005, Allocation: a, Signature: hexutil.Bytes(sig)})
		return string(raw)
	}
	body := signed("Ichigo")
	invalid := strings.Replace(body, "300", "301", 1)
	if res := post(invalid, "attempt-1"); res.Code != 422 || !strings.Contains(res.Body.String(), "INVALID_ALLOCATION") {
		t.Fatal(res.Body.String())
	}
	changed := strings.Replace(strings.Replace(body, "300", "301", 1), "400", "399", 1)
	if res := post(changed, "attempt-1"); res.Code != 422 || !strings.Contains(res.Body.String(), "SIGNATURE_INVALID") {
		t.Fatal(res.Body.String())
	}
	for _, invalid := range []string{"", "CF Lab", "-lab", "lab-", "cf--lab", strings.Repeat("a", 65)} {
		res := post(strings.Replace(body, "Ichigo", invalid, 1), "attempt-1")
		if res.Code != 422 || !strings.Contains(res.Body.String(), "INVALID_PROJECT_INPUT") {
			t.Fatalf("name=%q: %d %s", invalid, res.Code, res.Body)
		}
	}
	if res := post(`{"name":"Ichigo","chainId":44005,"tokenSymbol":"FAKE"}`, "attempt-1"); res.Code != 400 {
		t.Fatalf("unexpected symbol override response: %d %s", res.Code, res.Body)
	}
	start := make(chan struct{})
	replies := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { <-start; replies <- post(body, "attempt-1") }()
	}
	close(start)
	a, b := <-replies, <-replies
	decode := func(res *httptest.ResponseRecorder) string {
		t.Helper()
		var got struct{ ProjectID string }
		if res.Code != 202 || json.Unmarshal(res.Body.Bytes(), &got) != nil || got.ProjectID == "" {
			t.Fatalf("unexpected create response: %d %s", res.Code, res.Body)
		}
		return got.ProjectID
	}
	projectID := decode(a)
	if projectID != decode(b) {
		t.Fatal("same key returned different projects")
	}
	conflict := post(strings.Replace(body, "Ichigo", "cf-other", 1), "attempt-1")
	if conflict.Code != 409 || !strings.Contains(conflict.Body.String(), "IDEMPOTENCY_KEY_REUSED") {
		t.Fatalf("expected conflict: %d %s", conflict.Code, conflict.Body)
	}
	if res := post(changed, "attempt-1"); res.Code != 409 {
		t.Fatal("changed plan was replayed")
	}
	duplicate := post(signed("ichigo"), "attempt-2")
	if duplicate.Code != 409 || !strings.Contains(duplicate.Body.String(), "PROJECT_NAME_TAKEN") {
		t.Fatalf("expected name conflict: %d %s", duplicate.Code, duplicate.Body)
	}
	// Reject only the second insert in this disposable database.
	exec(`ALTER TABLE project_contracts ADD CONSTRAINT test_reject_insert CHECK (false) NOT VALID`)
	failed := post(signed("another"), "attempt-3")
	exec(`ALTER TABLE project_contracts DROP CONSTRAINT test_reject_insert`)
	if failed.Code != 500 {
		t.Fatalf("expected contract insert failure: %d %s", failed.Code, failed.Body)
	}
	var projects, contracts int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM projects),
        (SELECT count(*) FROM project_contracts)`).Scan(&projects, &contracts)
	if err != nil || projects != 1 || contracts != 1 {
		t.Fatalf("projects=%d contracts=%d err=%v", projects, contracts, err)
	}
	router.With(identityhttp.RequireAuthenticatedSession(identity.NewStore(pool), time.Now)).
		Get("/api/v1/projects/{project_id}", h.Detail)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+projectID, nil)
	req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: session.Token})
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	var detail struct {
		Path     string
		Gitea    any
		Contract struct {
			Status, Name, Symbol string
			ContractAddress      *string
		}
	}
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &detail) != nil ||
		detail.Path != "jean/Ichigo" || detail.Gitea != nil || detail.Contract.Status != "pending" ||
		detail.Contract.Name != "jean/Ichigo" || detail.Contract.Symbol != "Ichigo@jean" || detail.Contract.ContractAddress != nil {
		t.Fatalf("unexpected detail: %d %s", res.Code, res.Body)
	}
	t.Log("projects=1 contracts=1 status=pending")
	t.Run("funding access is scoped to the project and investor", func(t *testing.T) {
		investor := uuid.NewString()
		bob, err := identity.NewSession(investor, time.Now(), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO users(user_id,gitea_user_id,gitea_login,created_at,updated_at)
            VALUES ($1,18,'bob',now(),now())`, investor)
		exec(`INSERT INTO sessions(session_id_hash,user_id,expires_at,last_seen_at,created_at)
            VALUES ($1,$2,$3,now(),now())`, bob.Hash, investor, bob.ExpiresAt)
		h.FundingInvestors = projectID + "/" + investor
		auth := router.With(identityhttp.RequireAuthenticatedSession(identity.NewStore(pool), time.Now))
		auth.Get("/api/v1/projects/{project_id}/funding", h.Funding)
		auth.Get("/api/v1/projects/{project_id}/funding/history", h.FundingHistory)
		for _, test := range []struct {
			token, path string
			code        int
			eligible    bool
		}{
			{"", "/funding", 401, false},
			{"", "/funding/history", 401, false},
			{bob.Token, "", 404, false},
			{bob.Token, "/funding", 200, true},
			{bob.Token, "/funding/history", 409, false},
			{session.Token, "/funding", 200, false},
		} {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+projectID+test.path, nil)
			if test.token != "" {
				req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: test.token})
			}
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			var view fundingProject
			if res.Code != test.code || (test.code == 200 && (json.Unmarshal(res.Body.Bytes(), &view) != nil || view.Eligible != test.eligible || view.Status != "pending")) {
				t.Fatalf("%s: %d %s", test.path, res.Code, res.Body)
			}
		}
	})
}
