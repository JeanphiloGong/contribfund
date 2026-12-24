package projecthttp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/aevum"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/go-chi/chi/v5"
)

func testMergePull(t *testing.T, h Handler, projectID, token string) {
	const head = "ab0123456789abcdef0123456789abcdef012345"
	const repo = "/api/v1/repos/jean/CF-Lab"
	const address = "0x2222222222222222222222222222222222222222"
	var writes atomic.Int32
	var ci atomic.Value
	ci.Store("pending")
	var approved, allowed, conflict, draft atomic.Bool
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sudo") != "jean" {
			t.Error("wrong Gitea actor")
		}
		path := strings.TrimPrefix(r.URL.Path, repo)
		switch {
		case r.Method == "POST":
			var body struct {
				Do   string
				Head string `json:"head_commit_id"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Do != "merge" || body.Head != head {
				t.Error("wrong merge options")
			}
			writes.Add(1)
			switch path {
			case "/pulls/17/merge":
				w.WriteHeader(http.StatusNoContent)
			case "/pulls/18/merge":
				panic(http.ErrAbortHandler) // The request arrived but the response was lost.
			default:
				t.Errorf("unexpected merge %s", path)
			}
		case path == "":
			fmt.Fprint(w, `{"id":42,"default_branch":"trunk"}`)
		case path == "/pulls/17" || path == "/pulls/18":
			fmt.Fprintf(w, `{"number":%s,"state":"open","mergeable":%t,"draft":%t,"user":{"id":18},"head":{"sha":"%s"},"base":{"ref":"trunk","repo":{"id":42}}}`, strings.TrimPrefix(path, "/pulls/"), !conflict.Load(), draft.Load(), head)
		case path == "/branches/trunk":
			fmt.Fprintf(w, `{"name":"trunk","user_can_merge":%t,"enable_status_check":true,"status_check_contexts":["ci/test"],"required_approvals":2}`, allowed.Load())
		case path == "/commits/"+head+"/status":
			fmt.Fprintf(w, `{"statuses":[{"context":"ci/test","status":"%s"}]}`, ci.Load())
		case strings.HasSuffix(path, "/reviews"):
			switch r.URL.Query().Get("page") {
			case "1":
				fmt.Fprintf(w, `[{"user":{"id":17},"official":true,"commit_id":%[1]q,"state":"APPROVED"},
    {"user":{"id":17},"official":true,"commit_id":%[1]q,"state":"APPROVED"},
    {"user":{"id":23},"official":true,"commit_id":"old","state":"APPROVED"},
    {"user":{"id":24},"official":true,"dismissed":true,"commit_id":%[1]q,"state":"APPROVED"}]`, head)
			case "2":
				fmt.Fprintf(w, `[{"user":{"id":25},"official":%t,"commit_id":"%s","state":"APPROVED"}]`, approved.Load(), head)
			default:
				fmt.Fprint(w, "[]")
			}
		default:
			t.Errorf("unexpected Gitea path %s", r.URL)
		}
	}))
	defer remote.Close()
	h.Git = gitea.Client{BaseURL: remote.URL, HTTP: remote.Client()}
	var lock atomic.Value
	lock.Store("latest")
	var calls atomic.Int32
	rpc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID     int
			Method string
			Params []json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Method != "eth_call" || len(in.Params) != 2 {
			t.Error("expected eth_call")
			return
		}
		calls.Add(1)
		block := string(in.Params[1])
		if block != `"latest"` && block != `"finalized"` {
			t.Errorf("unexpected block %s", block)
		}
		state := 1
		if block == fmt.Sprintf("%q", lock.Load()) {
			state = 3
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":"0x%024d%s%064x%064x"}`, in.ID, 0, address[2:], 50000000, state)
	}))
	defer rpc.Close()
	client, err := ethclient.Dial(rpc.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	h.Chain = &aevum.Client{RPC: client}

	router := chi.NewRouter()
	router.Use(identityhttp.RequireAuthenticatedSession(identity.NewStore(h.Pool), time.Now))
	const route = "/api/v1/projects/{project_id}/pulls/{pr}/merge"
	router.Get(route+"-check", h.MergeCheck)
	router.Post(route, h.MergePull)
	request := func(pr, body string) *httptest.ResponseRecorder {
		path := "/api/v1/projects/" + projectID + "/pulls/" + pr + "/merge"
		method := "POST"
		if body == "" {
			method = "GET"
			path += "-check?headSha=" + head
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", h.Origin)
		req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: token})
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	check := func(res *httptest.ResponseRecorder, code int, want string) {
		t.Helper()
		if res.Code != code || !strings.Contains(res.Body.String(), want) || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("want %d %s, got %d %s", code, want, res.Code, res.Body)
		}
	}
	sql := func(query string, args ...any) {
		t.Helper()
		if _, err := h.Pool.Exec(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	const reward = `{"headSha":"` + head + `","reward":{"amount":"50000000","reason":"fix"}}`
	const zero = `{"headSha":"` + head + `","reward":{"amount":"0","reason":"sync"}}`
	check(request("17", reward), 409, "PROJECT_NOT_READY")
	sql("UPDATE project_contracts SET status='deployed',signed_transaction='test',deployment_tx_hash='0x'||repeat('a',64),contract_address='0x'||repeat('3',40) WHERE project_id=$1", projectID)
	check(request("17", `{"headSha":"abc"}`), 422, "INVALID_DECISION")
	check(request("17", strings.Replace(zero, head, "old", 1)), 409, "REVIEW_STALE")
	check(request("17", ""), 200, `"ci":"waiting"`)
	ci.Store("failure")
	check(request("17", ""), 200, `"ci":"failed"`)
	check(request("17", zero), 409, "MERGE_BLOCKED")
	ci.Store("success")
	allowed.Store(true)
	check(request("17", ""), 200, `"approvals":1`)
	check(request("17", reward), 409, "MERGE_BLOCKED")
	approved.Store(true)
	draft.Store(true)
	check(request("17", zero), 409, "MERGE_BLOCKED")
	draft.Store(false)
	conflict.Store(true)
	check(request("17", reward), 409, "MERGE_BLOCKED")
	conflict.Store(false)
	check(request("17", ""), 200, `"ready":true`)
	check(request("17", reward), 422, "WALLET_BINDING_REQUIRED")
	var count int
	if err := h.Pool.QueryRow(t.Context(), "SELECT count(*) FROM reward_decisions").Scan(&count); err != nil || count != 0 || writes.Load() != 0 {
		t.Fatalf("blocked request had side effects: %d %v", count, err)
	}
	check(request("17", zero), 202, `"needsReview":false`)
	check(request("17", zero), 409, "DECISION_EXISTS")
	if writes.Load() != 1 || calls.Load() != 0 {
		t.Fatal("zero reward must merge once without RPC")
	}
	sql(`INSERT INTO wallet_bindings(binding_id,user_id,chain_id,wallet_address,nonce_hash,verified_at,created_at)
 SELECT gen_random_uuid(),user_id,44005,$1,repeat('b',64),now(),now() FROM users WHERE gitea_user_id=18`, address)
	first := request("18", reward)
	check(first, 202, `"status":"reserving"`)
	var decision struct{ DecisionID string }
	if err := json.Unmarshal(first.Body.Bytes(), &decision); err != nil || decision.DecisionID == "" {
		t.Fatal("missing decision")
	}
	resume := `{"decisionId":"` + decision.DecisionID + `",` + reward[1:]
	check(request("18", resume), 409, "DECISION_NOT_READY")
	sql("UPDATE reward_decisions SET reserve_tx_hash='0x'||repeat('c',64) WHERE decision_id=$1", decision.DecisionID)
	allowed.Store(false)
	check(request("18", resume), 409, "MERGE_BLOCKED")
	allowed.Store(true)
	check(request("18", strings.Replace(resume, "fix", "other", 1)), 409, "DECISION_NOT_READY")
	sql("UPDATE wallet_bindings SET wallet_address='0x'||repeat('4',40) WHERE wallet_address=$1", address)
	check(request("18", resume), 409, "DECISION_NOT_READY")
	sql("UPDATE wallet_bindings SET wallet_address=$1 WHERE wallet_address='0x'||repeat('4',40)", address)
	check(request("18", resume), 409, "LOCK_NOT_CONFIRMED")
	lock.Store("finalized")
	check(request("18", resume), 409, "LOCK_NOT_CONFIRMED")
	if writes.Load() != 1 || calls.Load() != 3 {
		t.Fatal("invalid lock or stale permission allowed merge")
	}
	lock.Store("valid")
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { results <- request("18", resume) }()
	}
	a, b := <-results, <-results
	if a.Code == 409 {
		a, b = b, a
	}
	check(a, 202, `"needsReview":true`)
	check(b, 409, "DECISION_NOT_READY")
	check(request("18", resume), 409, "DECISION_NOT_READY")
	var status string
	err = h.Pool.QueryRow(t.Context(), "SELECT status FROM reward_decisions WHERE decision_id=$1", decision.DecisionID).Scan(&status)
	if err != nil || status != "merging" || writes.Load() != 2 || calls.Load() != 5 {
		t.Fatalf("lost response: status=%s writes=%d RPCs=%d err=%v", status, writes.Load(), calls.Load(), err)
	}
}
