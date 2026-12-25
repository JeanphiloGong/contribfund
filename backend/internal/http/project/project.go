package projecthttp

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"regexp"
	"unicode/utf8"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/aevum"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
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

var nameFormat = regexp.MustCompile(`^[A-Za-z0-9]+(-[A-Za-z0-9]+)*$`)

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

func (h Handler) Deployment(w http.ResponseWriter, r *http.Request) {
	send(w, 200, map[string]any{"deployer": h.Chain.Deployer(), "asset": h.Chain.Settlement})
}

type createInput struct {
	Allocation  aevum.Allocation `json:"allocation"`
	Signature   hexutil.Bytes    `json:"signature,omitempty"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	ChainID     int64            `json:"chainId"`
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
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > 255 || len(in.Name) > 64 || !nameFormat.MatchString(in.Name) ||
		utf8.RuneCountInString(in.Description) > 2000 || in.ChainID != 44005 {
		fail(w, 422, "INVALID_PROJECT_INPUT")
		return
	}
	if _, err := in.Allocation.Plan(); err != nil {
		fail(w, 422, "INVALID_ALLOCATION")
		return
	}
	// Retries identify the same plan even when the wallet signs it again.
	signature := in.Signature
	in.Signature = nil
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
	err = tx.QueryRow(ctx, "SELECT project_id::text, request_hash FROM projects WHERE owner_id = $1 AND idempotency_key = $2", user.ID, key).Scan(&projectID, &existingHash)
	if err == nil && hash != existingHash {
		fail(w, 409, "IDEMPOTENCY_KEY_REUSED")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		owner := common.HexToAddress(user.ActiveWalletBinding.WalletAddress)
		digest, errDigest := h.Chain.PlanDigest(user.GiteaLogin+"/"+in.Name, in.Name+"@"+user.GiteaLogin, owner, in.Allocation)
		if errDigest != nil {
			internal(w, errDigest)
			return
		}
		if len(signature) != 65 || !crypto.ValidateSignatureValues(signature[64]-27,
			new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:64]), true) {
			fail(w, 422, "SIGNATURE_INVALID")
			return
		}
		signature[64] -= 27
		pub, recoverErr := crypto.SigToPub(digest, signature)
		signature[64] += 27
		if recoverErr != nil || crypto.PubkeyToAddress(*pub) != owner {
			fail(w, 422, "SIGNATURE_INVALID")
			return
		}
		projectID = uuid.NewString()
		_, err = tx.Exec(ctx, `
            INSERT INTO projects
              (project_id, owner_id, gitea_owner, name, description, idempotency_key, request_hash)
            VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			projectID, user.ID, user.GiteaLogin, in.Name, in.Description, key, hash)
		if err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO project_contracts
                (project_id,chain_id,initial_owner,allocation,plan_signature) VALUES ($1,$2,$3,$4,$5)`,
				projectID, in.ChainID, user.ActiveWalletBinding.WalletAddress, in.Allocation, []byte(signature))
		}
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.ConstraintName == "projects_owner_name" {
			fail(w, 409, "PROJECT_NAME_TAKEN")
			return
		}
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		internal(w, err)
		return
	}
	send(w, 202, map[string]any{"projectId": projectID})
}

type projectRecord struct {
	ID, OwnerID, Owner, Name, Description, ContractStatus string
	Repository                                            *int64
	Address, TxHash                                       *string
}

func (h Handler) find(w http.ResponseWriter, r *http.Request) (projectRecord, bool) {
	var p projectRecord
	query := `SELECT project_id::text,owner_id::text,gitea_owner,name,description,
        status,gitea_repository_id,contract_address,deployment_tx_hash
        FROM projects JOIN project_contracts USING (project_id)`
	var args []any
	if owner := chi.URLParam(r, "owner"); owner != "" {
		query += " WHERE lower(gitea_owner)=lower($1) AND lower(name)=lower($2)"
		args = []any{owner, chi.URLParam(r, "name")}
	} else {
		id, err := uuid.Parse(chi.URLParam(r, "project_id"))
		if err != nil {
			fail(w, 404, "PROJECT_NOT_FOUND")
			return p, false
		}
		query += " WHERE project_id=$1"
		args = []any{id}
	}
	err := h.Pool.QueryRow(r.Context(), query, args...).Scan(&p.ID, &p.OwnerID, &p.Owner, &p.Name, &p.Description,
		&p.ContractStatus, &p.Repository, &p.Address, &p.TxHash)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "PROJECT_NOT_FOUND")
		return p, false
	}
	if err != nil {
		internal(w, err)
		return p, false
	}
	user, loggedIn := identityhttp.AuthenticatedUserFromContext(r.Context())
	allowed := loggedIn && user.ID == p.OwnerID
	if loggedIn && !allowed {
		switch chi.RouteContext(r.Context()).RoutePattern() {
		case "/api/v1/projects/{project_id}", "/api/v1/projects/{project_id}/repository",
			"/api/v1/projects/{project_id}/pulls/{pr}/merge-check",
			"/api/v1/projects/{project_id}/pulls/{pr}/merge",
			"/api/v1/projects/{project_id}/pulls/{pr}/reviews":
			err = h.Pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM reward_members
    WHERE project_id=$1 AND user_id=$2 AND active)`, p.ID, user.ID).Scan(&allowed)
			if err != nil {
				internal(w, err)
				return p, false
			}
		}
	}
	if !allowed {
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
	path := p.Owner + "/" + p.Name
	var repository any
	if p.Repository != nil {
		repository = map[string]any{"repositoryId": fmt.Sprint(*p.Repository), "owner": p.Owner, "name": p.Name, "status": "ready"}
	}
	contract := map[string]any{"chainId": 44005, "name": path, "symbol": p.Name + "@" + p.Owner,
		"status": p.ContractStatus, "contractAddress": p.Address, "deploymentTxHash": p.TxHash}
	send(w, 200, map[string]any{"projectId": p.ID, "path": path, "name": p.Name, "description": p.Description,
		"gitea": repository, "contract": contract, "canMaintain": true})
}
