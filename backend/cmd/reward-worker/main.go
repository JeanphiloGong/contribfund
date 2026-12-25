package main

import (
	"context"
	"crypto/ecdsa"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/JeanphiloGong/contribfund/internal/contribution"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

//go:embed share.json
var shareJSON string

type worker struct {
	db    *pgx.Conn
	chain *ethclient.Client
	git   gitea.Client
	sdk   abi.ABI
	key   *ecdsa.PrivateKey
	from  common.Address
}

type award struct {
	id                                   uuid.UUID
	status, repoOwner, name, head, merge string
	reserveHash, template                string
	repo, pr, author                     int64
	token, to                            common.Address
	amount                               *big.Int
	lock, key                            common.Hash
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, name := range []string{"LAB_DB", "ETH_RPC_URL", "GITEA", "REWARD_KEY_FILE"} {
		if os.Getenv(name) == "" {
			return fmt.Errorf("missing %s", name)
		}
	}
	key, err := crypto.LoadECDSA(os.Getenv("REWARD_KEY_FILE"))
	if err != nil {
		return errors.New("cannot load executor key")
	}
	w := worker{key: key, from: crypto.PubkeyToAddress(key.PublicKey)}
	w.sdk, err = abi.JSON(strings.NewReader(shareJSON))
	if err != nil {
		return err
	}
	w.git = gitea.Client{
		BaseURL: os.Getenv("GITEA"), Token: os.Getenv("GITEA_READ_TOKEN"),
		HTTP: &http.Client{Timeout: 10 * time.Second},
	}
	w.chain, err = ethclient.DialContext(ctx, os.Getenv("ETH_RPC_URL"))
	if err != nil {
		return errors.New("cannot connect to reward RPC")
	}
	defer w.chain.Close()
	chainID, err := w.chain.ChainID(ctx)
	if err != nil || chainID.Cmp(big.NewInt(44005)) != 0 {
		return errors.New("expected chain 44005")
	}
	w.db, err = pgx.Connect(ctx, os.Getenv("LAB_DB"))
	if err != nil {
		return errors.New("cannot connect to reward database")
	}
	defer w.db.Close(context.Background())

	// The session owns the lock until this single pass closes its connection.
	var acquired bool
	if err := w.db.QueryRow(ctx, "SELECT pg_try_advisory_lock(44005, 404)").Scan(&acquired); err != nil {
		return err
	}
	if !acquired {
		log.Print("reward worker already running")
		return nil
	}
	log.Print("executor ", w.from)
	// Resume existing attempts first. Newly signed transactions wait for the next pass.
	rows, err := w.db.Query(ctx, `SELECT decision_id FROM reward_decisions
		WHERE status IN ('merging','merged','retry','submitted')
		ORDER BY (status='submitted') DESC,created_at,decision_id`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := w.step(ctx, id); err != nil {
			if errors.Is(err, errStoreReward) {
				return fmt.Errorf("%s: %w", id, err)
			}
			log.Printf("%s paused: %v", id, err)
		}
	}
	return ctx.Err()
}

func (w *worker) step(ctx context.Context, id uuid.UUID) error {
	a := award{id: id, lock: common.BytesToHash(id[:])}
	var token, to, units, hash string
	var key, raw []byte
	err := w.db.QueryRow(ctx, `
		SELECT d.status,p.gitea_owner,p.name,p.gitea_repository_id,d.pr_number,
		       d.recipient_id,d.head_sha,c.contract_address,coalesce(d.recipient,''),
		       d.amount::text,coalesce(d.reserve_tx_hash,''),coalesce(f.merge_sha,''),f.merge_key,
		       coalesce(t.tx_hash,''),t.signed_transaction,'corporate'::text
		FROM reward_decisions d JOIN projects p USING(project_id)
		JOIN project_contracts c USING(project_id)
		LEFT JOIN contributions f USING(project_id,decision_id)
		LEFT JOIN reward_attempts t ON t.decision_id=d.decision_id AND t.status='submitted'
		WHERE d.decision_id=$1 AND c.status='deployed' AND c.chain_id=44005
		  AND d.status IN ('merging','merged','retry','submitted')`, id).Scan(
		&a.status, &a.repoOwner, &a.name, &a.repo, &a.pr, &a.author, &a.head, &token, &to,
		&units, &a.reserveHash, &a.merge, &key, &hash, &raw, &a.template)
	if err != nil {
		return err
	}
	a.key = common.BytesToHash(key)
	if a.status != "submitted" {
		if err := w.verifyMerge(ctx, &a); err != nil {
			return err
		}
		if a.status == "no_reward" {
			return nil
		}
	}
	if !common.IsHexAddress(token) || !common.IsHexAddress(to) {
		return errors.New("invalid award address")
	}
	a.token, a.to = common.HexToAddress(token), common.HexToAddress(to)
	a.amount, _ = new(big.Int).SetString(units, 10)
	if a.status == "submitted" {
		return w.resume(ctx, a, hash, raw)
	}
	if err := w.eligible(ctx, a); err != nil {
		return err
	}
	return w.prepare(ctx, a)
}

func (w *worker) verifyMerge(ctx context.Context, a *award) error {
	path := gitea.RepositoryAPIPath(a.repoOwner, a.name)
	var repo gitea.Repository
	if err := w.git.DoRequest(ctx, http.MethodGet, path, "", nil, &repo); err != nil {
		return err
	}
	if repo.ID != a.repo {
		return errors.New("repository mismatch")
	}
	var pr gitea.PullRequest
	if err := w.git.DoRequest(ctx, http.MethodGet, fmt.Sprintf("%s/pulls/%d", path, a.pr), "", nil, &pr); err != nil {
		return err
	}
	if pr.Number != a.pr || a.head == "" || pr.Head.SHA != a.head || pr.Author.ID != a.author {
		return errors.New("review mismatch")
	}
	key, err := contribution.MergeKey(a.repo, repo.DefaultBranch, contribution.Merge{
		Repo: pr.Base.Repo.ID, Author: pr.Author.ID, Merged: pr.Merged, Base: pr.Base.Ref, SHA: pr.MergeSHA,
	})
	if err != nil {
		return err
	}
	var commit struct{ SHA string }
	if err := w.git.DoRequest(ctx, http.MethodGet, path+"/git/commits/"+pr.MergeSHA, "", nil, &commit); err != nil {
		return err
	}
	if !strings.EqualFold(commit.SHA, pr.MergeSHA) {
		return errors.New("merge commit mismatch")
	}
	if a.status != "merging" {
		if !strings.EqualFold(a.merge, pr.MergeSHA) || a.key != key {
			return errors.New("contribution mismatch")
		}
		return nil
	}

	// Recheck the reviewed decision after the remote reads. A conflicting
	// contribution key rolls back the status change in the same statement.
	a.merge, a.key = pr.MergeSHA, key
	return w.db.QueryRow(ctx, `
		WITH accepted AS (
			UPDATE reward_decisions d
			SET status=CASE WHEN d.amount=0 THEN 'no_reward' ELSE 'merged' END
			FROM projects p
			WHERE d.project_id=p.project_id AND d.decision_id=$1 AND d.head_sha=$2
			  AND d.recipient_id=$3 AND d.status='merging'
			  AND p.gitea_repository_id=$6 AND d.pr_number=$7
			RETURNING d.decision_id,d.project_id,d.status
		)
		INSERT INTO contributions(decision_id,project_id,merge_sha,merge_key)
		SELECT decision_id,project_id,$4,$5 FROM accepted
		RETURNING (SELECT status FROM accepted)`,
		a.id, a.head, a.author, a.merge, a.key[:], a.repo, a.pr).Scan(&a.status)
}

func (w *worker) read(ctx context.Context, token common.Address, block *big.Int, name string, args ...any) ([]any, error) {
	data, err := w.sdk.Pack(name, args...)
	if err != nil {
		return nil, err
	}
	raw, err := w.chain.CallContract(ctx, ethereum.CallMsg{To: &token, Data: data}, block)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s", name)
	}
	return w.sdk.Unpack(name, raw)
}

