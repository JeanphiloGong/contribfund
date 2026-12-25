package projecthttp

import (
	"encoding/json"
	"fmt"
	"math/big"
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
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func testMergePull(t *testing.T, h Handler, projectID, token, adminAddress string) {
	const head = "ab0123456789abcdef0123456789abcdef012345"
	const repo = "/api/v1/repos/jean/CF-Lab"
	const address = "0x2222222222222222222222222222222222222222"
	var writes atomic.Int32
	var roleTest atomic.Bool
	var ci atomic.Value
	ci.Store("pending")
	var approved, allowed, conflict, draft, merged atomic.Bool
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := "jean"
		if roleTest.Load() {
			expected = "dana"
		}
		if r.Header.Get("Sudo") != expected {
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
			case "/pulls/17/merge", "/pulls/19/merge":
				w.WriteHeader(http.StatusNoContent)
			case "/pulls/18/merge":
				panic(http.ErrAbortHandler) // The request arrived but the response was lost.
			default:
				t.Errorf("unexpected merge %s", path)
			}
		case path == "":
			fmt.Fprint(w, `{"id":42,"default_branch":"trunk"}`)
		case path == "/pulls/17" || path == "/pulls/18" || path == "/pulls/19":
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

	const contract = "0x3333333333333333333333333333333333333333"
	const policy = "0x4444444444444444444444444444444444444444"
	const maintainer = "0x5555555555555555555555555555555555555555"
	role := crypto.Keccak256Hash([]byte("maintainer"))
	var memberVersion atomic.Int64
	memberVersion.Store(1)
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
		if json.Unmarshal(in.Params[0], &call) != nil {
			t.Error("invalid call")
			return
		}
		if call.To == policy {
			if strings.HasPrefix(call.Input, fmt.Sprintf("0x%x", roleABI.Methods["members"].ID)) {
				out, err := roleABI.Methods["members"].Outputs.Pack(common.HexToAddress(maintainer), role, big.NewInt(memberVersion.Load()))
				if err != nil {
					t.Error(err)
				}
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":"0x%x"}`, in.ID, out)
				return
			}
			if call.From != maintainer || !strings.HasPrefix(call.Input, fmt.Sprintf("0x%x", roleABI.Methods["confirm"].ID)) {
				t.Error("wrong policy call")
			}
			args, err := roleABI.Methods["confirm"].Inputs.Unpack(common.FromHex(call.Input)[4:])
			if err != nil {
				t.Error(err)
				return
			}
			var a struct {
				T     ticket
				Proof []byte
			}
			if err = roleABI.Methods["confirm"].Inputs.Copy(&a, args); err != nil {
				t.Error(err)
				return
			}
			if a.T.Amount.Int64() > 50000000 {
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"error":{"code":3,"message":"execution reverted","data":"0x"}}`, in.ID)
				return
			}
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":"0x"}`, in.ID)
			return
		}
		if call.To != contract {
			t.Error("wrong share contract")
			return
		}
		switch {
		case call.Input == "0x8da5cb5b":
			ownerReads.Add(1)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":"0x%024d%s"}`, in.ID, 0, adminAddress[2:])
			return
		case strings.HasPrefix(call.Input, "0xf2afc9d7"):
			if !strings.EqualFold(call.From, adminAddress) {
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
	router.Get(route, h.PolicyInfo)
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
	const reward = `{"autoMerge":true,"headSha":"` + head + `","reward":{"amount":"50000000","reason":"fix"}}`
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
	check(reserve(token, "17", "", ""), 200, `"status":"merging"`)
	merged.Store(true)
	check(reserve(token, "17", "", ""), 200, `"status":"merging"`)
	merged.Store(false)
	if writes.Load() != 1 || calls.Load() != 0 || ownerReads.Load() != beforeZero {
		t.Fatal("zero reward must merge once without RPC")
	}
	sql(`INSERT INTO wallet_bindings(binding_id,user_id,chain_id,wallet_address,nonce_hash,verified_at,created_at)
 SELECT gen_random_uuid(),user_id,44005,$1,repeat('b',64),now(),now() FROM users WHERE gitea_user_id=18`, address)
	sql("UPDATE wallet_bindings SET revoked_at=now() WHERE wallet_address=$1", adminAddress)
	check(request("18", reward), 403, "REWARD_NOT_AUTHORIZED")
	sql("UPDATE wallet_bindings SET revoked_at=NULL WHERE wallet_address=$1", adminAddress)
	check(request("18", strings.Replace(reward, "true", "false", 1)), 422, "INVALID_DECISION")
	first := request("18", reward)
	check(first, 202, `"status":"reserving"`)
	var decision struct{ DecisionID string }
	if err := json.Unmarshal(first.Body.Bytes(), &decision); err != nil || decision.DecisionID == "" {
		t.Fatal("missing decision")
	}
	resume := `{"decisionId":"` + decision.DecisionID + `",` + reward[1:]
	check(request("18", resume), 400, "INVALID_JSON")
	otherID := uuid.NewString()
	other, err := identity.NewSession(otherID, time.Now(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	sql(`INSERT INTO users(user_id,gitea_user_id,gitea_login,created_at,updated_at) VALUES($1,19,'dana',now(),now())`, otherID)
	sql(`INSERT INTO sessions(session_id_hash,user_id,expires_at,last_seen_at,created_at) VALUES($1,$2,$3,now(),now())`, other.Hash, otherID, other.ExpiresAt)
	prepare := `{"decisionId":"` + decision.DecisionID + `"}`
	check(reserve(other.Token, "18", "", prepare), 404, "DECISION_NOT_FOUND")
	check(reserve(other.Token, "18", "?decisionId="+decision.DecisionID, ""), 404, "DECISION_NOT_FOUND")
	check(reserve(token, "17", "?decisionId="+decision.DecisionID, ""), 404, "DECISION_NOT_FOUND")
	check(reserve(token, "18", "", ""), 200, `"autoMerge":true`)
	check(request("18", reward), 409, "DECISION_EXISTS")
	check(reserve(other.Token, "18", "", ""), 409, "DECISION_EXISTS")
	check(reserve(token, "18", "", prepare[:len(prepare)-1]+`,"txHash":""}`), 422, "INVALID_TX_HASH")
	check(reserve(token, "18", "", prepare[:len(prepare)-1]+`,"txHash":"bad"}`), 422, "INVALID_TX_HASH")
	sql("UPDATE reward_decisions SET approved_base='wrong' WHERE pr_number=18")
	check(reserve(token, "18", "", prepare), 409, "REVIEW_STALE")
	sql("UPDATE reward_decisions SET approved_base='trunk' WHERE pr_number=18")
	ci.Store("pending")
	check(reserve(token, "18", "", prepare), 409, "MERGE_BLOCKED")
	ci.Store("success")
	sql("UPDATE wallet_bindings SET revoked_at=now() WHERE wallet_address=$1", address)
	check(reserve(token, "18", "", prepare), 409, "WALLET_CHANGED")
	sql("UPDATE wallet_bindings SET revoked_at=NULL WHERE wallet_address=$1", address)
	check(reserve(token, "18", "", prepare), 200, "0xf2afc9d7")
	check(reserve(token, "18", "", prepare), 409, "DECISION_CHANGED")
	tx := prepare[:len(prepare)-1] + `,"txHash":"0x` + strings.Repeat("a", 64) + `"}`
	check(reserve(token, "18", "", tx), 202, "false")
	check(reserve(token, "18", "", tx), 202, "false")
	check(reserve(token, "18", "", strings.Replace(tx, strings.Repeat("a", 64), strings.Repeat("b", 64), 1)), 409, "DECISION_CHANGED")
	check(reserve(token, "18", "", ""), 200, `"txHash":""`)
	if err = h.scanMerges(t.Context()); err != nil {
		t.Fatal(err)
	}
	if writes.Load() != 1 || simulations.Load() != 1 {
		t.Fatal("unconfirmed lock or double signing")
	}
	sql("UPDATE reward_decisions SET reserve_tx_hash=pending_hash WHERE pr_number=18")
	sql("UPDATE wallet_bindings SET revoked_at=now() WHERE wallet_address=$1", adminAddress)
	if err = h.scanMerges(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(reserve(token, "18", "", ""), 200, "WALLET_CHANGED")
	sql("UPDATE wallet_bindings SET revoked_at=NULL WHERE wallet_address=$1", adminAddress)
	allowed.Store(false)
	if err = h.scanMerges(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(reserve(token, "18", "", ""), 200, "MERGE_BLOCKED")
	allowed.Store(true)
	if err = h.scanMerges(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(reserve(token, "18", "", ""), 200, "LOCK_NOT_CONFIRMED")
	lock.Store("valid")
	var ownerID string
	if err = h.Pool.QueryRow(t.Context(), "SELECT owner_id::text FROM projects WHERE project_id=$1", projectID).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	// A worker may have read the approval before the reviewer revoked it.
	stale, err := h.approval(t.Context(), uuid.MustParse(projectID), 18, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	revoke := prepare[:len(prepare)-1] + `,"revoke":true}`
	check(reserve(other.Token, "18", "", revoke), 404, "DECISION_NOT_FOUND")
	check(reserve(token, "18", "", revoke), 200, `"revoked":true`)
	if err = h.advance(t.Context(), stale); err != nil || writes.Load() != 1 {
		t.Fatal("merge after revocation", err)
	}
	check(reserve(token, "18", "", prepare), 409, "DECISION_CHANGED")
	check(reserve(token, "18", "", ""), 200, `"autoMerge":false`)
	// Reset only the isolated fixture for the competing-worker scenario.
	sql("UPDATE reward_decisions SET auto_merge=true WHERE pr_number=18")
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- h.scanMerges(t.Context()) }()
	}
	// scanMerges logs individual delivery failures, including the lost response.
	for range 2 {
		if err = <-done; err != nil {
			t.Fatal(err)
		}
	}
	check(reserve(token, "18", "", revoke), 409, "DECISION_CHANGED")
	check(reserve(token, "18", "", ""), 200, `"status":"merging"`)
	if err = h.scanMerges(t.Context()); err != nil || writes.Load() != 2 {
		t.Fatal("replayed merge", err)
	}
	sql("UPDATE reward_decisions SET status='merged' WHERE pr_number=18")
	sql("UPDATE reward_decisions SET status='confirmed' WHERE pr_number=18")
	if err = h.Pool.QueryRow(t.Context(), "SELECT count(*) FROM notifications").Scan(&count); err != nil || count != 4 {
		t.Fatal(count, err)
	}

	info := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+projectID+"/pulls/19/merge", nil)
		req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: token})
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	check(info(), 200, `"policy":""`)
	roleTest.Store(true)
	token = other.Token
	check(info(), 404, "PROJECT_NOT_FOUND")
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("LAB_REWARD_VERIFIER_KEY", fmt.Sprintf("%x", crypto.FromECDSA(key)))
	sql(`INSERT INTO reward_policies VALUES ($1,$2,$3,'test')`, projectID, policy, strings.ToLower(crypto.PubkeyToAddress(key.PublicKey).Hex()))
	sql(`INSERT INTO reward_members VALUES($1,$2,$3,1,$4,true)`, projectID, otherID, role.Hex(), maintainer)
	check(info(), 200, policy)
	check(request("19", reward), 403, "REWARD_NOT_AUTHORIZED")
	sql(`INSERT INTO wallet_bindings(binding_id,user_id,chain_id,wallet_address,nonce_hash,verified_at,created_at)
 VALUES(gen_random_uuid(),$1,44005,$2,repeat('c',64),now(),now())`, otherID, maintainer)
	check(request("19", strings.Replace(reward, "50000000", "51000000", 1)), 409, "RESERVE_SIMULATION_FAILED")
	if err = h.Pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM reward_decisions WHERE pr_number=19)+(SELECT count(*) FROM reward_evidence)`).Scan(&count); err != nil || count != 0 || writes.Load() != 2 {
		t.Fatal("rejected policy persisted", count, err)
	}
	first = request("19", reward)
	check(first, 202, "reserving")
	if err = json.Unmarshal(first.Body.Bytes(), &decision); err != nil {
		t.Fatal(err)
	}
	prepare = `{"decisionId":"` + decision.DecisionID + `"}`
	memberVersion.Store(2)
	check(reserve(token, "19", "", prepare), 409, "REWARD_NOT_AUTHORIZED")
	memberVersion.Store(1)
	check(reserve(token, "19", "", prepare), 200, policy)
	sql("UPDATE reward_decisions SET reserve_tx_hash='0x'||repeat('b',64) WHERE pr_number=19")
	sql("UPDATE reward_members SET active=false")
	if err = h.scanMerges(t.Context()); err != nil || writes.Load() != 2 {
		t.Fatal("merged after revocation", err)
	}
	check(info(), 404, "PROJECT_NOT_FOUND")
	check(reserve(token, "19", "", ""), 200, "REWARD_NOT_AUTHORIZED")
	sql("UPDATE reward_members SET active=true")
	if err = h.scanMerges(t.Context()); err != nil || writes.Load() != 3 {
		t.Fatal("authorized merge missing", err)
	}
	check(reserve(token, "19", "", ""), 200, `"status":"merging"`)
}
