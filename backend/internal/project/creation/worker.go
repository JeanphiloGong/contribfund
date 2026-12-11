package creation

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/JeanphiloGong/contribfund/internal/integration/aevum"
	"github.com/JeanphiloGong/contribfund/internal/integration/gitea"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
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
		step, cancel := context.WithTimeout(ctx, 20*time.Second)
		if err := worker.process(step); err != nil && ctx.Err() == nil {
			log.Printf("provisioning: %v", err)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (worker Worker) process(ctx context.Context) error {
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
	var id, owner, name, symbol, wallet, step string
	var signed []byte
	err = conn.QueryRow(ctx, `
        SELECT p.project_id::text, p.gitea_owner, p.slug, p.token_symbol, p.initial_owner, q.step, q.signed_transaction
        FROM project_provisioning q JOIN projects p USING (project_id)
        WHERE q.status IN ('pending', 'unknown') AND q.next_retry_at <= now()
          AND (q.step = 'create_repository' OR q.signed_transaction IS NOT NULL OR NOT EXISTS (
            SELECT 1 FROM project_provisioning WHERE signed_transaction IS NOT NULL AND status IN ('pending', 'unknown')
          ))
        ORDER BY q.next_retry_at, q.operation_id LIMIT 1
    `).Scan(&id, &owner, &name, &symbol, &wallet, &step, &signed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = conn.Exec(ctx, `
        UPDATE project_provisioning SET attempts = attempts + 1, updated_at = now(),
            next_retry_at = now() + interval '5 seconds' WHERE project_id = $1`, id); err != nil {
		return err
	}
	if step == "create_repository" {
		repo, err := worker.Git.EnsureRepository(ctx, owner, name, id)
		if errors.Is(err, gitea.ErrConflict) {
			return finish(ctx, conn, id, "REPOSITORY_CONFLICT", "")
		}
		if err != nil {
			return err
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, "UPDATE projects SET gitea_repository_id = $2 WHERE project_id = $1", id, repo.ID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `
            UPDATE project_provisioning SET step = 'deploy_token', next_retry_at = now(), updated_at = now()
            WHERE project_id = $1`, id); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	var transaction types.Transaction
	if signed == nil {
		newTx, err := worker.Chain.SignDeployment(ctx, owner+"/"+name, symbol, common.HexToAddress(wallet))
		if err != nil {
			return err
		}
		raw, err := newTx.MarshalBinary()
		if err != nil {
			return err
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, `
            UPDATE project_provisioning SET signed_transaction = $2, status = 'unknown', updated_at = now()
            WHERE project_id = $1`, id, raw); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE projects SET deployment_tx_hash = $2 WHERE project_id = $1", id, newTx.Hash().Hex()); err != nil {
			return err
		}
		if err = tx.Commit(ctx); err != nil {
			return err
		}
		return worker.Chain.RPC.SendTransaction(ctx, newTx)
	}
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
	if receipt.Status != types.ReceiptStatusSuccessful {
		return finish(ctx, conn, id, "DEPLOYMENT_REVERTED", "")
	}
	if err = worker.Chain.CheckDeployment(ctx, &transaction, receipt, owner+"/"+name, symbol, common.HexToAddress(wallet)); err != nil {
		return err
	}
	return finish(ctx, conn, id, "", receipt.ContractAddress.Hex())
}

func finish(ctx context.Context, conn *pgxpool.Conn, id, failure, address string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	projectStatus, operationStatus := "active", "confirmed"
	if failure != "" {
		projectStatus, operationStatus = "failed", "failed"
	}
	if _, err = tx.Exec(ctx, `
        UPDATE projects SET status = $2, token_contract_address = NULLIF($3, '') WHERE project_id = $1
    `, id, projectStatus, address); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
        UPDATE project_provisioning SET status = $2, last_error_code = NULLIF($3, ''), updated_at = now()
        WHERE project_id = $1`, id, operationStatus, failure); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
