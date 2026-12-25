package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestVerifyMerge(t *testing.T) {
	db := os.Getenv("MERGE_TEST_DATABASE_URL")
	if db == "" {
		t.Skip("requires a disposable PostgreSQL database with migrations 000002–000006")
	}
	const decision = "11111111-1111-4111-8111-111111111111"
	const head = "1234567890123456789012345678901234567890"
	const sha = "abababababababababababababababababababab"
	const key = "423ea8ead5859bc830656752d2fef8e976a171d31396607e469c8cddde64aabd"
	setup := exec.CommandContext(t.Context(), "psql", "-Xq", "-v", "ON_ERROR_STOP=1", db,
		"-v", "id="+decision, "-v", "head="+head)
	setup.Stdin = strings.NewReader(`
SELECT current_database()='cf_merge_test' AND inet_server_addr() IS NULL
    AND NOT EXISTS (SELECT FROM users) AS fresh \gset
\if :fresh
BEGIN;
INSERT INTO users(user_id,gitea_user_id,gitea_login,created_at,updated_at)
VALUES(gen_random_uuid(),1,'jean',now(),now()) RETURNING user_id \gset
INSERT INTO projects(project_id,owner_id,gitea_owner,name,description,gitea_repository_id,idempotency_key,request_hash)
VALUES(gen_random_uuid(),:'user_id','jean','lab','',7,'test','hash') RETURNING project_id \gset
INSERT INTO reward_decisions(decision_id,project_id,pr_number,head_sha,reviewer_id,recipient_id,amount,reason,status)
VALUES(:'id',:'project_id',17,:'head',:'user_id',9,0,'format','merging');
COMMIT;
\else
DO $$ BEGIN RAISE EXCEPTION 'requires an empty local cf_merge_test database'; END $$;
\endif`)
	if out, err := setup.CombinedOutput(); err != nil {
		t.Fatalf("expected a fresh local cf_merge_test database: %s: %v", out, err)
	}

	const pull = `{"number":17,"merged":true,"head":{"sha":"` + head + `"},"user":{"id":9},
		"base":{"ref":"main","repo":{"id":7}},"merge_commit_sha":"` + sha + `"}`
	const repo = `{"id":7,"default_branch":"main"}`
	const commit = `{"sha":"` + sha + `"}`
	for _, tc := range []struct {
		name, id, repository, pr, revision string
		valid                              bool
	}{
		{"verified", decision, repo, pull, commit, true},
		{"replay", decision, repo, pull, commit, true},
		{"no decision", "22222222-2222-4222-8222-222222222222", repo, pull, commit, false},
		{"wrong repository", decision, strings.Replace(repo, "7", "8", 1), pull, commit, false},
		{"wrong PR", decision, repo, strings.Replace(pull, "17", "18", 1), commit, false},
		{"unmerged", decision, repo, strings.Replace(pull, "true", "false", 1), commit, false},
		{"new head", decision, repo, strings.Replace(pull, head, sha, 1), commit, false},
		{"wrong author", decision, repo, strings.Replace(pull, `"id":9`, `"id":8`, 1), commit, false},
		{"other branch", decision, repo, strings.Replace(pull, "main", "dev", 1), commit, false},
		{"wrong base repo", decision, repo, strings.Replace(pull, `"id":7`, `"id":8`, 1), commit, false},
		{"missing merge SHA", decision, repo, strings.Replace(pull, sha, "", 1), commit, false},
		{"different commit", decision, repo, pull, `{"sha":"` + head + `"}`, false},
		{"commit unavailable", decision, repo, pull, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || tc.id != decision {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				switch r.URL.Path {
				case "/api/v1/repos/jean/lab":
					fmt.Fprint(w, tc.repository)
				case "/api/v1/repos/jean/lab/pulls/17":
					fmt.Fprint(w, tc.pr)
				case "/api/v1/repos/jean/lab/git/commits/" + sha:
					if tc.revision == "" {
						http.NotFound(w, r)
						return
					}
					fmt.Fprint(w, tc.revision)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			cmd := exec.CommandContext(t.Context(), "../../scripts/verify-merge.sh")
			cmd.Env = append(os.Environ(), "NO_PROXY=127.0.0.1", "no_proxy=127.0.0.1", "LAB_DB="+db, "GITEA="+server.URL, "DECISION_ID="+tc.id)
			out, err := cmd.Output()
			if !tc.valid {
				if err == nil || len(out) > 0 {
					t.Fatalf("unexpected evidence: %s", out)
				}
				return
			}
			want := "DECISION_ID=" + decision + "\nHEAD_SHA=" + head + "\nAUTHOR_ID=9\nMERGE_SHA=" + sha + "\nKEY_HEX=" + key + "\n"
			if err != nil || string(out) != want {
				t.Fatalf("evidence %q, error %v", out, err)
			}
		})
	}
}
