package projecthttp

import (
	"context"
	"errors"
	"math/big"
	"net/http"
	"strconv"
	"time"

	"github.com/JeanphiloGong/contribfund/internal/contribution"
	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A zero address means the current session cannot sign for this project.
func (h Handler) reservationSigner(ctx context.Context, token common.Address) (common.Address, error) {
	user, _ := identityhttp.AuthenticatedUserFromContext(ctx)
	if user.ActiveWalletBinding == nil {
		return common.Address{}, nil
	}
	owner, err := contribution.ShareOwner(ctx, h.Chain.RPC, token)
	if err != nil || owner != common.HexToAddress(user.ActiveWalletBinding.WalletAddress) {
		return common.Address{}, err
	}
	return owner, nil
}

func (h Handler) Reservation(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	u, _ := identityhttp.AuthenticatedUserFromContext(ctx)
	project, projectErr := uuid.Parse(chi.URLParam(r, "project_id"))
	n, err := strconv.ParseInt(chi.URLParam(r, "pr"), 10, 64)
	if projectErr != nil || err != nil || n < 1 {
		fail(w, 400, "INVALID_PULL_REQUEST")
		return
	}
	var in struct {
		DecisionID string  `json:"decisionId"`
		TxHash     *string `json:"txHash"`
	}
	write := r.Method == http.MethodPost
	if write {
		if !h.input(w, r, &in) {
			return
		}
		if in.DecisionID == "" {
			fail(w, 422, "INVALID_DECISION")
			return
		}
	} else {
		in.DecisionID = r.URL.Query().Get("decisionId")
	}
	var requested *uuid.UUID
	if in.DecisionID != "" {
		parsed, err := uuid.Parse(in.DecisionID)
		if err != nil {
			fail(w, 422, "INVALID_DECISION")
			return
		}
		requested = &parsed
	}
	var p projectRecord
	var id uuid.UUID
	var head, reason, amount, recipient, hash, status string
	var author int64
	err = h.Pool.QueryRow(ctx, `SELECT p.owner_id::text,p.gitea_owner,p.name,p.gitea_repository_id,c.contract_address,
            d.decision_id,d.head_sha,d.reason,d.amount::text,coalesce(d.recipient,''),coalesce(d.reserve_tx_hash,''),
            d.status,d.recipient_id
        FROM reward_decisions d JOIN projects p USING(project_id) JOIN project_contracts c USING(project_id)
        WHERE d.project_id=$1 AND d.pr_number=$2 AND d.status<>'cancelled'
          AND d.reviewer_id=$3 AND ($4::uuid IS NULL OR d.decision_id=$4)`, project, n, u.ID, requested).Scan(
		&p.OwnerID, &p.Owner, &p.Name, &p.Repository, &p.Address, &id, &head, &reason, &amount, &recipient, &hash, &status, &author)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "DECISION_NOT_FOUND")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if p.Repository == nil || p.Address == nil {
		fail(w, 409, "PROJECT_NOT_READY")
		return
	}
	token := common.HexToAddress(*p.Address)
	var owner common.Address
	canSign := false
	if status == "reserving" && amount != "0" && u.ID == p.OwnerID {
		owner, err = h.reservationSigner(ctx, token)
		if err != nil {
			fail(w, 502, "CHAIN_UNAVAILABLE")
			return
		}
		canSign = owner != (common.Address{})
	}
	if !write {
		merged := false
		if status == "merging" {
			var pr gitea.PullRequest
			path := gitea.RepositoryAPIPath(p.Owner, p.Name) + "/pulls/" + strconv.FormatInt(n, 10)
			if h.Git.DoRequest(ctx, http.MethodGet, path, u.GiteaLogin, nil, &pr) != nil {
				fail(w, 502, "GITEA_UNAVAILABLE")
				return
			}
			merged = pr.Merged && pr.Number == n && pr.Base.Repo.ID == *p.Repository && pr.Author.ID == author && pr.Head.SHA == head
		}
		send(w, 200, map[string]any{"decisionId": id, "headSha": head, "reward": map[string]string{"amount": amount, "reason": reason},
			"status": status, "recipient": recipient, "token": token, "canSign": canSign, "txHash": hash, "merged": merged})
		return
	}
	if !canSign {
		fail(w, 403, "REWARD_NOT_AUTHORIZED")
		return
	}
	units, _ := new(big.Int).SetString(amount, 10)
	to := common.HexToAddress(recipient)
	data, err := contribution.ReserveData(id, to, units)
	if err != nil {
		internal(w, err)
		return
	}
	if in.TxHash == nil {
		if hash != "" {
			fail(w, 409, "LOCK_ALREADY_RECORDED")
			return
		}
		check, err := h.inspectMerge(ctx, p, n, head, u.GiteaLogin)
		if err != nil {
			fail(w, 502, "GITEA_UNAVAILABLE")
			return
		}
		if check.Author != author || check.Head != head {
			fail(w, 409, "REVIEW_STALE")
			return
		}
		if !check.ready() {
			fail(w, 409, "MERGE_BLOCKED")
			return
		}
		var active bool
		err = h.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users JOIN wallet_bindings USING(user_id)
            WHERE gitea_user_id=$1 AND wallet_address=$2 AND revoked_at IS NULL AND chain_id=44005)`, author, recipient).Scan(&active)
		if err != nil {
			internal(w, err)
			return
		}
		if !active {
			fail(w, 409, "WALLET_CHANGED")
			return
		}
		if _, err = h.Chain.RPC.CallContract(ctx, ethereum.CallMsg{From: owner, To: &token, Data: data}, nil); err != nil {
			fail(w, 409, "RESERVE_SIMULATION_FAILED")
			return
		}
		send(w, 200, map[string]any{"from": owner, "to": token, "data": hexutil.Encode(data)})
		return
	}
	var tx common.Hash
	if tx.UnmarshalText([]byte(*in.TxHash)) != nil {
		fail(w, 422, "INVALID_TX_HASH")
		return
	}
	if hash != "" && hash != tx.Hex() {
		fail(w, 409, "LOCK_ALREADY_RECORDED")
		return
	}
	// An already broadcast lock must be checked even if CI has since failed.
	final, err := contribution.FinalReservation(ctx, h.Chain.RPC, tx, owner, token, data)
	switch {
	case errors.Is(err, contribution.ErrReverted):
		fail(w, 409, "LOCK_REVERTED")
		return
	case errors.Is(err, contribution.ErrWrongReservation):
		fail(w, 409, "TRANSACTION_MISMATCH")
		return
	case err != nil:
		fail(w, 502, "CHAIN_UNAVAILABLE")
		return
	case !final:
		send(w, 202, map[string]bool{"recorded": false})
		return
	}
	locked, err := h.checkRewardLock(ctx, token, id, to, units)
	if err != nil {
		fail(w, 502, "CHAIN_UNAVAILABLE")
		return
	}
	if !locked {
		fail(w, 409, "LOCK_NOT_CONFIRMED")
		return
	}
	tag, err := h.Pool.Exec(ctx, `UPDATE reward_decisions SET reserve_tx_hash=$2 WHERE decision_id=$1
        AND status='reserving' AND (reserve_tx_hash IS NULL OR reserve_tx_hash=$2)`, id, tx.Hex())
	if err != nil {
		internal(w, err)
		return
	}
	if tag.RowsAffected() != 1 {
		fail(w, 409, "DECISION_CHANGED")
		return
	}
	send(w, 200, map[string]bool{"recorded": true})
}
