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

func (h Handler) authorizeLock(ctx context.Context, tx pgx.Tx, p projectRecord, uid string, id uuid.UUID, n int64, head, to string, amount *big.Int) (common.Address, common.Address, []byte, error) {
	var registered bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM reward_policies WHERE project_id=$1)", p.ID).Scan(&registered); err != nil {
		return common.Address{}, common.Address{}, nil, err
	}
	if registered {
		return h.policyCall(ctx, tx, p, uid, id, n, head, to, amount)
	}
	if uid != p.OwnerID {
		return common.Address{}, common.Address{}, nil, nil
	}
	token := common.HexToAddress(*p.Address)
	signer, err := h.reservationSigner(ctx, token)
	if err != nil {
		return common.Address{}, token, nil, err
	}
	data, err := contribution.ReserveData(id, common.HexToAddress(to), amount)
	return signer, token, data, err
}

type approval struct {
	id                               uuid.UUID
	project                          projectRecord
	number, author, repo             int64
	reviewer, login, head, base      string
	token, recipient, amount, reason string
	status, signer, target           string
	pending, hash, note              string
	data                             []byte
	enabled, started                 bool
}

// The PR and reviewer are always selected by the server.
func (h Handler) approval(ctx context.Context, project uuid.UUID, n int64, reviewer string) (approval, error) {
	var a approval
	p := &a.project
	err := h.Pool.QueryRow(ctx, `SELECT d.decision_id,p.project_id::text,p.owner_id::text,p.gitea_owner,p.name,
 p.gitea_repository_id,c.contract_address,d.pr_number,d.recipient_id,d.reviewer_id::text,u.gitea_login,d.head_sha,
 coalesce(d.approved_repo,0),coalesce(d.approved_base,''),coalesce(d.approved_token,''),
 coalesce(d.recipient,''),d.amount::text,d.reason,d.status,coalesce(d.signer,''),coalesce(d.call_target,''),
 d.call_data,coalesce(d.pending_hash,''),coalesce(d.reserve_tx_hash,''),d.merge_note,d.auto_merge,d.signing_started
 FROM reward_decisions d JOIN projects p USING(project_id) JOIN project_contracts c USING(project_id)
 JOIN users u ON u.user_id=d.reviewer_id
 WHERE d.project_id=$1 AND d.pr_number=$2 AND d.reviewer_id=$3 AND d.status<>'cancelled'`, project, n, reviewer).Scan(
		&a.id, &p.ID, &p.OwnerID, &p.Owner, &p.Name, &p.Repository, &p.Address, &a.number, &a.author, &a.reviewer, &a.login, &a.head,
		&a.repo, &a.base, &a.token, &a.recipient, &a.amount, &a.reason, &a.status, &a.signer, &a.target,
		&a.data, &a.pending, &a.hash, &a.note, &a.enabled, &a.started)
	return a, err
}

