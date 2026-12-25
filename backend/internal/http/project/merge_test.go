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
	"github.com/google/uuid"
)

func testMergePull(t *testing.T, h Handler, projectID, token string) {
	const head = "ab0123456789abcdef0123456789abcdef012345"
	const repo = "/api/v1/repos/jean/CF-Lab"
	const address = "0x2222222222222222222222222222222222222222"
	var writes atomic.Int32
	var ci atomic.Value
	ci.Store("pending")
	var approved, allowed, conflict, draft, merged atomic.Bool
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
			fmt.Fprintf(w, `{"number":%s,"merged":%t,"state":"open","mergeable":%t,"draft":%t,"user":{"id":18},"head":{"sha":"%s"},"base":{"ref":"trunk","repo":{"id":42}}}`, strings.TrimPrefix(path, "/pulls/"), merged.Load(), !conflict.Load(), draft.Load(), head)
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
	const adminAddress = "0x1111111111111111111111111111111111111111"
	const contract = "0x3333333333333333333333333333333333333333"
	var calls, simulations, ownerReads atomic.Int32
	rpc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID     int
			Method string
			Params []json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			t.Error("invalid RPC request")
			return
		}
		if in.Method == "eth_getTransactionByHash" {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":null}`, in.ID)
			return
		}
		if in.Method != "eth_call" || len(in.Params) != 2 {
			t.Error("expected eth_call")
			return
		}
		var call struct{ From, To, Input string }
		if json.Unmarshal(in.Params[0], &call) != nil || call.To != contract {
			t.Error("wrong share contract")
			return
		}
		switch {
		case call.Input == "0x8da5cb5b":
			ownerReads.Add(1)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":"0x%024d%s"}`, in.ID, 0, adminAddress[2:])
			return
		case strings.HasPrefix(call.Input, "0xf2afc9d7"):
			if call.From != adminAddress {
				t.Error("wrong simulation sender")
			}
			simulations.Add(1)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":"0x"}`, in.ID)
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
	const reservation = "/api/v1/projects/{project_id}/pulls/{pr}/reservation"
	router.Get(reservation, h.Reservation)
	router.Post(reservation, h.Reservation)
	reserve := func(session, pr, query, body string) *httptest.ResponseRecorder {
		path := "/api/v1/projects/" + projectID + "/pulls/" + pr + "/reservation" + query
		method := http.MethodGet
		if body != "" {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", h.Origin)
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: session})
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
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
	beforeZero := ownerReads.Load()
	check(request("17", zero), 202, `"needsReview":false`)
	check(request("17", zero), 409, "DECISION_EXISTS")
	check(reserve(token, "17", "", ""), 200, `"merged":false`)
	merged.Store(true)
	check(reserve(token, "17", "", ""), 200, `"merged":true`)
	merged.Store(false)
	if writes.Load() != 1 || calls.Load() != 0 || ownerReads.Load() != beforeZero {
		t.Fatal("zero reward must merge once without RPC")
	}
	sql(`INSERT INTO wallet_bindings(binding_id,user_id,chain_id,wallet_address,nonce_hash,verified_at,created_at)
 SELECT gen_random_uuid(),user_id,44005,$1,repeat('b',64),now(),now() FROM users WHERE gitea_user_id=18`, address)
	sql("UPDATE wallet_bindings SET revoked_at=now() WHERE wallet_address=$1", adminAddress)
	check(request("18", reward), 403, "REWARD_NOT_AUTHORIZED")
	sql("UPDATE wallet_bindings SET revoked_at=NULL WHERE wallet_address=$1", adminAddress)
	first := request("18", reward)
	check(first, 202, `"status":"reserving"`)
	var decision struct{ DecisionID string }
	if err := json.Unmarshal(first.Body.Bytes(), &decision); err != nil || decision.DecisionID == "" {
		t.Fatal("missing decision")
	}
	resume := `{"decisionId":"` + decision.DecisionID + `",` + reward[1:]
	check(request("18", resume), 409, "DECISION_NOT_READY")

	// Even the current share owner cannot take over another reviewer's decision.
	otherID := uuid.NewString()
	other, err := identity.NewSession(otherID, time.Now(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	sql(`INSERT INTO users (user_id,gitea_user_id,gitea_login,created_at,updated_at)
  VALUES ($1,19,'dana',now(),now())`, otherID)
	sql(`INSERT INTO sessions (session_id_hash,user_id,expires_at,last_seen_at,created_at)
  VALUES ($1,$2,$3,now(),now())`, other.Hash, otherID, other.ExpiresAt)
	query := "?decisionId=" + decision.DecisionID
	prepare := `{"decisionId":"` + decision.DecisionID + `"}`
	check(reserve(token, "18", "", ""), 200, `"canSign":true`)
	check(reserve(other.Token, "18", query, ""), 404, "DECISION_NOT_FOUND")
	check(reserve(other.Token, "18", "", prepare), 404, "DECISION_NOT_FOUND")
	check(reserve(token, "17", query, ""), 404, "DECISION_NOT_FOUND")
	sql("UPDATE wallet_bindings SET user_id=$1 WHERE wallet_address=$2", otherID, adminAddress)
	check(reserve(other.Token, "18", query, ""), 404, "DECISION_NOT_FOUND")
	check(reserve(other.Token, "18", "", prepare), 404, "DECISION_NOT_FOUND")
	check(reserve(token, "18", "", ""), 200, `"canSign":false`)
	check(reserve(token, "18", "", prepare), 403, "REWARD_NOT_AUTHORIZED")
	sql("UPDATE wallet_bindings SET user_id=(SELECT user_id FROM users WHERE gitea_user_id=17) WHERE wallet_address=$1", adminAddress)
	check(reserve(token, "18", "", resume), 400, "INVALID_JSON")
	check(reserve(token, "18", "", prepare[:len(prepare)-1]+`,"txHash":"0x1234"}`), 422, "INVALID_TX_HASH")
	ci.Store("pending")
	check(reserve(token, "18", "", prepare), 409, "MERGE_BLOCKED")
	ci.Store("success")
	sql("UPDATE wallet_bindings SET revoked_at=now() WHERE wallet_address=$1", address)
	check(reserve(token, "18", "", prepare), 409, "WALLET_CHANGED")
	sql("UPDATE wallet_bindings SET revoked_at=NULL WHERE wallet_address=$1", address)
	data := fmt.Sprintf("0xf2afc9d7%064s%064s%064x", strings.ReplaceAll(decision.DecisionID, "-", ""), address[2:], 50000000)
	prepared := reserve(token, "18", "", prepare)
	check(prepared, 200, `"data":"`+data+`"`)
	check(prepared, 200, `"from":"`+adminAddress+`"`)
	check(prepared, 200, `"to":"`+contract+`"`)
	pending := prepare[:len(prepare)-1] + `,"txHash":"0x` + strings.Repeat("a", 64) + `"}`
	ci.Store("failure")
	check(reserve(token, "18", "", pending), 202, `"recorded":false`)
	ci.Store("success")
	check(reserve(token, "18", "", ""), 200, `"txHash":""`)
	if simulations.Load() != 1 || writes.Load() != 1 {
		t.Fatal("expected one simulation and no additional merge")
	}
	sql("UPDATE reward_decisions SET reserve_tx_hash='0x'||repeat('c',64) WHERE decision_id=$1", decision.DecisionID)
	check(reserve(token, "18", "", pending), 409, "LOCK_ALREADY_RECORDED")
	check(reserve(token, "18", "", prepare), 409, "LOCK_ALREADY_RECORDED")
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
	sql("UPDATE wallet_bindings SET wallet_address='0x'||repeat('5',40) WHERE wallet_address=$1", adminAddress)
	check(reserve(token, "18", "", pending), 403, "REWARD_NOT_AUTHORIZED")
	check(request("18", resume), 403, "REWARD_NOT_AUTHORIZED")
	check(reserve(token, "18", "", ""), 200, `"txHash":"0x`+strings.Repeat("c", 64)+`"`)
	sql("UPDATE wallet_bindings SET wallet_address=$1 WHERE wallet_address='0x'||repeat('5',40)", adminAddress)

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
	check(reserve(other.Token, "18", query, ""), 404, "DECISION_NOT_FOUND")
	check(reserve(token, "18", "", ""), 200, `"merged":false`)
	var status string
	err = h.Pool.QueryRow(t.Context(), "SELECT status FROM reward_decisions WHERE decision_id=$1", decision.DecisionID).Scan(&status)
	if err != nil || status != "merging" || writes.Load() != 2 || calls.Load() != 5 {
		t.Fatalf("lost response: status=%s writes=%d RPCs=%d err=%v", status, writes.Load(), calls.Load(), err)
	}
}
