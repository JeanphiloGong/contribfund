package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/core/types"
)

var errStoreReward = errors.New("cannot store signed reward")

func (w *worker) prepare(ctx context.Context, a award) error {
	// The session lock serializes signing for the database's dedicated executor.
	var busy bool
	err := w.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM reward_attempts WHERE status='submitted')").Scan(&busy)
	if err != nil || busy {
		return err
	}

	data, err := w.sdk.Pack("releaseReward", a.lock, a.key)
	if err != nil {
		return err
	}
	nonce, err := w.chain.PendingNonceAt(ctx, w.from)
	if err != nil {
		return err
	}
	price, err := w.chain.SuggestGasPrice(ctx)
	if err != nil {
		return err
	}
	gas, err := w.chain.EstimateGas(ctx, ethereum.CallMsg{From: w.from, To: &a.token, GasPrice: price, Data: data})
	if err != nil {
		return err
	}

	tx, err := w.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `
		SELECT FROM reward_decisions d
		JOIN contributions f USING(project_id,decision_id)
		JOIN project_contracts c USING(project_id)
		JOIN users u ON u.gitea_user_id=d.recipient_id
		JOIN wallet_bindings b ON b.user_id=u.user_id AND b.chain_id=c.chain_id
		WHERE d.decision_id=$1 AND d.status=$2 AND d.reserve_tx_hash=$3
		  AND d.amount>0 AND d.amount::text=$4 AND lower(d.recipient)=lower($5)
		  AND lower(b.wallet_address)=lower(d.recipient) AND b.revoked_at IS NULL
		  AND c.chain_id=44005 AND c.status='deployed' AND lower(c.contract_address)=lower($6)
		  AND f.merge_key=$7 AND f.merge_sha=$8 AND d.recipient_id=$9 AND d.head_sha=$10
		  AND d.pr_number=$11
		  AND (SELECT CASE d.status
		        WHEN 'merged' THEN count(*)=0
		        WHEN 'retry' THEN count(*)=1 AND bool_and(status='reverted')
		       END FROM reward_attempts WHERE decision_id=d.decision_id)
		FOR UPDATE OF d FOR SHARE OF b,c,f,u`,
		a.id, a.status, a.reserveHash, a.amount.String(), a.to.Hex(), a.token.Hex(),
		a.key[:], a.merge, a.author, a.head, a.pr).Scan()
	if err != nil {
		return fmt.Errorf("decision, binding or attempt history changed: %w", err)
	}

	signed, err := types.SignNewTx(w.key, types.LatestSignerForChainID(big.NewInt(44005)), &types.LegacyTx{
		Nonce: nonce, GasPrice: price, Gas: gas + gas/5, To: &a.token, Data: data,
	})
	if err != nil {
		return err
	}
	raw, err := signed.MarshalBinary()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO reward_attempts(decision_id,tx_hash,signed_transaction)
		VALUES($1,$2,$3)`, a.id, signed.Hash().Hex(), raw)
	if err != nil {
		return fmt.Errorf("%w: %w", errStoreReward, err)
	}
	_, err = tx.Exec(ctx, `UPDATE reward_decisions SET status='submitted' WHERE decision_id=$1`, a.id)
	if err != nil {
		return fmt.Errorf("%w: %w", errStoreReward, err)
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("%w: %w", errStoreReward, err)
	}
	log.Printf("%s stored %s", a.id, signed.Hash())
	return nil
}
