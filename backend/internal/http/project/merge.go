package projecthttp

import (
	"context"
	_ "embed"
	"errors"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

//go:embed reward-lock.json
var rewardLockJSON string

func (h Handler) checkRewardLock(ctx context.Context, token common.Address, id uuid.UUID, to common.Address, amount *big.Int) (bool, error) {
	sdk, err := abi.JSON(strings.NewReader(rewardLockJSON))
	if err != nil {
		return false, err
	}
	input, err := sdk.Pack("reservations", common.BytesToHash(id[:]))
	if err != nil {
		return false, err
	}
	for _, block := range []*big.Int{big.NewInt(int64(rpc.FinalizedBlockNumber)), nil} {
		raw, err := h.Chain.RPC.CallContract(ctx, ethereum.CallMsg{To: &token, Data: input}, block)
		if err != nil {
			return false, err
		}
		fields, err := sdk.Unpack("reservations", raw)
		if err != nil {
			return false, err
		}
		if fields[0].(common.Address) != to || fields[1].(*big.Int).Cmp(amount) != 0 || fields[2].(uint8) != 1 {
			return false, nil
		}
	}
	return true, nil
}

func (h Handler) MergePull(w http.ResponseWriter, r *http.Request) {
	p, ok := h.find(w, r)
	if !ok {
		return
	}
	var in struct {
		DecisionID string `json:"decisionId"`
		HeadSHA    string `json:"headSha"`
		Reward     struct{ Amount, Reason string }
	}
	if !h.input(w, r, &in) {
		return
	}
	n, err := strconv.ParseInt(chi.URLParam(r, "pr"), 10, 64)
	amount, valid := new(big.Int).SetString(in.Reward.Amount, 10)
	if err != nil || n < 1 || !valid || amount.Sign() < 0 || amount.BitLen() > 256 ||
		amount.String() != in.Reward.Amount || in.HeadSHA == "" || strings.TrimSpace(in.Reward.Reason) == "" {
		fail(w, 422, "INVALID_DECISION")
		return
	}
	if p.Repository == nil || p.Address == nil {
		fail(w, 409, "PROJECT_NOT_READY")
		return
	}
	ctx := r.Context()
	repoPath := gitea.RepositoryAPIPath(p.Owner, p.Name)
	path := repoPath + "/pulls/" + strconv.FormatInt(n, 10)
	user, _ := identityhttp.AuthenticatedUserFromContext(ctx)
	check, err := h.inspectMerge(ctx, p, n, in.HeadSHA, user.GiteaLogin)
	if err != nil {
		fail(w, 502, "GITEA_UNAVAILABLE")
		return
	}
	if check.Head == "" {
		fail(w, 409, "REVIEW_STALE")
		return
	}
	if !check.ready() {
		fail(w, 409, "MERGE_BLOCKED")
		return
	}
	if amount.Sign() > 0 {
		readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		signer, err := h.reservationSigner(readCtx, common.HexToAddress(*p.Address))
		cancel()
		if err != nil {
			fail(w, 502, "CHAIN_UNAVAILABLE")
			return
		}
		if signer == (common.Address{}) {
			fail(w, 403, "REWARD_NOT_AUTHORIZED")
			return
		}
	}
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var recipient *string
	if amount.Sign() > 0 {
		err = tx.QueryRow(ctx, `SELECT wallet_address FROM users JOIN wallet_bindings USING(user_id)
            WHERE gitea_user_id=$1 AND chain_id=44005 AND revoked_at IS NULL FOR SHARE`, check.Author).Scan(&recipient)
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, 422, "WALLET_BINDING_REQUIRED")
			return
		}
		if err != nil {
			internal(w, err)
			return
		}
	}
	var id uuid.UUID
	status := "merging"
	if in.DecisionID == "" {
		id = uuid.New()
		if amount.Sign() > 0 {
			status = "reserving"
		}
		tag, err := tx.Exec(ctx, `INSERT INTO reward_decisions
            (decision_id,project_id,pr_number,head_sha,reviewer_id,recipient_id,recipient,amount,reason,status)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8::text::numeric,$9,$10) ON CONFLICT DO NOTHING`,
			id, p.ID, n, in.HeadSHA, user.ID, check.Author, recipient, in.Reward.Amount, in.Reward.Reason, status)
		if err != nil {
			internal(w, err)
			return
		}
		if tag.RowsAffected() != 1 {
			fail(w, 409, "DECISION_EXISTS")
			return
		}
	} else {
		id, err = uuid.Parse(in.DecisionID)
		if err != nil || recipient == nil {
			fail(w, 422, "INVALID_DECISION")
			return
		}
		tag, err := tx.Exec(ctx, `UPDATE reward_decisions SET status='merging'
            WHERE decision_id=$1 AND project_id=$2 AND pr_number=$3 AND head_sha=$4
            AND reviewer_id=$5 AND recipient_id=$6 AND recipient=$7 AND amount=$8::text::numeric
            AND reason=$9 AND status='reserving' AND reserve_tx_hash IS NOT NULL`,
			id, p.ID, n, in.HeadSHA, user.ID, check.Author, *recipient, in.Reward.Amount, in.Reward.Reason)
		if err != nil {
			internal(w, err)
			return
		}
		if tag.RowsAffected() != 1 {
			fail(w, 409, "DECISION_NOT_READY")
			return
		}
		readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		locked, err := h.checkRewardLock(readCtx, common.HexToAddress(*p.Address), id, common.HexToAddress(*recipient), amount)
		if err != nil {
			fail(w, 502, "CHAIN_UNAVAILABLE")
			return
		}
		if !locked {
			fail(w, 409, "LOCK_NOT_CONFIRMED")
			return
		}
	}
	// Only the transaction that commits the transition to merging may send the POST.
	if err = tx.Commit(ctx); err != nil {
		internal(w, err)
		return
	}
	if status == "reserving" {
		send(w, 202, map[string]any{"decisionId": id, "status": status, "needsReview": false})
		return
	}
	err = h.Git.DoRequest(ctx, http.MethodPost, path+"/merge", user.GiteaLogin,
		map[string]string{"Do": "merge", "head_commit_id": in.HeadSHA}, nil)
	send(w, 202, map[string]any{"decisionId": id, "status": "merging", "needsReview": err != nil})
}
