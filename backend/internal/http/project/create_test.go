package projecthttp

import (
	"encoding/json"
	"github.com/JeanphiloGong/contribfund/internal/integration/aevum"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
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
	body := signed("CF-Lab")
	invalid := strings.Replace(body, "300", "301", 1)
	if res := post(invalid, "attempt-1"); res.Code != 422 || !strings.Contains(res.Body.String(), "INVALID_ALLOCATION") {
		t.Fatal(res.Body.String())
	}
	changed := strings.Replace(strings.Replace(body, "300", "301", 1), "400", "399", 1)
	if res := post(changed, "attempt-1"); res.Code != 422 || !strings.Contains(res.Body.String(), "SIGNATURE_INVALID") {
		t.Fatal(res.Body.String())
	}
	for _, invalid := range []string{"", "CF Lab", "-lab", "lab-", "cf--lab", strings.Repeat("a", 65)} {
		res := post(strings.Replace(body, "CF-Lab", invalid, 1), "attempt-1")
		if res.Code != 422 || !strings.Contains(res.Body.String(), "INVALID_PROJECT_INPUT") {
			t.Fatalf("name=%q: %d %s", invalid, res.Code, res.Body)
		}
	}
	if res := post(`{"name":"CF-Lab","chainId":44005,"tokenSymbol":"FAKE"}`, "attempt-1"); res.Code != 400 {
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
	conflict := post(strings.Replace(body, "CF-Lab", "cf-other", 1), "attempt-1")
	if conflict.Code != 409 || !strings.Contains(conflict.Body.String(), "IDEMPOTENCY_KEY_REUSED") {
		t.Fatalf("expected conflict: %d %s", conflict.Code, conflict.Body)
	}
	if res := post(changed, "attempt-1"); res.Code != 409 {
		t.Fatal("changed plan was replayed")
	}
	duplicate := post(signed("cf-lab"), "attempt-2")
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
		detail.Path != "jean/CF-Lab" || detail.Gitea != nil || detail.Contract.Status != "pending" ||
		detail.Contract.Name != "jean/CF-Lab" || detail.Contract.Symbol != "CF-Lab@jean" || detail.Contract.ContractAddress != nil {
		t.Fatalf("unexpected detail: %d %s", res.Code, res.Body)
	}
	t.Log("projects=1 contracts=1 status=pending")
	t.Run("repository access while deployment is pending", func(t *testing.T) {
		var calls, writes atomic.Int32
		const pull = `{"number":17,"title":"Check README","state":"open","merged":false,
			"user":{"id":17,"login":"jean"},"head":{"sha":"abc123"},"base":{"ref":"trunk","repo":{"id":42}}}`
		remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Method == http.MethodPost && r.URL.Path == "/api/v1/repos/jean/CF-Lab/pulls" {
				writes.Add(1)
				var input map[string]string
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input["base"] != "trunk" ||
					input["title"] != "Check README" || r.Header.Get("Sudo") != "jean" {
					t.Errorf("unexpected PR request: %v sudo=%q err=%v", input, r.Header.Get("Sudo"), err)
				}
				if input["head"] == "denied" {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				if input["head"] != "docs-check" {
					t.Errorf("unexpected head: %q", input["head"])
				}
				w.WriteHeader(http.StatusCreated)
				w.Write([]byte(pull))
				return
			}
			if r.Header.Get("Sudo") != "jean" {
				t.Error("repository read must use the session actor")
			}
			if r.Method != http.MethodGet {
				t.Errorf("unexpected Gitea method: %s", r.Method)
			}
			switch r.URL.EscapedPath() {
			case "/api/v1/repos/jean/CF-Lab":
				w.Write([]byte(`{"id":42,"full_name":"jean/CF-Lab","default_branch":"trunk"}`))
			case "/api/v1/repos/jean/CF-Lab/pulls/17.diff":
				w.Write([]byte("diff --git a/a.go b/a.go\n-old\n+new\n"))
			case "/api/v1/repos/jean/CF-Lab/pulls/18.diff":
				w.WriteHeader(http.StatusNotFound)
			case "/api/v1/repos/jean/CF-Lab/pulls/19.diff":
				w.Write([]byte(strings.Repeat("x", (2<<20)+1)))
			case "/api/v1/repos/jean/CF-Lab/pulls":
				if r.URL.Query().Get("state") != "all" || r.URL.Query().Get("limit") != "50" {
					t.Errorf("unexpected pull query: %s", r.URL)
				}
				w.Write([]byte("[" + pull + "]"))
			case "/api/v1/repos/jean/CF-Lab/contents/":
				w.Write([]byte(`[{"type":"dir","path":"docs"}]`))
			case "/api/v1/repos/jean/CF-Lab/contents/docs":
				w.Write([]byte(`[{"type":"file","path":"docs/first page.md"}]`))
			case "/api/v1/repos/jean/CF-Lab/contents/docs/first%20page.md":
				w.Write([]byte(`{"type":"file","encoding":"base64","content":"SGkK"}`))
			case "/api/v1/repos/jean/CF-Lab/contents/missing":
				w.WriteHeader(http.StatusNotFound)
			case "/api/v1/repos/jean/CF-Lab/contents/invalid":
				w.Write([]byte("invalid json"))
			default:
				t.Errorf("unexpected Gitea request: %s", r.URL)
			}
		}))
		defer remote.Close()
		h.Git = gitea.Client{BaseURL: remote.URL, HTTP: remote.Client()}
		router.With(identityhttp.RequireAuthenticatedSession(identity.NewStore(pool), time.Now)).
			Get("/api/v1/projects/{project_id}/repository", h.Repository)

		check := func(token, query string, status int, want string) {
			t.Helper()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+projectID+"/repository?"+query, nil)
			req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: token})
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != status || !strings.Contains(res.Body.String(), want) {
				t.Fatalf("query=%s: %d %s", query, res.Code, res.Body)
			}
		}
		check(session.Token, "view=info", 409, "REPOSITORY_NOT_READY")
		if calls.Load() != 0 {
			t.Fatal("queried Gitea before repository registration")
		}
		exec("UPDATE projects SET gitea_repository_id=87 WHERE project_id=$1", projectID)
		check(session.Token, "view=info", 409, "REPOSITORY_MISMATCH")
		check(session.Token, "view=diff&pr=17", 409, "REPOSITORY_MISMATCH")
		exec("UPDATE projects SET gitea_repository_id=42 WHERE project_id=$1", projectID)
		check(session.Token, "view=info", 200, `"default_branch":"trunk"`)
		check(session.Token, "view=pulls", 200, `"sha":"abc123"`)
		check(session.Token, "view=diff&pr=17", 200, `{"diff":"diff --git a/a.go b/a.go\n-old\n+new\n"}`)
		for _, query := range []string{"view=diff", "view=diff&pr=0", "view=diff&pr=-1", "view=diff&pr=abc"} {
			check(session.Token, query, 400, "INVALID_PULL_REQUEST")
		}
		check(session.Token, "view=diff&pr=18", 502, "DIFF_UNAVAILABLE")
		check(session.Token, "view=diff&pr=19", 502, "DIFF_UNAVAILABLE")
		check(session.Token, "view=unknown", 400, "INVALID_VIEW")
		check(session.Token, "view=info&owner=other&name=other", 200, `"id":42`)
		check(session.Token, "path=", 200, `[{"type":"dir","path":"docs"}]`)
		check(session.Token, "path=docs", 200, `[{"type":"file","path":"docs/first page.md"}]`)
		check(session.Token, "path=docs%2Ffirst+page.md", 200, `{"type":"file","encoding":"base64","content":"SGkK"}`)
		for _, path := range []string{"../README.md", "docs/./file", "docs/%2e%2e/file", "docs/%252e%252e/file"} {
			check(session.Token, "path="+path, 400, "INVALID_REPOSITORY_PATH")
		}
		check(session.Token, "path=missing", 502, "CONTENTS_UNAVAILABLE")
		check(session.Token, "path=invalid", 502, "CONTENTS_UNAVAILABLE")

		otherID := uuid.NewString()
		other, err := identity.NewSession(otherID, time.Now(), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO users (user_id,gitea_user_id,gitea_login,created_at,updated_at)
			VALUES ($1,18,'alice',now(),now())`, otherID)
		exec(`INSERT INTO sessions (session_id_hash,user_id,expires_at,last_seen_at,created_at)
			VALUES ($1,$2,$3,now(),now())`, other.Hash, otherID, other.ExpiresAt)
		before := calls.Load()
		check(other.Token, "view=info", 404, "PROJECT_NOT_FOUND")
		check(other.Token, "view=diff&pr=17", 404, "PROJECT_NOT_FOUND")
		check(other.Token, "view=pulls", 404, "PROJECT_NOT_FOUND")
		check(other.Token, "path=docs", 404, "PROJECT_NOT_FOUND")
		if calls.Load() != before {
			t.Fatal("queried Gitea for a non-owner")
		}
		t.Run("create pull request", func(t *testing.T) {
			router.With(identityhttp.RequireAuthenticatedSession(identity.NewStore(pool), time.Now)).
				Post("/api/v1/projects/{project_id}/pulls", h.OpenPull)
			const body = `{"head":"docs-check","title":"Check README"}`
			open := func(token, origin, input string, status int) {
				t.Helper()
				req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+projectID+"/pulls", strings.NewReader(input))
				if token != "" {
					req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: token})
				}
				req.Header.Set("Origin", origin)
				req.Header.Set("Sudo", "other")
				req.Header.Set("Content-Type", "application/json")
				res := httptest.NewRecorder()
				router.ServeHTTP(res, req)
				if res.Code != status {
					t.Fatalf("expected %d, got %d %s", status, res.Code, res.Body)
				}
				if status == 201 {
					var pr gitea.PullRequest
					if err := json.Unmarshal(res.Body.Bytes(), &pr); err != nil || pr.Number != 17 || pr.Author.ID != 17 ||
						pr.Head.SHA != "abc123" || pr.Base.Ref != "trunk" || pr.Base.Repo.ID != 42 {
						t.Fatalf("unexpected PR: %s", res.Body)
					}
				}
			}
			open("", h.Origin, body, 401)
			open(other.Token, h.Origin, body, 404)
			open(session.Token, "https://other.invalid", body, 403)
			open(session.Token, h.Origin, `{"head":"docs-check","title":"test","base":"main"}`, 400)
			open(session.Token, h.Origin, `{"head":"alice:docs-check","title":"test"}`, 422)
			open(session.Token, h.Origin, `{"head":"docs-check","title":" "}`, 422)
			exec("UPDATE projects SET gitea_repository_id=87 WHERE project_id=$1", projectID)
			open(session.Token, h.Origin, body, 409)
			exec("UPDATE projects SET gitea_repository_id=42 WHERE project_id=$1", projectID)
			if writes.Load() != 0 {
				t.Fatal("sent a rejected request to Gitea")
			}
			open(session.Token, h.Origin, body, 201)
			open(session.Token, h.Origin, strings.Replace(body, "docs-check", "denied", 1), 422)
			if writes.Load() != 2 {
				t.Fatal("expected exactly one attempt per authorized request")
			}
		})
		t.Run("review pull request", func(t *testing.T) {
			testReviewPull(t, h, projectID, session.Token, other.Token)
		})
		remote.Close()
		check(session.Token, "view=info", 502, "GITEA_UNAVAILABLE")
	})
	t.Run("merge reviewed pull request", func(t *testing.T) {
		testMergePull(t, h, projectID, session.Token, owner.Hex())
	})
}
