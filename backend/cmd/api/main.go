package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	projecthttp "github.com/JeanphiloGong/contribfund/internal/http/project"
	wallethttp "github.com/JeanphiloGong/contribfund/internal/http/wallet"
	"github.com/JeanphiloGong/contribfund/internal/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/aevum"
	giteaapi "github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/JeanphiloGong/contribfund/internal/project/creation"
	"github.com/ethereum/go-ethereum/common"
	"github.com/go-chi/chi/v5"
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
	origin := os.Getenv("WEB_ORIGIN")
	webhookSecret := os.Getenv("GITEA_WEBHOOK_SECRET")
	gitClient := giteaapi.Client{
		BaseURL: os.Getenv("GITEA_API_ORIGIN"), Token: os.Getenv("GITEA_ADMIN_TOKEN"),
		HTTP: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	if origin == "" || webhookSecret == "" || gitClient.BaseURL == "" || gitClient.Token == "" {
		return errors.New("WEB_ORIGIN, GITEA_WEBHOOK_SECRET, GITEA_API_ORIGIN and GITEA_ADMIN_TOKEN are required")
	}
	settlement := os.Getenv("TUSD8_ADDRESS")
	if !common.IsHexAddress(settlement) {
		return errors.New("invalid TUSD8_ADDRESS")
	}
	chainCtx, stopChain := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopChain()
	chain, err := aevum.New(chainCtx, os.Getenv("AEVUM_RPC_URL"), os.Getenv("CORPORATE_ARTIFACT"),
		os.Getenv("AEVUM_DEPLOYER_KEY"), common.HexToAddress(settlement))
	if err != nil {
		return err
	}
	defer chain.RPC.Close()

	routes := apiRoutes(handler, wallethttp.Handler{Pool: pool, Origin: origin})
	required := identityhttp.RequireAuthenticatedSession(store, time.Now)
	// Load a session only when the browser supplies a cookie. The detail handler hides inactive projects from anonymous readers.
	optional := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := r.Cookie("contribfund_session"); err == nil {
				required(next).ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	projects := projecthttp.Handler{Pool: pool, Git: gitClient, Chain: chain, Origin: origin, WebhookSecret: webhookSecret}
	routes.With(required).Get("/api/v1/project-deployment", projects.Deployment)
	routes.With(required).Post("/api/v1/projects", projects.Create)
	routes.With(optional).Get("/api/v1/projects/{project_id}", projects.Detail)
	routes.With(optional).Get("/api/v1/projects/{owner}/{name}", projects.Detail)
	routes.With(optional).Get("/api/v1/projects/{project_id}/repository", projects.Repository)
	routes.With(required).Post("/api/v1/projects/{project_id}/pulls", projects.OpenPull)
	routes.With(required).Post("/api/v1/projects/{project_id}/pulls/{pr}/reviews", projects.ReviewPull)
	routes.With(required).Get("/api/v1/projects/{project_id}/pulls/{pr}/merge-check", projects.MergeCheck)
	routes.With(required).Get("/api/v1/projects/{project_id}/pulls/{pr}/merge", projects.PolicyInfo)
	routes.With(required).Post("/api/v1/projects/{project_id}/pulls/{pr}/merge", projects.MergePull)
	routes.With(required).Get("/api/v1/projects/{project_id}/pulls/{pr}/reservation", projects.Reservation)
	routes.With(required).Post("/api/v1/projects/{project_id}/pulls/{pr}/reservation", projects.Reservation)
	workerCtx, stopWorker := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	mergeDone := make(chan struct{})
	go func() {
		defer close(mergeDone)
		projects.RunMerges(workerCtx)
	}()
	go func() {
		defer close(done)
		(creation.Worker{Pool: pool, Git: gitClient, Chain: chain}).Run(workerCtx)
	}()
	server := &http.Server{Addr: addr, Handler: routes, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-workerCtx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	err = server.ListenAndServe()
	stopWorker()
	<-done
	<-mergeDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func apiRoutes(handler *identityhttp.Handler, wallet wallethttp.Handler) chi.Router {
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
