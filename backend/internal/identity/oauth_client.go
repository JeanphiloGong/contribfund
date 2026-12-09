package identity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"golang.org/x/oauth2"
)

type GiteaProfile struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	FullName  string `json:"full_name"`
	AvatarURL string `json:"avatar_url"`
}

type GiteaOAuthClient interface {
	AuthorizationURL(state string) string
	ExchangeProfile(ctx context.Context, code string) (GiteaProfile, error)
}

type OAuthClient struct {
	config  oauth2.Config
	userURL string
}

func NewOAuthClient(config oauth2.Config, userURL string) *OAuthClient {
	return &OAuthClient{config: config, userURL: userURL}
}

func (c *OAuthClient) AuthorizationURL(state string) string {
	return c.config.AuthCodeURL(state)
}

func (c *OAuthClient) ExchangeProfile(ctx context.Context, code string) (GiteaProfile, error) {
	token, err := c.config.Exchange(ctx, code)
	if err != nil {
		return GiteaProfile{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.userURL, nil)
	if err != nil {
		return GiteaProfile{}, err
	}
	response, err := c.config.Client(ctx, token).Do(request)
	if err != nil {
		return GiteaProfile{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return GiteaProfile{}, fmt.Errorf("gitea user request returned %s", response.Status)
	}
	var profile GiteaProfile
	if err := json.NewDecoder(response.Body).Decode(&profile); err != nil {
		return GiteaProfile{}, err
	}
	if profile.ID == 0 || profile.Login == "" {
		return GiteaProfile{}, fmt.Errorf("gitea profile is incomplete")
	}
	return profile, nil
}
