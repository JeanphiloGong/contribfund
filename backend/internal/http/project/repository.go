package projecthttp

import (
	"net/http"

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
	switch r.URL.Query().Get("view") {
	case "info":
		send(w, 200, remote)
	default:
		fail(w, 400, "INVALID_VIEW")
	}
}