func (h Handler) Reservation(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	u, _ := identityhttp.AuthenticatedUserFromContext(ctx)
	project, e := uuid.Parse(chi.URLParam(r, "project_id"))
	n, err := strconv.ParseInt(chi.URLParam(r, "pr"), 10, 64)
	if e != nil || err != nil || n < 1 {
		fail(w, 400, "INVALID_PULL_REQUEST")
		return
	}
	var in struct {
		DecisionID string  `json:"decisionId"`
		TxHash     *string `json:"txHash"`
		Revoke     bool    `json:"revoke"`
	}
	write := r.Method == http.MethodPost
	if write {
		if !h.input(w, r, &in) {
			return
		}
		if in.DecisionID == "" || in.Revoke && in.TxHash != nil {
			fail(w, 422, "INVALID_DECISION")
			return
		}
	} else {
		in.DecisionID = r.URL.Query().Get("decisionId")
	}
	a, err := h.approval(ctx, project, n, u.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		if write || in.DecisionID != "" {
			fail(w, 404, "DECISION_NOT_FOUND")
			return
		}
		var occupied bool
		if err = h.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM reward_decisions WHERE project_id=$1 AND pr_number=$2 AND status<>'cancelled')`, project, n).Scan(&occupied); err != nil {
			internal(w, err)
			return
		}
		if occupied {
			fail(w, 409, "DECISION_EXISTS")
			return
		}
		fail(w, 404, "DECISION_NOT_FOUND")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if in.DecisionID != "" && in.DecisionID != a.id.String() {
		fail(w, 404, "DECISION_NOT_FOUND")
		return
	}
	if !write {
		var payout string
		var count int
		err = h.Pool.QueryRow(ctx, `SELECT count(*),coalesce((array_agg(tx_hash ORDER BY created_at DESC))[1],'')
     FROM reward_attempts WHERE decision_id=$1`, a.id).Scan(&count, &payout)
		if err != nil {
			internal(w, err)
			return
		}
		send(w, 200, map[string]any{"decisionId": a.id, "headSha": a.head, "reward": map[string]string{"amount": a.amount, "reason": a.reason},
			"status": a.status, "token": a.token, "recipient": a.recipient, "txHash": a.hash, "pendingHash": a.pending,
			"autoMerge": a.enabled, "signingStarted": a.started, "note": a.note, "payoutHash": payout, "attempts": count,
			"signer": a.signer, "target": a.target})
		return
	}
	if a.status != "reserving" {
		fail(w, 409, "DECISION_CHANGED")
		return
	}
	if in.Revoke {
		tag, err := h.Pool.Exec(ctx, `UPDATE reward_decisions SET auto_merge=false,merge_note='revoked'
     WHERE decision_id=$1 AND status='reserving' AND auto_merge`, a.id)
		if err != nil {
			internal(w, err)
			return
		}
		if tag.RowsAffected() != 1 {
			fail(w, 409, "DECISION_CHANGED")
			return
		}
		send(w, 200, map[string]bool{"revoked": true})
		return
	}
	if in.TxHash != nil {
		var hash common.Hash
		if hash.UnmarshalText([]byte(*in.TxHash)) != nil || hash == (common.Hash{}) {
			fail(w, 422, "INVALID_TX_HASH")
			return
		}
		tag, err := h.Pool.Exec(ctx, `UPDATE reward_decisions SET pending_hash=$2 WHERE decision_id=$1
    AND signing_started AND status='reserving' AND reserve_tx_hash IS NULL AND (pending_hash IS NULL OR pending_hash=$2)`, a.id, hash.Hex())
		if err != nil {
			internal(w, err)
			return
		}
		if tag.RowsAffected() != 1 {
			fail(w, 409, "DECISION_CHANGED")
			return
		}
		send(w, 202, map[string]bool{"recorded": false})
		return
	}
	if !a.enabled || a.started || a.pending != "" || a.hash != "" {
		fail(w, 409, "DECISION_CHANGED")
		return
	}
	if reason := h.checkApproval(ctx, a); reason != "" {
		fail(w, 409, reason)
		return
	}
	target := common.HexToAddress(a.target)
	_, err = h.Chain.RPC.CallContract(ctx, ethereum.CallMsg{From: common.HexToAddress(a.signer), To: &target, Data: a.data}, nil)
	if err != nil {
		fail(w, 409, "RESERVE_SIMULATION_FAILED")
		return
	}
	tag, err := h.Pool.Exec(ctx, `UPDATE reward_decisions SET signing_started=true WHERE decision_id=$1
    AND status='reserving' AND auto_merge AND NOT signing_started AND pending_hash IS NULL AND reserve_tx_hash IS NULL`, a.id)
	if err != nil {
		internal(w, err)
		return
	}
	if tag.RowsAffected() != 1 {
		fail(w, 409, "DECISION_CHANGED")
		return
	}
	send(w, 200, map[string]any{"from": a.signer, "to": a.target, "data": hexutil.Encode(a.data)})
}
