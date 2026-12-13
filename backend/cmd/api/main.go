package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	wallethttp "github.com/JeanphiloGong/contribfund/internal/http/wallet"
	"github.com/JeanphiloGong/contribfund/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

func main() {
	if err := run(); err != nil {
		panic(err)
	}
}

func run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		return err
	}

	oauthConfig := oauth2.Config{
		ClientID:     os.Getenv("GITEA_CLIENT_ID"),
		ClientSecret: os.Getenv("GITEA_CLIENT_SECRET"),
		Endpoint: oauth2.Endpoint{
			AuthURL:  os.Getenv("GITEA_AUTH_URL"),
			TokenURL: os.Getenv("GITEA_TOKEN_URL"),
		},
		RedirectURL: os.Getenv("GITEA_REDIRECT_URL"),
	}
	for name, value := range map[string]string{
		"GITEA_CLIENT_ID":     oauthConfig.ClientID,
		"GITEA_CLIENT_SECRET": oauthConfig.ClientSecret,
		"GITEA_AUTH_URL":      oauthConfig.Endpoint.AuthURL,
		"GITEA_TOKEN_URL":     oauthConfig.Endpoint.TokenURL,
		"GITEA_REDIRECT_URL":  oauthConfig.RedirectURL,
		"GITEA_USER_URL":      os.Getenv("GITEA_USER_URL"),
	} {
		if value == "" {
			return errors.New(name + " is required")
		}
	}

	stateTTL, err := durationFromEnv("OAUTH_STATE_TTL", 10*time.Minute)
	if err != nil {
		return err
	}
	sessionTTL, err := durationFromEnv("SESSION_TTL", 24*time.Hour)
	if err != nil {
		return err
	}
	store := identity.NewStore(pool)
	gitea := identity.NewOAuthClient(oauthConfig, os.Getenv("GITEA_USER_URL"))
	handler := identityhttp.NewHandler(store, gitea, stateTTL, sessionTTL)

	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	wallet := wallethttp.Handler{Pool: pool, Origin: os.Getenv("WEB_ORIGIN")}
	return http.ListenAndServe(addr, apiRoutes(handler, wallet))
}

func apiRoutes(handler *identityhttp.Handler, wallet wallethttp.Handler) http.Handler {
	routes := handler.Routes()
	required := identityhttp.RequireAuthenticatedSession(handler.Store, handler.Now)
	routes.With(required).Post("/api/v1/wallet-bindings/nonce", wallet.IssueBindingChallenge)
	routes.With(required).Post("/api/v1/wallet-bindings/verify", wallet.VerifyAndBindWallet)
	return routes
}

func durationFromEnv(name string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, errors.New(name + " must be a duration")
	}
	return parsed, nil
}
