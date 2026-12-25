package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestRegisterContribution(t *testing.T) {
	dsn := os.Getenv("CONTRIBUTION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires an empty local cf_contribution_test database with migrations 000002–000007")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	var fresh bool
	err = db.QueryRow(ctx, `SELECT current_database()='cf_contribution_test'
        AND inet_server_addr() IS NULL AND NOT EXISTS (SELECT FROM users)`).Scan(&fresh)
	if err != nil || !fresh {
		t.Fatalf("expected an empty local cf_contribution_test database: %v", err)
	}
	_, err = db.Exec(ctx, `
INSERT INTO users(user_id,gitea_user_id,gitea_login,created_at,updated_at)
VALUES(gen_random_uuid(),1,'jean',now(),now());
INSERT INTO projects(project_id,owner_id,gitea_owner,name,description,gitea_repository_id,idempotency_key,request_hash)
SELECT gen_random_uuid(),user_id,'jean','lab','',7,'test','hash' FROM users;
INSERT INTO reward_decisions(decision_id,project_id,pr_number,head_sha,reviewer_id,
    recipient_id,recipient,amount,reason,status,reserve_tx_hash)
SELECT gen_random_uuid(),project_id,n,repeat('a',40),owner_id,9,
       CASE WHEN n<>17 THEN '0x'||repeat('a',40) END,
       CASE WHEN n=17 THEN 0 ELSE 50000000 END,'review','merging',
       CASE WHEN n<>17 THEN '0x'||lpad(n::text,64,'0') END
FROM projects CROSS JOIN generate_series(17,20) n`)
	if err != nil {
		t.Fatal(err)
	}

	// PRs 18 and 19 claim the same merge. PR 20 changed after review.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/jean/lab")
		switch {
		case path == "":
			fmt.Fprint(w, `{"id":7,"default_branch":"main"}`)
		case strings.HasPrefix(path, "/pulls/"):
			pr := strings.TrimPrefix(path, "/pulls/")
			head, merge := "a", "b"
			if pr == "17" {
				merge = "c"
			}
			if pr == "20" {
				head = "d"
			}
			fmt.Fprintf(w, `{"number":%s,"merged":true,"head":{"sha":"%s"},"user":{"id":9},
                "base":{"ref":"main","repo":{"id":7}},"merge_commit_sha":"%s"}`,
				pr, strings.Repeat(head, 40), strings.Repeat(merge, 40))
		case strings.HasPrefix(path, "/git/commits/"):
			fmt.Fprintf(w, `{"sha":%q}`, strings.TrimPrefix(path, "/git/commits/"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	register := func(pr int) *exec.Cmd {
		t.Helper()
		var id string
		if err := db.QueryRow(ctx, "SELECT decision_id::text FROM reward_decisions WHERE pr_number=$1", pr).Scan(&id); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, "../../scripts/verify-merge.sh", "--register")
		cmd.Env = append(os.Environ(), "NO_PROXY=127.0.0.1", "no_proxy=127.0.0.1",
			"LAB_DB="+dsn, "GITEA="+server.URL, "DECISION_ID="+id)
		return cmd
	}
	if out, err := register(17).CombinedOutput(); err != nil || len(out) == 0 {
		t.Fatalf("zero reward: %s %v", out, err)
	}
	if out, err := register(17).CombinedOutput(); err != nil || len(out) != 0 {
		t.Fatalf("replay: %s %v", out, err)
	}

	// Make both commands reach the UPDATE before either can finish.
	first, second := register(18), register(18)
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var id string
	if err := tx.QueryRow(ctx, "SELECT decision_id::text FROM reward_decisions WHERE pr_number=18 FOR UPDATE").Scan(&id); err != nil {
		t.Fatal(err)
	}
	var a, b bytes.Buffer
	first.Stdout, second.Stdout = &a, &b
	first.Stderr, second.Stderr = os.Stderr, os.Stderr
	for _, cmd := range []*exec.Cmd{first, second} {
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
	}
	for {
		var waiting int
		if _, err := tx.Exec(ctx, "SELECT pg_stat_clear_snapshot()"); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
            WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%UPDATE reward_decisions%'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []*exec.Cmd{first, second} {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	if a.String()+b.String() != id+"\n" {
		t.Fatalf("expected a single insert, got %q and %q", a.String(), b.String())
	}
	if out, err := register(19).CombinedOutput(); err == nil || !bytes.Contains(out, []byte("one_contribution_per_merge")) {
		t.Fatalf("merge key conflict: %s %v", out, err)
	}
	if out, err := register(20).CombinedOutput(); err == nil || !bytes.Contains(out, []byte("PR does not match")) {
		t.Fatalf("changed head: %s %v", out, err)
	}
	var correct bool
	err = db.QueryRow(ctx, `SELECT
        (SELECT array_agg(status ORDER BY pr_number) FROM reward_decisions) = ARRAY['no_reward','merged','merging','merging']
        AND (SELECT count(*) FROM contributions)=2
        AND EXISTS (SELECT FROM contributions WHERE decision_id=$1 AND merge_sha=repeat('b',40) AND octet_length(merge_key)=32)
        AND (SELECT reserve_tx_hash FROM reward_decisions WHERE decision_id=$1)='0x'||lpad('18',64,'0')
        AND NOT EXISTS (SELECT FROM reward_attempts)`, id).Scan(&correct)
	if err != nil || !correct {
		t.Fatalf("incorrect contribution or reward state: %v", err)
	}
}
