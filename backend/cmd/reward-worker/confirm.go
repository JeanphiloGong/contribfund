package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"math/big"
	"slices"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
)

// Keep the RPC target and distinguish an omitted status from an explicit revert.
type rewardReceipt struct {
	TxHash      common.Hash     `json:"transactionHash"`
	To          common.Address  `json:"to"`
	BlockNumber *hexutil.Uint64 `json:"blockNumber"`
	BlockHash   common.Hash     `json:"blockHash"`
	Status      *hexutil.Uint64 `json:"status"`
	Logs        []types.Log     `json:"logs"`
}

func (w *worker) confirm(ctx context.Context, a award, hash common.Hash, r *rewardReceipt) error {
	if r.TxHash != hash || r.To != a.token || r.BlockNumber == nil || r.Status == nil || *r.Status > 1 {
		return errors.New("receipt mismatch")
	}
	height := new(big.Int).SetUint64(uint64(*r.BlockNumber))
	finalized, err := w.chain.HeaderByNumber(ctx, big.NewInt(int64(rpc.FinalizedBlockNumber)))
	if err != nil {
		return err
	}
	if finalized.Number.Cmp(height) < 0 {
		log.Printf("%s awaiting finality at block %s", hash, height)
		return nil
	}
	block, err := w.chain.HeaderByNumber(ctx, height)
	if err != nil {
		return err
	}
	if block.Hash() != r.BlockHash {
		return errors.New("noncanonical receipt")
	}

	success := *r.Status == 1
	lockState := uint8(1) // Locked
	attemptStatus, decisionStatus := "reverted", "retry"
	if success {
		var source common.Hash
		switch a.template {
		case "corporate": // Mint from the zero address.
		case "cooperative", "dao":
			source = common.BytesToHash(a.token.Bytes())
		default:
			return errors.New("unverified template")
		}
		recipient := common.BytesToHash(a.to.Bytes())
		amount := common.LeftPadBytes(a.amount.Bytes(), 32)
		awardTopics := []common.Hash{w.sdk.Events["Awarded"].ID, a.lock, a.key, recipient}
		transferTopics := []common.Hash{w.sdk.Events["Transfer"].ID, source, recipient}
		var awarded, transferred bool
		for _, event := range r.Logs {
			if event.Removed || event.Address != a.token || event.TxHash != hash ||
				event.BlockHash != r.BlockHash || event.BlockNumber != height.Uint64() || !bytes.Equal(event.Data, amount) {
				continue
			}
			awarded = awarded || slices.Equal(event.Topics, awardTopics)
			transferred = transferred || slices.Equal(event.Topics, transferTopics)
		}
		if !awarded || !transferred {
			return errors.New("missing delivery evidence")
		}
		lockState = 2 // Released
		attemptStatus, decisionStatus = "confirmed", "confirmed"
	}

	lock, err := w.read(ctx, a.token, height, "reservations", a.lock)
	if err != nil {
		return err
	}
	if lock[0] != a.to || lock[1].(*big.Int).Cmp(a.amount) != 0 || lock[2] != lockState {
		return errors.New("unexpected reward lock")
	}
	used, err := w.read(ctx, a.token, height, "contributionIssued", a.key)
	if err != nil {
		return err
	}
	if used[0] != success {
		return errors.New("unexpected contribution key state")
	}
	// Discard the state reads if the canonical block changed during verification.
	block, err = w.chain.HeaderByNumber(ctx, height)
	if err != nil {
		return err
	}
	if block.Hash() != r.BlockHash {
		return errors.New("receipt block changed")
	}

	tx, err := w.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE reward_attempts SET block_hash=$3,status=$4
		WHERE tx_hash=$1 AND decision_id=$2 AND status='submitted'`,
		hash.Hex(), a.id, r.BlockHash.Hex(), attemptStatus)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("reward attempt changed")
	}
	tag, err = tx.Exec(ctx, `UPDATE reward_decisions d SET status=$2
		FROM contributions f JOIN project_contracts c USING(project_id)
		WHERE d.decision_id=$1 AND d.status='submitted' AND f.decision_id=d.decision_id
		  AND f.project_id=d.project_id AND f.merge_key=$3 AND lower(c.contract_address)=lower($4)
		  AND lower(d.recipient)=lower($5) AND d.amount::text=$6 AND d.reserve_tx_hash=$7`,
		a.id, decisionStatus, a.key[:], a.token.Hex(), a.to.Hex(), a.amount.String(), a.reserveHash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("reward decision changed")
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	log.Printf("%s %s in block %s", hash, attemptStatus, r.BlockHash)
	return nil
}
