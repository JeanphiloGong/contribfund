package projecthttp

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/aevum"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct {
	Pool          *pgxpool.Pool
	Git           gitea.Client
	Chain         *aevum.Client
	Origin        string
	WebhookSecret string
}

var slugFormat = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
var symbolFormat = regexp.MustCompile(`^[A-Z0-9]{2,12}$`)

func send(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func fail(w http.ResponseWriter, status int, code string) {
	send(w, status, map[string]any{"error": map[string]any{"code": code, "message": code, "details": map[string]any{}}})
}

func internal(w http.ResponseWriter, err error) {
	log.Printf("project API: %v", err)
	fail(w, 500, "INTERNAL_ERROR")
}

func (h Handler) input(w http.ResponseWriter, r *http.Request, value any) bool {
	if h.Origin == "" || r.Header.Get("Origin") != h.Origin {
		fail(w, 403, "ORIGIN_DENIED")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil || decoder.Decode(new(any)) != io.EOF {
		fail(w, 400, "INVALID_JSON")
		return false
	}
	return true
}

type createInput struct {
	Slug        string `json:"slug"`
	DisplayName string `json:"displayName"`
	Description string `json:"description"`
	Symbol      string `json:"tokenSymbol"`
	ChainID     int64  `json:"chainId"`
}

func (h Handler) Create(w http.ResponseWriter, r *http.Request) {
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	if user.ActiveWalletBinding == nil {
		fail(w, 422, "WALLET_BINDING_REQUIRED")
		return
	}
	var in createInput
	if !h.input(w, r, &in) {
		return
	}
	in.Symbol = strings.ToUpper(in.Symbol)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > 255 || len(in.Slug) > 64 || !slugFormat.MatchString(in.Slug) ||
		in.DisplayName == "" || utf8.RuneCountInString(in.DisplayName) > 120 ||
		utf8.RuneCountInString(in.Description) > 2000 || !symbolFormat.MatchString(in.Symbol) || in.ChainID != 44005 {
		fail(w, 422, "INVALID_PROJECT_INPUT")
		return
	}
	body, _ := json.Marshal(in)
	hash := fmt.Sprintf("%x", sha256.Sum256(body))
	ctx := r.Context()
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback(ctx)
	// Make concurrent submissions with the same user and key observe one result.
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", user.ID+":"+key); err != nil {
		internal(w, err)
		return
	}
	var projectID, existingHash string
	err = tx.QueryRow(ctx, "SELECT project_id::text, request_hash FROM idempotency_keys WHERE user_id = $1 AND key = $2", user.ID, key).Scan(&projectID, &existingHash)
	if err == nil && hash != existingHash {
		fail(w, 409, "IDEMPOTENCY_KEY_REUSED")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		projectID = uuid.NewString()
		_, err = tx.Exec(ctx, `
            INSERT INTO projects
              (project_id, owner_id, gitea_owner, slug, display_name, description, token_symbol, chain_id, initial_owner)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			projectID, user.ID, user.GiteaLogin, in.Slug, in.DisplayName, in.Description, in.Symbol, in.ChainID, user.ActiveWalletBinding.WalletAddress)
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			code := "PROJECT_SLUG_TAKEN"
			if conflict.ConstraintName == "projects_chain_id_token_symbol_key" {
				code = "TOKEN_SYMBOL_TAKEN"
			}
			fail(w, 409, code)
			return
		}
		if err == nil {
			_, err = tx.Exec(ctx, "INSERT INTO project_provisioning (operation_id,project_id) VALUES ($1,$2)", uuid.New(), projectID)
		}
		if err == nil {
			_, err = tx.Exec(ctx, "INSERT INTO idempotency_keys VALUES ($1,$2,$3,$4)", user.ID, key, hash, projectID)
		}
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		internal(w, err)
		return
	}
	var operation, step, status, projectStatus, owner string
	err = h.Pool.QueryRow(ctx, `
        SELECT q.operation_id::text,q.step,q.status,p.status,p.gitea_owner
        FROM project_provisioning q JOIN projects p USING(project_id) WHERE p.project_id=$1`, projectID).
		Scan(&operation, &step, &status, &projectStatus, &owner)
	if err != nil {
		internal(w, err)
		return
	}
	path := owner + "/" + in.Slug
	send(w, 202, map[string]any{
		"project": map[string]any{"projectId": projectID, "path": path, "displayName": in.DisplayName,
			"tokenName": path, "tokenSymbol": in.Symbol, "chainId": in.ChainID, "status": projectStatus},
		"provisioning": map[string]any{"operationId": operation, "step": step, "status": status},
	})
}

type projectRecord struct {
	ID, OwnerID, Owner, Slug, Name, Description, Symbol, Status, InitialOwner string
	Repository                                                                *int64
	Contract, TxHash                                                          *string
}

func (h Handler) find(w http.ResponseWriter, r *http.Request) (projectRecord, bool) {
	var p projectRecord
	query := `SELECT project_id::text,owner_id::text,gitea_owner,slug,display_name,description,token_symbol,
        status,initial_owner,gitea_repository_id,token_contract_address,deployment_tx_hash FROM projects`
	var args []any
	if owner := chi.URLParam(r, "owner"); owner != "" {
		query += " WHERE gitea_owner=$1 AND slug=$2"
		args = []any{owner, chi.URLParam(r, "slug")}
	} else {
		id, err := uuid.Parse(chi.URLParam(r, "project_id"))
		if err != nil {
			fail(w, 404, "PROJECT_NOT_FOUND")
			return p, false
		}
		query += " WHERE project_id=$1"
		args = []any{id}
	}
	err := h.Pool.QueryRow(r.Context(), query, args...).Scan(&p.ID, &p.OwnerID, &p.Owner, &p.Slug, &p.Name, &p.Description,
		&p.Symbol, &p.Status, &p.InitialOwner, &p.Repository, &p.Contract, &p.TxHash)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "PROJECT_NOT_FOUND")
		return p, false
	}
	if err != nil {
		internal(w, err)
		return p, false
	}
	user, loggedIn := identityhttp.AuthenticatedUserFromContext(r.Context())
	if p.Status != "active" && (!loggedIn || user.ID != p.OwnerID) {
		fail(w, 404, "PROJECT_NOT_FOUND")
		return p, false
	}
	return p, true
}

func (h Handler) Detail(w http.ResponseWriter, r *http.Request) {
	p, ok := h.find(w, r)
	if !ok {
		return
	}
	path := p.Owner + "/" + p.Slug
	var repository, token any
	if p.Repository != nil {
		repository = map[string]any{"repositoryId": fmt.Sprint(*p.Repository), "owner": p.Owner, "name": p.Slug, "status": "ready"}
	}
	if p.Contract != nil {
		token = map[string]any{"chainId": 44005, "name": path, "symbol": p.Symbol, "contractAddress": p.Contract, "deploymentTxHash": p.TxHash}
	}
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	send(w, 200, map[string]any{"projectId": p.ID, "path": path, "displayName": p.Name, "description": p.Description, "status": p.Status,
		"gitea": repository, "token": token, "canMaintain": user.ID == p.OwnerID})
}

func (h Handler) Provisioning(w http.ResponseWriter, r *http.Request) {
	p, ok := h.find(w, r)
	if !ok {
		return
	}
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	if user.ID != p.OwnerID {
		fail(w, 403, "PROJECT_ACCESS_DENIED")
		return
	}
	var operation, step, status string
	var attempts int
	var lastError *string
	var updated time.Time
	err := h.Pool.QueryRow(r.Context(), `
        SELECT operation_id::text,step,status,attempts,last_error_code,updated_at
        FROM project_provisioning WHERE project_id=$1`, p.ID).Scan(&operation, &step, &status, &attempts, &lastError, &updated)
	if err != nil {
		internal(w, err)
		return
	}
	var repositoryID any
	if p.Repository != nil {
		repositoryID = fmt.Sprint(*p.Repository)
	}
	send(w, 200, map[string]any{"projectId": p.ID, "operationId": operation, "step": step, "status": status,
		"attempts": attempts, "giteaRepositoryId": repositoryID, "deploymentTxHash": p.TxHash, "lastErrorCode": lastError, "updatedAt": updated})
}
