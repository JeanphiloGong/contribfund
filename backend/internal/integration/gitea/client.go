package gitea

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

var ErrMissing = errors.New("gitea resource not found")
var ErrConflict = errors.New("gitea resource conflict")

type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

type Repository struct {
	ID            int64  `json:"id"`
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	Description   string `json:"description"`
	Private       bool   `json:"private"`
}

type PullRequest struct {
	Number    int64  `json:"number"`
	Title     string `json:"title"`
	Merged    bool   `json:"merged"`
	Mergeable bool   `json:"mergeable"`
	State     string `json:"state"`
	MergeSHA  string `json:"merge_commit_sha"`
	Author    struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	} `json:"user"`
	Base struct {
		Ref  string     `json:"ref"`
		Repo Repository `json:"repo"`
	} `json:"base"`
}

func (c Client) Request(ctx context.Context, method, path, actor string, data any, result any) error {
	var body io.Reader
	if data != nil {
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+"/api/v1"+path, body)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "token "+c.Token)
	request.Header.Set("Content-Type", "application/json")
	if actor != "" {
		request.Header.Set("Sudo", actor)
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case 404:
		return ErrMissing
	case 409, 422:
		return ErrConflict
	}
	if response.StatusCode/100 != 2 {
		return fmt.Errorf("gitea %s returned %d", method, response.StatusCode)
	}
	if result == nil {
		return nil
	}
	if text, ok := result.(*string); ok {
		raw, err := io.ReadAll(io.LimitReader(response.Body, 2<<20|1))
		if err != nil {
			return err
		}
		if len(raw) > 2<<20 {
			return errors.New("gitea response exceeds 2 MiB")
		}
		*text = string(raw)
		return nil
	}
	return json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(result)
}

func RepoPath(owner, name string) string {
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

func (c Client) EnsureRepository(ctx context.Context, owner, name, projectID string) (Repository, error) {
	var repo Repository
	marker := "ContribFund project " + projectID
	path := RepoPath(owner, name)
	err := c.Request(ctx, http.MethodGet, path, "", nil, &repo)
	if errors.Is(err, ErrMissing) {
		err = c.Request(ctx, http.MethodPost, "/admin/users/"+url.PathEscape(owner)+"/repos", "",
			map[string]any{"name": name, "description": marker, "auto_init": true, "private": false}, &repo)
		if errors.Is(err, ErrConflict) {
			err = c.Request(ctx, http.MethodGet, path, "", nil, &repo)
		}
	}
	if err != nil {
		return Repository{}, err
	}
	if repo.ID <= 0 || !strings.EqualFold(repo.FullName, owner+"/"+name) || repo.Description != marker || repo.Private {
		return Repository{}, ErrConflict
	}
	return repo, nil
}
