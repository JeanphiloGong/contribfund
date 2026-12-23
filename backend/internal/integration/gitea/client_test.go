package gitea

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestExistingRepository(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/repos/jean/cf-lab" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `{"id":42,"full_name":"jean/cf-lab","description":"ContribFund project p1","private":false}`)
	}))
	defer server.Close()
	c := Client{BaseURL: server.URL, HTTP: server.Client()}
	repo, err := c.GetOrCreateProjectRepository(t.Context(), "jean", "cf-lab", "p1")
	if err != nil || repo.ID != 42 {
		t.Fatalf("repo=%v err=%v", repo, err)
	}
	_, err = c.GetOrCreateProjectRepository(t.Context(), "jean", "cf-lab", "p2")
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict expected, got %v", err)
	}
}

func TestCreateProjectRepository(t *testing.T) {
	for _, status := range []int{201, 409, 422} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			const repoJSON = `{"id":42,"full_name":"jean/cf-lab","description":"ContribFund project p1","private":false}`
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "token test" {
					t.Error("missing service token")
				}
				switch n := calls.Add(1); n {
				case 1, 3:
					if r.Method != "GET" || r.URL.Path != "/api/v1/repos/jean/cf-lab" {
						t.Errorf("unexpected lookup: %s %s", r.Method, r.URL.Path)
					}
					if n == 1 {
						w.WriteHeader(404)
						return
					}
				case 2:
					if r.Method != "POST" || r.URL.Path != "/api/v1/admin/users/jean/repos" {
						t.Errorf("unexpected creation: %s %s", r.Method, r.URL.Path)
					}
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["name"] != "cf-lab" || body["description"] != "ContribFund project p1" || body["auto_init"] != true || body["private"] != false {
						t.Errorf("unexpected creation body: %v, err=%v", body, err)
					}
					w.WriteHeader(status)
					if status != 201 {
						return
					}
				}
				fmt.Fprint(w, repoJSON)
			}))
			defer server.Close()
			c := Client{BaseURL: server.URL, Token: "test", HTTP: server.Client()}
			repo, err := c.GetOrCreateProjectRepository(t.Context(), "jean", "cf-lab", "p1")
			wantCalls := int32(3)
			if status == 201 {
				wantCalls = 2
			}
			if err != nil || repo.ID != 42 || calls.Load() != wantCalls {
				t.Fatalf("repo=%v err=%v calls=%d", repo, err, calls.Load())
			}
		})
	}
}

func TestDiffSizeLimit(t *testing.T) {
	const path = "/repos/jean/CF-Lab/pulls/"
	text := strings.Repeat("x", 2<<20)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, text)
		if r.URL.Path == "/api/v1"+path+"2.diff" {
			fmt.Fprint(w, "x")
		}
	}))
	defer server.Close()
	c := Client{BaseURL: server.URL, HTTP: server.Client()}
	var diff string
	if err := c.DoRequest(t.Context(), http.MethodGet, path+"1.diff", "", nil, &diff); err != nil || diff != text {
		t.Fatalf("expected complete 2 MiB diff, got %d bytes, err=%v", len(diff), err)
	}
	diff = ""
	if err := c.DoRequest(t.Context(), http.MethodGet, path+"2.diff", "", nil, &diff); err == nil || diff != "" {
		t.Fatalf("expected oversized diff to be rejected, got %d bytes, err=%v", len(diff), err)
	}
}
