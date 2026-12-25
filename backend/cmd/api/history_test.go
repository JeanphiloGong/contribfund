package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	projecthttp "github.com/JeanphiloGong/contribfund/internal/http/project"
	wallethttp "github.com/JeanphiloGong/contribfund/internal/http/wallet"
	"github.com/JeanphiloGong/contribfund/internal/identity"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestContributionHistory(t *testing.T) {
	dsn := os.Getenv("HISTORY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a fresh cf_history_test database with migrations 000002-000007")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var fresh bool
	err = pool.QueryRow(ctx, `SELECT current_database()='cf_history_test'
		AND inet_server_addr() IS NULL AND NOT EXISTS (SELECT FROM users)`).Scan(&fresh)
	if err != nil || !fresh {
		t.Fatalf("expected a fresh local test database: %v", err)
	}
	handler := identityhttp.NewHandler(identity.NewStore(pool), nil, time.Minute, time.Hour)
	router := apiRoutes(handler, wallethttp.Handler{Pool: pool}, projecthttp.Handler{Pool: pool})
	request := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/me/contributions?recipientId=9", nil)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: token})
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	if res := request(""); res.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous history request returned %d", res.Code)
	}

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	login := func(giteaID int64, name string) identity.Session {
		t.Helper()
		session, err := identity.NewSession(uuid.NewString(), time.Now(), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO users(user_id,gitea_user_id,gitea_login,created_at,updated_at)
			VALUES ($1,$2,$3,now(),now())`, session.UserID, giteaID, name)
		exec(`INSERT INTO sessions(session_id_hash,user_id,expires_at,last_seen_at,created_at)
			VALUES ($1,$2,$3,now(),now())`, session.Hash, session.UserID, session.ExpiresAt)
		return session
	}
	owner, alice, bob := login(1, "jean"), login(9, "alice"), login(10, "bob")
	projectID := uuid.NewString()
	contract := "0x" + strings.Repeat("1", 40)
	wallet := "0x" + strings.Repeat("2", 40)
	exec(`INSERT INTO projects(project_id,owner_id,gitea_owner,name,description,idempotency_key,request_hash)
		VALUES ($1,$2,'jean','CF-Lab','','key','request')`, projectID, owner.UserID)
	exec(`INSERT INTO project_contracts(project_id,chain_id,allocation,plan_signature,initial_owner,status,contract_address,signed_transaction,deployment_tx_hash)
		VALUES ($1,44005,'{"cap":"1000000000","initial":"300000000","incentive":"400000000","funding":"200000000","unallocated":"100000000"}',decode(repeat('00',65),'hex'),'owner','deployed',$2,'fixture','deployment')`, projectID, contract)
	exec(`INSERT INTO reward_decisions(decision_id,project_id,pr_number,head_sha,reviewer_id,
		recipient_id,recipient,amount,reason,status,reserve_tx_hash,created_at) VALUES
		(gen_random_uuid(),$1,17,'head17',$2,9,$3,50000000,'fix','confirmed','lock17',now()),
		(gen_random_uuid(),$1,18,'head18',$2,9,NULL,0,'docs','no_reward',NULL,now()-interval '1 day'),
		(gen_random_uuid(),$1,19,'head19',$2,10,'0x'||repeat('3',40),7000000,'review','submitted','lock19',now()),
		(gen_random_uuid(),$1,21,'head21',$2,9,$3,1000000,'tests','merged','lock21',now()-interval '2 days'),
		(gen_random_uuid(),$1,20,'head20',$2,9,NULL,0,'pending','merging',NULL,now())`, projectID, owner.UserID, wallet)
	exec(`INSERT INTO contributions(decision_id,project_id,merge_sha,merge_key)
		SELECT decision_id,project_id,'merge'||pr_number,decode(repeat(pr_number::text,32),'hex')
		FROM reward_decisions WHERE project_id=$1 AND status<>'merging'`, projectID)
	firstHash := "0x" + strings.Repeat("a", 64)
	retryHash := "0x" + strings.Repeat("b", 64)
	bobHash := "0x" + strings.Repeat("c", 64)
	exec(`INSERT INTO reward_attempts(tx_hash,decision_id,signed_transaction,status,created_at)
		SELECT a.hash,d.decision_id,'fixture',a.status,a.created_at
		FROM reward_decisions d JOIN (VALUES
			(17,$2::text,'reverted',now()-interval '1 minute'),
			(17,$3::text,'confirmed',now()),
			(19,$4::text,'submitted',now())
		) a(pr,hash,status,created_at) ON a.pr=d.pr_number
		WHERE d.project_id=$1`, projectID, firstHash, retryHash, bobHash)

	history := func(token string) []map[string]any {
		t.Helper()
		res := request(token)
		var body struct{ Items []map[string]any }
		if res.Code != http.StatusOK || res.Header().Get("Cache-Control") != "no-store" ||
			json.Unmarshal(res.Body.Bytes(), &body) != nil || body.Items == nil {
			t.Fatalf("invalid history response: %d %s", res.Code, res.Body)
		}
		return body.Items
	}
	want := []map[string]any{
		{"projectId": projectID, "pr": float64(17), "headSha": "head17", "mergeSha": "merge17",
			"amount": "50000000", "reason": "fix", "status": "confirmed", "recipient": wallet,
			"contract": contract, "symbol": "CF-Lab@jean", "txHash": retryHash, "attempt": "confirmed"},
		{"projectId": projectID, "pr": float64(17), "headSha": "head17", "mergeSha": "merge17",
			"amount": "50000000", "reason": "fix", "status": "confirmed", "recipient": wallet,
			"contract": contract, "symbol": "CF-Lab@jean", "txHash": firstHash, "attempt": "reverted"},
		{"projectId": projectID, "pr": float64(18), "headSha": "head18", "mergeSha": "merge18",
			"amount": "0", "reason": "docs", "status": "no_reward", "recipient": nil,
			"contract": contract, "symbol": "CF-Lab@jean", "txHash": nil, "attempt": nil},
		{"projectId": projectID, "pr": float64(21), "headSha": "head21", "mergeSha": "merge21",
			"amount": "1000000", "reason": "tests", "status": "merged", "recipient": wallet,
			"contract": contract, "symbol": "CF-Lab@jean", "txHash": nil, "attempt": nil},
	}
	if got := history(alice.Token); !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected Alice history: %v", got)
	}
	if got := history(bob.Token); len(got) != 1 || got[0]["pr"] != float64(19) ||
		got[0]["txHash"] != bobHash || got[0]["attempt"] != "submitted" {
		t.Fatalf("unexpected Bob history: %v", got)
	}
	if got := history(owner.Token); len(got) != 0 {
		t.Fatalf("owner can see other authors: %v", got)
	}
}
