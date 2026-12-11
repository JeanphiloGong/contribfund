package projecthttp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/JeanphiloGong/contribfund/internal/project/rules"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (h Handler) Webhook(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		fail(w, 400, "INVALID_WEBHOOK")
		return
	}
	signature, err := hex.DecodeString(r.Header.Get("X-Gitea-Signature"))
	mac := hmac.New(sha256.New, []byte(h.WebhookSecret))
	mac.Write(raw)
	if h.WebhookSecret == "" || err != nil || !hmac.Equal(mac.Sum(nil), signature) {
		fail(w, 403, "INVALID_WEBHOOK_SIGNATURE")
		return
	}
	if r.Header.Get("X-Gitea-Event") != "pull_request" {
		w.WriteHeader(204)
		return
	}
	var hook struct {
		Action      string            `json:"action"`
		Number      int64             `json:"number"`
		PullRequest gitea.PullRequest `json:"pull_request"`
		Repository  gitea.Repository  `json:"repository"`
	}
	delivery := r.Header.Get("X-Gitea-Delivery")
	if json.Unmarshal(raw, &hook) != nil || delivery == "" || len(delivery) > 128 {
		fail(w, 400, "INVALID_WEBHOOK")
		return
	}
	if hook.Action != "closed" {
		w.WriteHeader(204)
		return
	}
	if hook.Number == 0 {
		hook.Number = hook.PullRequest.Number
	}
	if hook.Number < 1 {
		fail(w, 400, "INVALID_WEBHOOK")
		return
	}
	ctx := r.Context()
	var projectID, owner, name string
	var ownerGitID int64
	err = h.Pool.QueryRow(ctx, `
        SELECT p.project_id::text,p.gitea_owner,p.slug,u.gitea_user_id
        FROM projects p JOIN users u ON u.user_id=p.owner_id WHERE p.gitea_repository_id=$1`,
		hook.Repository.ID).Scan(&projectID, &owner, &name, &ownerGitID)
	if errors.Is(err, pgx.ErrNoRows) {
		w.WriteHeader(204)
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	var seen bool
	if err = h.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM gitea_deliveries WHERE delivery_id=$1)", delivery).Scan(&seen); err != nil {
		internal(w, err)
		return
	}
	if seen {
		send(w, 200, map[string]any{"status": "recorded"})
		return
	}

	path := gitea.RepoPath(owner, name)
	var repo gitea.Repository
	var pr gitea.PullRequest
	if err = h.Git.Request(ctx, http.MethodGet, path, "", nil, &repo); err == nil {
		err = h.Git.Request(ctx, http.MethodGet, path+"/pulls/"+strconv.FormatInt(hook.Number, 10), "", nil, &pr)
	}
	if err != nil {
		fail(w, 502, "GITEA_UNAVAILABLE")
		return
	}
	sha, shaErr := hex.DecodeString(pr.MergeSHA)
	if !pr.Merged || repo.ID != hook.Repository.ID || pr.Base.Repo.ID != repo.ID ||
		pr.Number != hook.Number || pr.Base.Ref != repo.DefaultBranch ||
		shaErr != nil || (len(sha) != 20 && len(sha) != 32) || pr.Author.ID < 1 {
		w.WriteHeader(204)
		return
	}
	var file struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	err = h.Git.Request(ctx, http.MethodGet, path+"/contents/.contribfund/rules.yaml?ref="+url.QueryEscape(pr.MergeSHA), "", nil, &file)
	if errors.Is(err, gitea.ErrMissing) {
		fail(w, 422, "RULES_UNAVAILABLE")
		return
	}
	if err != nil {
		fail(w, 502, "GITEA_UNAVAILABLE")
		return
	}
	decoded, err := base64.StdEncoding.DecodeString(file.Content)
	if err != nil || file.Encoding != "base64" || len(decoded) > 8192 {
		fail(w, 422, "INVALID_RULES")
		return
	}
	policy, hash, err := sharerules.Parse(decoded, ownerGitID)
	if err != nil {
		fail(w, 422, "INVALID_RULES")
		return
	}
	id := crypto.Keccak256Hash([]byte(projectID + "/" + strconv.FormatInt(pr.Number, 10))).Hex()
	duplicate, err := h.recordContribution(ctx, delivery, projectID, id, pr, policy, hash)
	if err != nil {
		internal(w, err)
		return
	}
	status := 202
	if duplicate {
		status = 200
	}
	send(w, status, map[string]any{"status": "recorded"})
}

