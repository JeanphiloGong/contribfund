package projecthttp

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/go-chi/chi/v5"
)

func (h Handler) Repository(w http.ResponseWriter, r *http.Request) {
	p, ok := h.find(w, r)
	if !ok {
		return
	}
	if p.Repository == nil {
		fail(w, 409, "REPOSITORY_NOT_READY")
		return
	}
	path := gitea.RepoPath(p.Owner, p.Slug)
	switch r.URL.Query().Get("view") {
	case "pulls":
		var pulls []gitea.PullRequest
		if err := h.Git.Request(r.Context(), http.MethodGet, path+"/pulls?state=all&limit=50", "", nil, &pulls); err != nil {
			fail(w, 502, "GITEA_UNAVAILABLE")
			return
		}
		send(w, 200, map[string]any{"pulls": pulls})
	case "diff":
		pr, err := strconv.ParseInt(r.URL.Query().Get("pr"), 10, 64)
		if err != nil || pr < 1 {
			fail(w, 400, "INVALID_PULL_REQUEST")
			return
		}
		var diff string
		if err := h.Git.Request(r.Context(), http.MethodGet, path+"/pulls/"+strconv.FormatInt(pr, 10)+".diff", "", nil, &diff); err != nil {
			fail(w, 502, "DIFF_UNAVAILABLE")
			return
		}
		send(w, 200, map[string]any{"diff": diff})
	default:
		segments := strings.Split(r.URL.Query().Get("path"), "/")
		for i, segment := range segments {
			if segment == "." || segment == ".." || strings.Contains(segment, "%") {
				fail(w, 400, "INVALID_REPOSITORY_PATH")
				return
			}
			segments[i] = url.PathEscape(segment)
		}
		var content any
		if err := h.Git.Request(r.Context(), http.MethodGet, path+"/contents/"+strings.Join(segments, "/"), "", nil, &content); err != nil {
			fail(w, 502, "CONTENTS_UNAVAILABLE")
			return
		}
		send(w, 200, content)
	}
}

func (h Handler) OpenPull(w http.ResponseWriter, r *http.Request) {
	p, ok := h.find(w, r)
	if !ok {
		return
	}
	if p.Repository == nil {
		fail(w, 409, "REPOSITORY_NOT_READY")
		return
	}
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	var in struct {
		Head  string `json:"head"`
		Title string `json:"title"`
	}
	if !h.input(w, r, &in) {
		return
	}
	if in.Head == "" || in.Title == "" || strings.Contains(in.Head, ":") {
		fail(w, 422, "INVALID_PULL_REQUEST")
		return
	}
	path := gitea.RepoPath(p.Owner, p.Slug)
	var repo gitea.Repository
	var pr gitea.PullRequest
	if err := h.Git.Request(r.Context(), http.MethodGet, path, "", nil, &repo); err != nil {
		fail(w, 502, "GITEA_UNAVAILABLE")
		return
	}
	if err := h.Git.Request(r.Context(), http.MethodPost, path+"/pulls", user.GiteaLogin,
		map[string]string{"title": in.Title, "head": in.Head, "base": repo.DefaultBranch}, &pr); err != nil {
		fail(w, 422, "PULL_REQUEST_CREATE_FAILED")
		return
	}
	send(w, 201, pr)
}

func (h Handler) MergePull(w http.ResponseWriter, r *http.Request) {
	p, ok := h.find(w, r)
	if !ok {
		return
	}
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	if user.ID != p.OwnerID {
		fail(w, 403, "PROJECT_ACCESS_DENIED")
		return
	}
	if p.Repository == nil {
		fail(w, 409, "REPOSITORY_NOT_READY")
		return
	}
	var empty struct{}
	if !h.input(w, r, &empty) {
		return
	}
	pr, err := strconv.ParseInt(chi.URLParam(r, "pr"), 10, 64)
	if err != nil || pr < 1 {
		fail(w, 400, "INVALID_PULL_REQUEST")
		return
	}
	path := gitea.RepoPath(p.Owner, p.Slug) + "/pulls/" + strconv.FormatInt(pr, 10) + "/merge"
	if err := h.Git.Request(r.Context(), http.MethodPost, path, user.GiteaLogin, map[string]string{"Do": "merge"}, nil); err != nil {
		fail(w, 422, "PULL_REQUEST_MERGE_FAILED")
		return
	}
	w.WriteHeader(204)
}
