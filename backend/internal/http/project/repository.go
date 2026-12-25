package projecthttp

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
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
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	path := gitea.RepositoryAPIPath(p.Owner, p.Name)
	var remote gitea.Repository
	if err := h.Git.DoRequest(r.Context(), http.MethodGet, path, user.GiteaLogin, nil, &remote); err != nil {
		fail(w, 502, "GITEA_UNAVAILABLE")
		return
	}
	if remote.ID != *p.Repository {
		fail(w, 409, "REPOSITORY_MISMATCH")
		return
	}
	query := r.URL.Query()
	switch query.Get("view") {
	case "info":
		send(w, 200, remote)
	case "":
		segments := strings.Split(query.Get("path"), "/")
		for i, segment := range segments {
			if segment == "." || segment == ".." || strings.Contains(segment, "%") {
				fail(w, 400, "INVALID_REPOSITORY_PATH")
				return
			}
			segments[i] = url.PathEscape(segment)
		}
		var content json.RawMessage
		contentPath := path + "/contents/" + strings.Join(segments, "/")
		if err := h.Git.DoRequest(r.Context(), http.MethodGet, contentPath, user.GiteaLogin, nil, &content); err != nil {
			fail(w, 502, "CONTENTS_UNAVAILABLE")
			return
		}
		send(w, 200, content)
	case "pulls":
		var pulls []gitea.PullRequest
		if err := h.Git.DoRequest(r.Context(), http.MethodGet, path+"/pulls?state=all&limit=50", user.GiteaLogin, nil, &pulls); err != nil {
			fail(w, 502, "GITEA_UNAVAILABLE")
			return
		}
		send(w, 200, map[string]any{"pulls": pulls})
	case "diff":
		pr, err := strconv.ParseInt(query.Get("pr"), 10, 64)
		if err != nil || pr < 1 {
			fail(w, 400, "INVALID_PULL_REQUEST")
			return
		}
		var diff string
		if err := h.Git.DoRequest(r.Context(), http.MethodGet, path+"/pulls/"+strconv.FormatInt(pr, 10)+".diff", user.GiteaLogin, nil, &diff); err != nil {
			fail(w, 502, "DIFF_UNAVAILABLE")
			return
		}
		send(w, 200, map[string]any{"diff": diff})
	default:
		fail(w, 400, "INVALID_VIEW")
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
	if strings.TrimSpace(in.Head) == "" || strings.TrimSpace(in.Title) == "" || strings.Contains(in.Head, ":") {
		fail(w, 422, "INVALID_PULL_REQUEST")
		return
	}
	path := gitea.RepositoryAPIPath(p.Owner, p.Name)
	var repo gitea.Repository
	var pr gitea.PullRequest
	if err := h.Git.DoRequest(r.Context(), http.MethodGet, path, user.GiteaLogin, nil, &repo); err != nil {
		fail(w, 502, "GITEA_UNAVAILABLE")
		return
	}
	if repo.ID != *p.Repository {
		fail(w, 409, "REPOSITORY_MISMATCH")
		return
	}
	if err := h.Git.DoRequest(r.Context(), http.MethodPost, path+"/pulls", user.GiteaLogin,
		map[string]string{"title": in.Title, "head": in.Head, "base": repo.DefaultBranch}, &pr); err != nil {
		fail(w, 422, "PULL_REQUEST_CREATE_FAILED")
		return
	}
	send(w, 201, pr)
}
