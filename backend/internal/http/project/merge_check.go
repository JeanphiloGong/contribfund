package projecthttp

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/go-chi/chi/v5"
)

type mergeCheck struct {
	Base      string `json:"-"`
	Head      string `json:"headSha"`
	Author    int64  `json:"authorId"`
	Mergeable bool   `json:"mergeable"`
	Allowed   bool   `json:"canMerge"`
	CI        string `json:"ci"`
	Required  int    `json:"requiredApprovals"`
	Approved  int    `json:"approvals"`
}

func (c mergeCheck) ready() bool {
	return c.Mergeable && c.Allowed && (c.CI == "passed" || c.CI == "not_required") && c.Approved >= c.Required
}

func (h Handler) inspectMerge(ctx context.Context, p projectRecord, n int64, head, actor string) (mergeCheck, error) {
	var c mergeCheck
	path := gitea.RepositoryAPIPath(p.Owner, p.Name)
	pull := path + "/pulls/" + strconv.FormatInt(n, 10)
	var repo gitea.Repository
	var pr struct {
		gitea.PullRequest
		Mergeable bool `json:"mergeable"`
		Draft     bool `json:"draft"`
	}
	if err := h.Git.DoRequest(ctx, http.MethodGet, path, actor, nil, &repo); err != nil {
		return c, err
	}
	if repo.ID != *p.Repository || repo.DefaultBranch == "" {
		return c, nil
	}
	if err := h.Git.DoRequest(ctx, http.MethodGet, pull, actor, nil, &pr); err != nil {
		return c, err
	}
	if pr.Base.Repo.ID != repo.ID ||
		pr.Base.Ref != repo.DefaultBranch || pr.Number != n || pr.Author.ID <= 0 ||
		pr.State != "open" || pr.Merged || pr.Head.SHA != head {
		return c, nil
	}
	c.Base = repo.DefaultBranch
	c.Head, c.Author, c.Mergeable = head, pr.Author.ID, pr.Mergeable && !pr.Draft
	var branch struct {
		Name     string   `json:"name"`
		Allowed  bool     `json:"user_can_merge"`
		Checks   bool     `json:"enable_status_check"`
		Contexts []string `json:"status_check_contexts"`
		Required int      `json:"required_approvals"`
	}
	if err := h.Git.DoRequest(ctx, http.MethodGet, path+"/branches/"+url.PathEscape(repo.DefaultBranch), actor, nil, &branch); err != nil {
		return c, err
	}
	c.Allowed = branch.Name == repo.DefaultBranch && branch.Allowed
	c.Required = branch.Required
	c.CI = "not_required"
	if branch.Checks {
		var result struct {
			Statuses []struct{ Context, Status string }
		}
		if err := h.Git.DoRequest(ctx, http.MethodGet, path+"/commits/"+url.PathEscape(head)+"/status?limit=50", actor, nil, &result); err != nil {
			return c, err
		}
		latest := make(map[string]string)
		for _, s := range result.Statuses {
			latest[s.Context] = s.Status
		}
		c.CI = "passed"
		if len(branch.Contexts) == 0 {
			c.CI = "unknown"
		}
		for _, name := range branch.Contexts {
			if name == "" || strings.ContainsAny(name, "*?[]{}") {
				c.CI = "unknown"
				break
			}
			switch latest[name] {
			case "success":
			case "failure", "error":
				c.CI = "failed"
			default:
				if c.CI != "failed" {
					c.CI = "waiting"
				}
			}
		}
	}
	if c.Required > 0 {
		reviewers := make(map[int64]bool)
		for page := 1; ; page++ {
			var reviews []struct {
				User                       struct{ ID int64 } `json:"user"`
				Commit                     string             `json:"commit_id"`
				State                      string
				Official, Stale, Dismissed bool
			}
			if err := h.Git.DoRequest(ctx, http.MethodGet, pull+"/reviews?limit=50&page="+strconv.Itoa(page), actor, nil, &reviews); err != nil {
				return c, err
			}
			if len(reviews) == 0 {
				break
			}
			for _, r := range reviews {
				if r.User.ID > 0 && r.Official && !r.Dismissed && !r.Stale && r.Commit == head && r.State == "APPROVED" {
					reviewers[r.User.ID] = true
				}
			}
		}
		c.Approved = len(reviewers)
	}
	return c, nil
}

func (h Handler) MergeCheck(w http.ResponseWriter, r *http.Request) {
	p, ok := h.find(w, r)
	if !ok {
		return
	}
	n, err := strconv.ParseInt(chi.URLParam(r, "pr"), 10, 64)
	head := r.URL.Query().Get("headSha")
	if err != nil || n < 1 || head == "" {
		fail(w, 400, "INVALID_PULL_REQUEST")
		return
	}
	if p.Repository == nil {
		fail(w, 409, "REPOSITORY_NOT_READY")
		return
	}
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	c, err := h.inspectMerge(r.Context(), p, n, head, user.GiteaLogin)
	if err != nil {
		fail(w, 502, "GITEA_UNAVAILABLE")
		return
	}
	if c.Head == "" {
		fail(w, 409, "REVIEW_STALE")
		return
	}
	send(w, 200, map[string]any{"ready": c.ready(), "checks": c})
}
