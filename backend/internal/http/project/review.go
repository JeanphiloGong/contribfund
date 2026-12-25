package projecthttp

import (
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/go-chi/chi/v5"
)

func (h Handler) ReviewPull(w http.ResponseWriter, r *http.Request) {
	p, ok := h.find(w, r)
	if !ok {
		return
	}
	if p.Repository == nil {
		fail(w, 409, "REPOSITORY_NOT_READY")
		return
	}

	var in struct {
		HeadSHA string `json:"headSha"`
		Event   string `json:"event"`
		Body    string `json:"body"`
		Path    string `json:"path"`
		Side    string `json:"side"`
		Line    *int64 `json:"line"`
	}
	if !h.input(w, r, &in) {
		return
	}
	n, err := strconv.ParseInt(chi.URLParam(r, "pr"), 10, 64)
	in.Body = strings.TrimSpace(in.Body)
	validEvent := in.Event == "COMMENT" || in.Event == "APPROVED" || in.Event == "REQUEST_CHANGES"
	if err != nil || n < 1 || in.HeadSHA == "" || !validEvent || (in.Event != "APPROVED" && in.Body == "") {
		fail(w, 422, "INVALID_REVIEW")
		return
	}
	data := map[string]any{"event": in.Event, "commit_id": in.HeadSHA}
	if in.Path != "" || in.Side != "" || in.Line != nil {
		if in.Event != "COMMENT" || in.Path == "." || !fs.ValidPath(in.Path) ||
			in.Line == nil || *in.Line < 1 || (in.Side != "old" && in.Side != "new") {
			fail(w, 422, "INVALID_REVIEW")
			return
		}
		data["comments"] = []map[string]any{{"path": in.Path, "body": in.Body, in.Side + "_position": *in.Line}}
	} else {
		data["body"] = in.Body
	}

	ctx := r.Context()
	user, _ := identityhttp.AuthenticatedUserFromContext(ctx)
	repoPath := gitea.RepositoryAPIPath(p.Owner, p.Name)
	path := repoPath + "/pulls/" + strconv.FormatInt(n, 10)
	var repo gitea.Repository
	var pr gitea.PullRequest
	if err := h.Git.DoRequest(ctx, http.MethodGet, repoPath, user.GiteaLogin, nil, &repo); err != nil {
		fail(w, 502, "GITEA_UNAVAILABLE")
		return
	}
	if repo.ID != *p.Repository {
		fail(w, 409, "REVIEW_STALE")
		return
	}
	if err := h.Git.DoRequest(ctx, http.MethodGet, path, user.GiteaLogin, nil, &pr); err != nil {
		fail(w, 502, "GITEA_UNAVAILABLE")
		return
	}
	if pr.Base.Repo.ID != repo.ID || pr.Base.Ref != repo.DefaultBranch ||
		pr.Number != n || pr.Merged || pr.State != "open" || pr.Head.SHA != in.HeadSHA {
		fail(w, 409, "REVIEW_STALE")
		return
	}
	if in.Event != "COMMENT" && strconv.FormatInt(pr.Author.ID, 10) == user.GiteaUserID {
		fail(w, 422, "SELF_REVIEW")
		return
	}

	var result struct {
		ID            int64  `json:"id"`
		State         string `json:"state"`
		CommitID      string `json:"commit_id"`
		CommentsCount int    `json:"comments_count"`
	}
	if err := h.Git.DoRequest(ctx, http.MethodPost, path+"/reviews", user.GiteaLogin, data, &result); err != nil {
		fail(w, 502, "REVIEW_NOT_CONFIRMED")
		return
	}
	send(w, 200, result)
}
