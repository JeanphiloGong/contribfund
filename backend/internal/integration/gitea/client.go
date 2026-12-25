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
	Head struct {
		SHA string `json:"sha"`
	} `json:"head"`
	Number   int64  `json:"number"`
	Title    string `json:"title"`
	Merged   bool   `json:"merged"`
	MergeSHA string `json:"merge_commit_sha"`
	State    string `json:"state"`
	Author   struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	} `json:"user"`
	Base struct {
		Ref  string     `json:"ref"`
		Repo Repository `json:"repo"`
	} `json:"base"`
}

func RepositoryAPIPath(owner, repositoryName string) string {
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repositoryName)
}

func (c Client) DoRequest(ctx context.Context, method, apiPath, sudoUser string, requestBody any, responseTarget any) error {
	var body io.Reader
	if requestBody != nil {
		raw, err := json.Marshal(requestBody)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+"/api/v1"+apiPath, body)
	if err != nil {
		return err
	}
	if c.Token != "" {
		request.Header.Set("Authorization", "token "+c.Token)
	}
	request.Header.Set("Content-Type", "application/json")
	if sudoUser != "" {
		request.Header.Set("Sudo", sudoUser)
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
	if responseTarget == nil {
		return nil
	}
	if text, ok := responseTarget.(*string); ok {
		const maxTextBytes = 2 << 20
		raw, err := io.ReadAll(io.LimitReader(response.Body, maxTextBytes+1))
		if err != nil {
			return err
		}
		if len(raw) > maxTextBytes {
			return errors.New("gitea response exceeds 2 MiB")
		}
		*text = string(raw)
		return nil
	}
	return json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(responseTarget)
}

func (c Client) GetOrCreateProjectRepository(ctx context.Context, owner, repositoryName, projectID string) (Repository, error) {
	var repo Repository
	projectMarker := "ContribFund project " + projectID
	apiPath := RepositoryAPIPath(owner, repositoryName)
	err := c.DoRequest(ctx, http.MethodGet, apiPath, "", nil, &repo)
	if errors.Is(err, ErrMissing) {
		err = c.DoRequest(ctx, http.MethodPost, "/admin/users/"+url.PathEscape(owner)+"/repos", "",
			map[string]any{"name": repositoryName, "description": projectMarker, "auto_init": true, "private": false}, &repo)
		if errors.Is(err, ErrConflict) {
			err = c.DoRequest(ctx, http.MethodGet, apiPath, "", nil, &repo)
		}
	}
	if err != nil {
		return Repository{}, err
	}
	if repo.ID <= 0 || !strings.EqualFold(repo.FullName, owner+"/"+repositoryName) || repo.Description != projectMarker || repo.Private {
		return Repository{}, ErrConflict
	}
	return repo, nil
}
