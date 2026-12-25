package creation

import (
	"context"
	"errors"
	"log"
	"math/big"
	"time"

	"github.com/JeanphiloGong/contribfund/internal/integration/aevum"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Worker struct {
	Pool  *pgxpool.Pool
	Git   gitea.Client
	Chain *aevum.Client
}

func (worker Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		rows, err := worker.Pool.Query(ctx, `SELECT project_id::text FROM project_contracts
            WHERE status IN ('pending','deploying') ORDER BY created_at`)
		if err == nil {
			var ids []string
			ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
			for _, id := range ids {
				if ctx.Err() != nil {
					return
				}
				attempt, cancel := context.WithTimeout(ctx, 20*time.Second)
				if e := worker.process(attempt, id); e != nil {
					log.Printf("project %s: %v", id, e)
				}
				cancel()
			}
		}
		if err != nil {
			log.Printf("scan contracts: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (worker Worker) process(ctx context.Context, id string) error {
	conn, err := worker.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var locked bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(44005, 1)").Scan(&locked); err != nil || !locked {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if _, err := conn.Exec(cleanup, "SELECT pg_advisory_unlock(44005, 1)"); err != nil {
			_ = conn.Hijack().Close(cleanup)
		}
	}()
	var owner, name, wallet, status string
	var repository *int64
	var signed, signature []byte
	var allocation aevum.Allocation
	err = conn.QueryRow(ctx, `
        SELECT p.gitea_owner,p.name,p.gitea_repository_id,c.initial_owner,c.status,c.signed_transaction,c.allocation,c.plan_signature
        FROM projects p JOIN project_contracts c USING (project_id)
        WHERE project_id=$1 AND c.status IN ('pending','deploying')`, id).
		Scan(&owner, &name, &repository, &wallet, &status, &signed, &allocation, &signature)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if repository == nil {
		repo, err := worker.Git.GetOrCreateProjectRepository(ctx, owner, name, id)
		if errors.Is(err, gitea.ErrConflict) {
			_, err = conn.Exec(ctx, "UPDATE project_contracts SET status='failed' WHERE project_id=$1", id)
			return err
		}
		if err != nil {
			return err
		}
		_, err = conn.Exec(ctx, "UPDATE projects SET gitea_repository_id=$2 WHERE project_id=$1", id, repo.ID)
		return err
	}
	plan, err := allocation.Plan()
	if err != nil {
		return err
	}
	symbol := name + "@" + owner
	if status == "pending" {
		var busy bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT FROM project_contracts WHERE status='deploying')").Scan(&busy); err != nil || busy {
			return err
		}
		newTx, err := worker.Chain.SignDeployment(ctx, owner+"/"+name, symbol, common.HexToAddress(wallet), plan, signature)
		if err != nil {
			return err
		}
		raw, err := newTx.MarshalBinary()
		if err != nil {
			return err
		}
		_, err = conn.Exec(ctx, `UPDATE project_contracts SET signed_transaction=$2,
            deployment_tx_hash=$3, status='deploying' WHERE project_id=$1`, id, raw, newTx.Hash().Hex())
		if err != nil {
			return err
		}
		return worker.Chain.RPC.SendTransaction(ctx, newTx)
	}
	var transaction types.Transaction
	if err := transaction.UnmarshalBinary(signed); err != nil {
		return err
	}
	receipt, err := worker.Chain.RPC.TransactionReceipt(ctx, transaction.Hash())
	if errors.Is(err, ethereum.NotFound) {
		return worker.Chain.RPC.SendTransaction(ctx, &transaction)
	}
	if err != nil {
		return err
	}
	if receipt.TxHash != transaction.Hash() || receipt.BlockNumber == nil {
		return errors.New("invalid deployment receipt")
	}
	final, err := worker.Chain.RPC.HeaderByNumber(ctx, big.NewInt(int64(rpc.FinalizedBlockNumber)))
	if err != nil || final.Number.Cmp(receipt.BlockNumber) < 0 {
		return err
	}
	block, err := worker.Chain.RPC.HeaderByNumber(ctx, receipt.BlockNumber)
	if err != nil {
		return err
	}
	if block.Hash() != receipt.BlockHash {
		return errors.New("deployment block is not canonical")
	}
	if receipt.Status == types.ReceiptStatusFailed {
		_, err = conn.Exec(ctx, "UPDATE project_contracts SET status='failed' WHERE project_id=$1", id)
		return err
	}
	if err = worker.Chain.CheckDeployment(ctx, &transaction, receipt, owner+"/"+name, symbol, common.HexToAddress(wallet), plan); err != nil {
		return err
	}
	_, err = conn.Exec(ctx, `UPDATE project_contracts SET status='deployed',contract_address=$2
        WHERE project_id=$1`, id, receipt.ContractAddress.Hex())
	return err
}