func (h Handler) recordContribution(ctx context.Context, delivery, projectID, id string, pr gitea.PullRequest, policy sharerules.Policy, hash string) (bool, error) {
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	saved, err := tx.Exec(ctx, "INSERT INTO gitea_deliveries VALUES ($1) ON CONFLICT DO NOTHING", delivery)
	if err != nil {
		return false, err
	}
	if saved.RowsAffected() == 0 {
		return true, tx.Commit(ctx)
	}
	var exists bool
	if err = tx.QueryRow(ctx, `
        SELECT EXISTS (SELECT 1 FROM contribution_events WHERE project_id=$1 AND (pr_number=$2 OR merge_commit_sha=$3))
    `, projectID, pr.Number, pr.MergeSHA).Scan(&exists); err != nil {
		return false, err
	}
	if exists {
		return true, tx.Commit(ctx)
	}
	var ruleID uuid.UUID
	err = tx.QueryRow(ctx, `
        INSERT INTO project_rules (rule_id,project_id,version,rule_hash,min_shares,max_shares,approver_gitea_id,source_commit_sha)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
        ON CONFLICT (project_id,version) DO UPDATE SET rule_hash=EXCLUDED.rule_hash
        WHERE project_rules.rule_hash=EXCLUDED.rule_hash RETURNING rule_id
    `, uuid.New(), projectID, policy.Version, hash, policy.Issuance.Min, policy.Issuance.Max,
		policy.Issuance.Approvers[0].GiteaUserID, pr.MergeSHA).Scan(&ruleID)
	if err != nil {
		return false, err
	}
	saved, err = tx.Exec(ctx, `
        INSERT INTO contribution_events (contribution_id,project_id,pr_number,author_gitea_id,title,merge_commit_sha,base_branch,rule_id)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING
    `, id, projectID, pr.Number, pr.Author.ID, pr.Title, pr.MergeSHA, pr.Base.Ref, ruleID)
	if err != nil {
		return false, err
	}
	return saved.RowsAffected() == 0, tx.Commit(ctx)
}

type contribution struct {
	ID        string  `json:"contributionId"`
	PR        int64   `json:"pullRequestNumber"`
	Author    string  `json:"authorGiteaUserId"`
	SHA       string  `json:"mergeCommitSha"`
	Branch    string  `json:"baseBranch"`
	Title     string  `json:"title"`
	Version   int     `json:"ruleVersion"`
	RuleHash  string  `json:"ruleHash"`
	Min       string  `json:"minShares"`
	Max       string  `json:"maxShares"`
	Recipient *string `json:"recipient"`
	Amount    *string `json:"approvedShares"`
	Reason    *string `json:"reason"`
	Hash      *string `json:"transactionHash"`
	Issued    bool    `json:"issued"`
}

func (h Handler) Contributions(w http.ResponseWriter, r *http.Request) {
	p, ok := h.find(w, r)
	if !ok {
		return
	}
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	if user.ID != p.OwnerID {
		fail(w, 403, "CONTRIBUTION_APPROVAL_DENIED")
		return
	}
	rows, err := h.Pool.Query(r.Context(), `
        SELECT c.contribution_id,c.pr_number,c.author_gitea_id::text,c.merge_commit_sha,c.base_branch,c.title,
            q.version,q.rule_hash,q.min_shares::text,q.max_shares::text,c.recipient,c.amount::text,c.reason,c.tx_hash,c.issued
        FROM contribution_events c JOIN project_rules q USING(rule_id)
        WHERE c.project_id=$1 ORDER BY c.pr_number DESC`, p.ID)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	items := []contribution{}
	for rows.Next() {
		var c contribution
		err = rows.Scan(&c.ID, &c.PR, &c.Author, &c.SHA, &c.Branch, &c.Title, &c.Version, &c.RuleHash, &c.Min, &c.Max, &c.Recipient, &c.Amount, &c.Reason, &c.Hash, &c.Issued)
		if err != nil {
			internal(w, err)
			return
		}
		items = append(items, c)
	}
	if err = rows.Err(); err != nil {
		internal(w, err)
		return
	}
	send(w, 200, map[string]any{"data": items})
}

