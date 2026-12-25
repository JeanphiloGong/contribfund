package projecthttp

import (
	"context"
	"errors"
	"fmt"
	"github.com/JeanphiloGong/contribfund/internal/contribution"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"log"
	"math/big"
	"net/http"
	"time"
)

func (h Handler) RunMerges(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := h.scanMerges(ctx); err != nil && ctx.Err() == nil {
			log.Print("merge scan: ", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h Handler) scanMerges(ctx context.Context) error {
	rows, err := h.Pool.Query(ctx, `SELECT project_id,pr_number,reviewer_id::text FROM reward_decisions
 WHERE status='reserving' AND signing_started AND (auto_merge OR reserve_tx_hash IS NULL)
 ORDER BY created_at`)
	if err != nil {
		return err
	}
	type task struct {
		Project  uuid.UUID
		Number   int64
		Reviewer string
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[task])
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		sub, cancel := context.WithTimeout(ctx, 45*time.Second)
		a, err := h.approval(sub, t.Project, t.Number, t.Reviewer)
		if err == nil && a.status == "reserving" && a.started {
			err = h.advance(sub, a)
		}
		cancel()
		if err != nil {
			log.Printf("PR %s/%d: %v", t.Project, t.Number, err)
		}
	}
	return nil
}

func (h Handler) checkApproval(ctx context.Context, a approval) string {
	p := a.project
	if p.Repository == nil || *p.Repository != a.repo || p.Address == nil || *p.Address != a.token {
		return "REVIEW_STALE"
	}
	check, err := h.inspectMerge(ctx, p, a.number, a.head, a.login)
	if err != nil {
		return "GITEA_UNAVAILABLE"
	}
	if check.Head != a.head || check.Base != a.base || check.Author != a.author {
		return "REVIEW_STALE"
	}
	if !check.ready() {
		return "MERGE_BLOCKED"
	}
	var bound bool
	err = h.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM wallet_bindings b JOIN users u USING(user_id)
 WHERE u.gitea_user_id=$1 AND b.wallet_address=$2 AND b.chain_id=44005 AND revoked_at IS NULL)
 AND EXISTS(SELECT FROM wallet_bindings WHERE user_id=$3 AND lower(wallet_address)=lower($4)
 AND chain_id=44005 AND revoked_at IS NULL)`, a.author, a.recipient, a.reviewer, a.signer).Scan(&bound)
	if err != nil || !bound {
		return "WALLET_CHANGED"
	}
	if common.HexToAddress(a.target) != common.HexToAddress(a.token) {
		if !h.validRole(ctx, a) {
			return "REWARD_NOT_AUTHORIZED"
		}
		return ""
	}
	owner, err := contribution.ShareOwner(ctx, h.Chain.RPC, common.HexToAddress(a.token))
	if err != nil {
		return "CHAIN_UNAVAILABLE"
	}
	if a.reviewer != p.OwnerID || owner.Hex() != a.signer || owner == (common.Address{}) {
		return "REWARD_NOT_AUTHORIZED"
	}
	return ""
}

func (h Handler) advance(ctx context.Context, a approval) error {
	pause := func(reason string) error {
		_, err := h.Pool.Exec(ctx, `UPDATE reward_decisions SET merge_note=$2
    WHERE decision_id=$1 AND status='reserving' AND auto_merge AND merge_note<>$2`, a.id, reason)
		return err
	}
	token := common.HexToAddress(a.token)
	amount, _ := new(big.Int).SetString(a.amount, 10)
	to := common.HexToAddress(a.recipient)
	if a.hash == "" {
		// An indexed event is a candidate, never the authorization itself.
		event := crypto.Keccak256Hash([]byte("RewardReserved(bytes32,address,uint256)"))
		lock := common.BytesToHash(a.id[:])
		var indexed []byte
		err := h.Pool.QueryRow(ctx, `SELECT transaction_hash FROM chain_events
   WHERE chain_id=44005 AND contract_address=$1 AND topics[1]=$2 AND topics[2]=$3
   ORDER BY block_number,log_index LIMIT 1`, token.Bytes(), event.Bytes(), lock.Bytes()).Scan(&indexed)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		hash := a.pending
		if indexed != nil {
			hash = common.BytesToHash(indexed).Hex()
		}
		if hash == "" {
			return nil
		}
		expected, err := contribution.ReserveData(a.id, to, amount)
		if err != nil {
			return err
		}
		final, err := contribution.FinalReservation(ctx, h.Chain.RPC, common.HexToHash(hash), common.HexToAddress(a.signer), common.HexToAddress(a.target), token, a.data, expected)
		if errors.Is(err, contribution.ErrReverted) {
			return pause("LOCK_REVERTED")
		}
		if errors.Is(err, contribution.ErrWrongReservation) {
			return pause("TRANSACTION_MISMATCH")
		}
		if err != nil {
			return pause("CHAIN_UNAVAILABLE")
		}
		if !final {
			return pause("WAIT_FINALITY")
		}
		ok, err := h.checkRewardLock(ctx, token, a.id, to, amount)
		if err != nil || !ok {
			return pause("LOCK_NOT_CONFIRMED")
		}
		tag, err := h.Pool.Exec(ctx, `UPDATE reward_decisions SET reserve_tx_hash=$2,
    merge_note=CASE WHEN auto_merge THEN '' ELSE merge_note END
    WHERE decision_id=$1 AND status='reserving' AND reserve_tx_hash IS NULL`, a.id, hash)
		if err != nil || tag.RowsAffected() != 1 {
			return err
		}
		a.hash = hash
	}
	if !a.enabled {
		return nil
	}
	if reason := h.checkApproval(ctx, a); reason != "" {
		return pause(reason)
	}
	ok, err := h.checkRewardLock(ctx, token, a.id, to, amount)
	if err != nil || !ok {
		return pause("LOCK_NOT_CONFIRMED")
	}
	tag, err := h.Pool.Exec(ctx, `UPDATE reward_decisions d SET status='merging',auto_merge=false,merge_note='UNKNOWN'
  FROM projects p JOIN project_contracts c USING(project_id)
  WHERE d.project_id=p.project_id AND d.decision_id=$1 AND d.status='reserving' AND d.auto_merge
    AND d.reserve_tx_hash=$2 AND d.reviewer_id=$3 AND d.head_sha=$4 AND d.recipient_id=$5
    AND d.amount=$6::text::numeric AND d.recipient=$7 AND d.pr_number=$8
    AND d.approved_repo=p.gitea_repository_id AND d.approved_token=c.contract_address
    AND ((lower(d.call_target)=lower(d.approved_token) AND p.owner_id=d.reviewer_id
     AND NOT EXISTS(SELECT FROM reward_policies WHERE project_id=p.project_id))
    OR EXISTS(SELECT FROM reward_evidence e JOIN reward_members m ON m.project_id=p.project_id
    JOIN reward_policies rp ON rp.project_id=p.project_id AND rp.policy=e.policy
    WHERE e.decision_id=d.decision_id AND m.user_id=d.reviewer_id AND m.active
    AND m.version=e.member_version AND m.wallet=e.wallet AND e.wallet=lower(d.signer) AND m.role_key=e.role_key
    AND lower(e.policy)=lower(d.call_target) AND e.call_data=d.call_data))
    AND c.status='deployed' AND c.chain_id=44005
    AND EXISTS(SELECT FROM wallet_bindings WHERE user_id=d.reviewer_id AND chain_id=44005
      AND lower(wallet_address)=lower(d.signer) AND revoked_at IS NULL)
    AND EXISTS(SELECT FROM users u JOIN wallet_bindings b USING(user_id) WHERE u.gitea_user_id=d.recipient_id
      AND b.chain_id=44005 AND b.wallet_address=d.recipient AND b.revoked_at IS NULL)`,
		a.id, a.hash, a.reviewer, a.head, a.author, a.amount, a.recipient, a.number)
	if err != nil || tag.RowsAffected() != 1 {
		return err
	}
	path := gitea.RepositoryAPIPath(a.project.Owner, a.project.Name) + fmt.Sprintf("/pulls/%d/merge", a.number)
	return h.Git.DoRequest(ctx, http.MethodPost, path, a.login, map[string]string{"Do": "merge", "head_commit_id": a.head}, nil)
}
