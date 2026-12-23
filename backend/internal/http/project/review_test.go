package projecthttp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/go-chi/chi/v5"
)

func testReviewPull(t *testing.T, h Handler, projectID, owner, other string) {
	const repo = "/api/v1/repos/jean/CF-Lab"
	const pull = `{"number":17,"state":"open","user":{"id":18},"head":{"sha":"abc"},"base":{"ref":"trunk","repo":{"id":42}}}`
	var writes atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + repo:
			w.Write([]byte(`{"id":42,"default_branch":"trunk"}`))
		case "GET " + repo + "/pulls/17":
			w.Write([]byte(pull))
		case "GET " + repo + "/pulls/18":
			w.Write([]byte(`{"number":18,"state":"open","user":{"id":17},"head":{"sha":"abc"},"base":{"ref":"trunk","repo":{"id":42}}}`))
		case "GET " + repo + "/pulls/19":
			w.WriteHeader(http.StatusNotFound)
		case "POST " + repo + "/pulls/17/reviews":
			writes.Add(1)
			if r.Header.Get("Sudo") != "jean" {
				t.Error("expected review by session user jean")
			}
			var data struct {
				Commit      string `json:"commit_id"`
				Event, Body string
				Comments    []struct {
					Path, Body string
					Old        int `json:"old_position"`
					New        int `json:"new_position"`
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil || data.Commit != "abc" {
				t.Errorf("review commit=%q err=%v", data.Commit, err)
			}
			if data.Body == "offline" {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			if len(data.Comments) != 0 {
				c := data.Comments[0]
				if len(data.Comments) != 1 || data.Body != "" || c.Path != "test.go" ||
					!(c.Body == "before" && c.Old == 2 && c.New == 0 || c.Body == "after" && c.Old == 0 && c.New == 3) {
					t.Errorf("unexpected line review: %+v", data)
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"id": 1, "state": data.Event, "commit_id": data.Commit, "comments_count": len(data.Comments)})
		default:
			t.Errorf("unexpected Gitea request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer remote.Close()
	h.Git = gitea.Client{BaseURL: remote.URL, HTTP: remote.Client()}
	router := chi.NewRouter()
	router.With(identityhttp.RequireAuthenticatedSession(identity.NewStore(h.Pool), time.Now)).
		Post("/api/v1/projects/{project_id}/pulls/{pr}/reviews", h.ReviewPull)

	check := func(token, origin, number, input string, status int, want string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+projectID+"/pulls/"+number+"/reviews", strings.NewReader(input))
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: token})
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("Sudo", "other")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status || !strings.Contains(res.Body.String(), want) {
			t.Fatalf("%s %s: got %d %s", number, input, res.Code, res.Body)
		}
	}
	const approve = `{"headSha":"abc","event":"APPROVED"}`
	const changes = `{"headSha":"abc","event":"REQUEST_CHANGES","body":"fix"}`
	check("", h.Origin, "17", approve, 401, "")
	check(other, h.Origin, "17", approve, 404, "PROJECT_NOT_FOUND")
	check(owner, "https://untrusted.invalid", "17", approve, 403, "ORIGIN_DENIED")
	check(owner, h.Origin, "0", approve, 422, "INVALID_REVIEW")
	check(owner, h.Origin, "17", `{"headSha":"old","event":"APPROVED"}`, 409, "REVIEW_STALE")
	check(owner, h.Origin, "18", approve, 422, "SELF_REVIEW")
	check(owner, h.Origin, "18", changes, 422, "SELF_REVIEW")
	check(owner, h.Origin, "19", approve, 502, "GITEA_UNAVAILABLE")
	for _, body := range []string{
		`{"headSha":"abc","event":"COMMENT","body":" "}`,
		`{"headSha":"abc","event":"REQUEST_CHANGES"}`,
		`{"headSha":"abc","event":"COMMENT","body":"x","line":0}`,
		`{"headSha":"abc","event":"COMMENT","body":"x","side":"old","path":"test.go"}`,
		`{"headSha":"abc","event":"COMMENT","body":"x","side":"new","path":"../test.go","line":1}`,
		`{"headSha":"abc","event":"APPROVED","side":"old","path":"test.go","line":1}`,
	} {
		check(owner, h.Origin, "17", body, 422, "INVALID_REVIEW")
	}
	if writes.Load() != 0 {
		t.Fatal("sent a rejected review to Gitea")
	}
	check(owner, h.Origin, "17", `{"headSha":"abc","event":"COMMENT","body":"before","path":"test.go","side":"old","line":2}`, 200, `"comments_count":1`)
	check(owner, h.Origin, "17", `{"headSha":"abc","event":"COMMENT","body":"after","path":"test.go","side":"new","line":3}`, 200, `"comments_count":1`)
	check(owner, h.Origin, "17", changes, 200, `"state":"REQUEST_CHANGES"`)
	check(owner, h.Origin, "17", approve, 200, `"state":"APPROVED"`)
	check(owner, h.Origin, "17", `{"headSha":"abc","event":"COMMENT","body":"offline"}`, 502, "REVIEW_NOT_CONFIRMED")
	if writes.Load() != 5 {
		t.Fatal("expected one attempt per review")
	}
}