func (h Handler) issuer(w http.ResponseWriter, r *http.Request) (projectRecord, string, bool) {
	p, ok := h.find(w, r)
	if !ok {
		return p, "", false
	}
	u, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	if u.ID != p.OwnerID || u.ActiveWalletBinding == nil ||
		!strings.EqualFold(p.InitialOwner, u.ActiveWalletBinding.WalletAddress) {
		fail(w, 403, "CONTRIBUTION_APPROVAL_DENIED")
		return p, "", false
	}
	if p.Contract == nil {
		fail(w, 409, "TOKEN_NOT_READY")
		return p, "", false
	}
	return p, u.ID, true
}

func (h Handler) Approve(w http.ResponseWriter, r *http.Request) {
	p, reviewer, ok := h.issuer(w, r)
	if !ok {
		return
	}
	var in struct {
		Shares string `json:"shares"`
		Reason string `json:"reason"`
	}
	if !h.input(w, r, &in) {
		return
	}
	amount, err := strconv.ParseInt(in.Shares, 10, 64)
	in.Reason = strings.TrimSpace(in.Reason)
	if err != nil || amount < 1 || in.Reason == "" || len(in.Reason) > 2000 {
		fail(w, 422, "INVALID_APPROVAL")
		return
	}
	ctx := r.Context()
	contract := common.HexToAddress(*p.Contract)
	reserve, err := h.Chain.Read(ctx, contract, nil, "reserve")
	if err != nil {
		fail(w, 502, "CHAIN_UNAVAILABLE")
		return
	}
	supply, err := h.Chain.Read(ctx, contract, nil, "totalSupply")
	if err != nil {
		fail(w, 502, "CHAIN_UNAVAILABLE")
		return
	}
	if new(big.Int).Add(supply.(*big.Int), big.NewInt(amount)).Cmp(reserve.(*big.Int)) > 0 {
		fail(w, 422, "INSUFFICIENT_RESERVE")
		return
	}
	id := chi.URLParam(r, "contribution_id")
	var recipient string
	err = h.Pool.QueryRow(ctx, `
        UPDATE contribution_events c SET amount=$3,reason=$4,reviewer=$5,recipient=b.wallet_address
        FROM project_rules q, users author, users actor, wallet_bindings b
        WHERE c.project_id=$1 AND c.contribution_id=$2 AND q.rule_id=c.rule_id
          AND actor.user_id=$5 AND actor.gitea_user_id=q.approver_gitea_id
          AND $3 BETWEEN q.min_shares AND q.max_shares
          AND author.gitea_user_id=c.author_gitea_id AND b.user_id=author.user_id AND b.chain_id=44005 AND b.revoked_at IS NULL
          AND NOT c.issued AND c.tx_hash IS NULL
          AND (c.amount IS NULL OR (c.amount=$3 AND c.reason=$4 AND c.recipient=b.wallet_address))
        RETURNING c.recipient`, p.ID, id, amount, in.Reason, reviewer).Scan(&recipient)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 409, "APPROVAL_UNAVAILABLE")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	send(w, 200, map[string]any{"contributionId": id, "status": "awaiting_wallet_signature", "recipient": recipient, "shares": strconv.FormatInt(amount, 10)})
}