func (w *worker) eligible(ctx context.Context, a award) error {
	if a.to == (common.Address{}) || a.key == (common.Hash{}) {
		return errors.New("invalid award")
	}
	var active bool
	err := w.db.QueryRow(ctx, `SELECT EXISTS(
		SELECT FROM users u JOIN wallet_bindings b USING(user_id)
		WHERE u.gitea_user_id=$1 AND lower(b.wallet_address)=$2
		  AND b.chain_id=44005 AND b.revoked_at IS NULL)`,
		a.author, strings.ToLower(a.to.Hex())).Scan(&active)
	if err != nil {
		return err
	}
	if !active {
		return errors.New("recipient binding changed")
	}

	for _, block := range []*big.Int{big.NewInt(int64(rpc.FinalizedBlockNumber)), nil} {
		grant, err := w.read(ctx, a.token, block, "rewardExecutor")
		if err != nil {
			return err
		}
		if grant[0] != w.from {
			return errors.New("executor unavailable")
		}
		owner, err := w.read(ctx, a.token, block, "owner")
		if err != nil {
			return err
		}
		if owner[0] == w.from {
			return errors.New("executor is now the share owner")
		}
		lock, err := w.read(ctx, a.token, block, "reservations", a.lock)
		if err != nil {
			return err
		}
		if lock[0] != a.to || lock[1].(*big.Int).Cmp(a.amount) != 0 || lock[2] != uint8(1) {
			return errors.New("lock mismatch")
		}
		used, err := w.read(ctx, a.token, block, "contributionIssued", a.key)
		if err != nil {
			return err
		}
		if used[0].(bool) {
			return errors.New("contribution already issued")
		}
	}
	return nil
}
