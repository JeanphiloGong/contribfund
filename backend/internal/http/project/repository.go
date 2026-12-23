package projecthttp

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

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
	path := gitea.RepositoryAPIPath(p.Owner, p.Name)
	var remote gitea.Repository
	if err := h.Git.DoRequest(r.Context(), http.MethodGet, path, nil, &remote); err != nil {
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
		if err := h.Git.DoRequest(r.Context(), http.MethodGet, contentPath, nil, &content); err != nil {
			fail(w, 502, "CONTENTS_UNAVAILABLE")
			return
		}
		send(w, 200, content)
	default:
		fail(w, 400, "INVALID_VIEW")
	}
}