func (h Handler) Issuance(w http.ResponseWriter, r *http.Request) {
	p, _, ok := h.issuer(w, r)
	if !ok {
		return
	}
	var in struct {
		Hash string `json:"transactionHash"`
	}
	if !h.input(w, r, &in) {
		return
	}
	id := chi.URLParam(r, "contribution_id")
	ctx := r.Context()
	var recipient string
	var amount int64
	var savedHash *string
	var issued bool
	err := h.Pool.QueryRow(ctx, `
        SELECT recipient,amount,tx_hash,issued FROM contribution_events
        WHERE project_id=$1 AND contribution_id=$2 AND amount IS NOT NULL`, p.ID, id).
		Scan(&recipient, &amount, &savedHash, &issued)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "APPROVAL_NOT_FOUND")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}

	if savedHash != nil && in.Hash != "" && !strings.EqualFold(*savedHash, in.Hash) {
		fail(w, 409, "ISSUANCE_HASH_CONFLICT")
		return
	}
	if savedHash != nil {
		in.Hash = *savedHash
	}
	contract := common.HexToAddress(*p.Contract)
	event := h.Chain.ABI.Events["ContributionSharesIssued"]
	topics := [][]common.Hash{{event.ID}, {common.HexToHash(id)}, {common.BytesToHash(common.HexToAddress(recipient).Bytes())}}
	if in.Hash == "" {
		deployment, err := h.Chain.RPC.TransactionReceipt(ctx, common.HexToHash(*p.TxHash))
		if err != nil || deployment.BlockNumber == nil {
			fail(w, 502, "CHAIN_UNAVAILABLE")
			return
		}
		logs, err := h.Chain.RPC.FilterLogs(ctx, ethereum.FilterQuery{FromBlock: deployment.BlockNumber, Addresses: []common.Address{contract}, Topics: topics})
		if err != nil {
			fail(w, 502, "CHAIN_UNAVAILABLE")
			return
		}
		if len(logs) == 0 {
			send(w, 202, map[string]any{"status": "not_observed"})
			return
		}
		in.Hash = logs[0].TxHash.Hex()
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(in.Hash, "0x"))
	if err != nil || len(raw) != 32 {
		fail(w, 400, "INVALID_TRANSACTION_HASH")
		return
	}
	hash := common.BytesToHash(raw)
	chainTx, _, err := h.Chain.RPC.TransactionByHash(ctx, hash)
	if errors.Is(err, ethereum.NotFound) {
		send(w, 202, map[string]any{"status": "unknown", "transactionHash": hash.Hex()})
		return
	}
	if err != nil {
		fail(w, 502, "CHAIN_UNAVAILABLE")
		return
	}
	expected, err := h.Chain.ABI.Pack("issueForContribution", common.HexToHash(id), common.HexToAddress(recipient), big.NewInt(amount))
	if err != nil {
		internal(w, err)
		return
	}
	sender, err := types.Sender(types.LatestSignerForChainID(big.NewInt(44005)), chainTx)
	if err != nil || chainTx.To() == nil || *chainTx.To() != contract ||
		sender != common.HexToAddress(p.InitialOwner) || !hmac.Equal(expected, chainTx.Data()) {
		fail(w, 422, "ISSUANCE_TRANSACTION_MISMATCH")
		return
	}
	updated, err := h.Pool.Exec(ctx, `
        UPDATE contribution_events SET tx_hash=$3
        WHERE project_id=$1 AND contribution_id=$2 AND (tx_hash IS NULL OR tx_hash=$3)`, p.ID, id, hash.Hex())
	if err != nil {
		internal(w, err)
		return
	}
	if updated.RowsAffected() != 1 {
		fail(w, 409, "ISSUANCE_HASH_CONFLICT")
		return
	}
	receipt, err := h.Chain.RPC.TransactionReceipt(ctx, hash)
	if errors.Is(err, ethereum.NotFound) {
		send(w, 202, map[string]any{"status": "submitted", "transactionHash": hash.Hex()})
		return
	}
	if err != nil {
		fail(w, 502, "CHAIN_UNAVAILABLE")
		return
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		if !issued {
			_, err = h.Pool.Exec(ctx, "UPDATE contribution_events SET tx_hash=NULL WHERE contribution_id=$1 AND tx_hash=$2 AND NOT issued", id, hash.Hex())
			if err != nil {
				internal(w, err)
				return
			}
		}
		send(w, 200, map[string]any{"status": "reverted", "transactionHash": hash.Hex()})
		return
	}
	found := false
	for _, entry := range receipt.Logs {
		if entry.Address == contract && len(entry.Topics) == len(topics) &&
			entry.Topics[0] == topics[0][0] && entry.Topics[1] == topics[1][0] && entry.Topics[2] == topics[2][0] &&
			new(big.Int).SetBytes(entry.Data).Cmp(big.NewInt(amount)) == 0 {
			found = true
		}
	}
	if !found {
		fail(w, 422, "ISSUANCE_EVENT_MISMATCH")
		return
	}
	_, err = h.Pool.Exec(ctx, "UPDATE contribution_events SET issued=true WHERE contribution_id=$1 AND tx_hash=$2", id, hash.Hex())
	if err != nil {
		internal(w, err)
		return
	}
	send(w, 200, map[string]any{"contributionId": id, "status": "issued", "transactionHash": hash.Hex(), "issuedShares": strconv.FormatInt(amount, 10)})
}
