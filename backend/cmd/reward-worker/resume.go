package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/core/types"
)

func (w *worker) resume(ctx context.Context, a award, hash string, raw []byte) error {
	var tx types.Transaction
	if err := tx.UnmarshalBinary(raw); err != nil {
		return fmt.Errorf("invalid stored transaction: %w", err)
	}
	chainID := big.NewInt(44005)
	from, err := types.Sender(types.LatestSignerForChainID(chainID), &tx)
	if err != nil || from != w.from || tx.ChainId().Cmp(chainID) != 0 || tx.Hash().Hex() != hash {
		return errors.New("stored signer or hash mismatch")
	}
	data, err := w.sdk.Pack("releaseReward", a.lock, a.key)
	if err != nil {
		return err
	}
	if tx.To() == nil || *tx.To() != a.token || tx.Value().Sign() != 0 || !bytes.Equal(tx.Data(), data) {
		return errors.New("stored call mismatch")
	}

	// A binding or grant change cannot undo a transaction the node already has.
	var receipt *rewardReceipt
	if err := w.chain.Client().CallContext(ctx, &receipt, "eth_getTransactionReceipt", tx.Hash()); err != nil {
		return err
	}
	if receipt != nil {
		return w.confirm(ctx, a, tx.Hash(), receipt)
	}
	_, _, err = w.chain.TransactionByHash(ctx, tx.Hash())
	if err == nil {
		log.Printf("%s already known", hash)
		return nil
	}
	if !errors.Is(err, ethereum.NotFound) {
		return err
	}

	if err := w.verifyMerge(ctx, &a); err != nil {
		return err
	}
	if err := w.eligible(ctx, a); err != nil {
		return err
	}
	nonce, err := w.chain.PendingNonceAt(ctx, w.from)
	if err != nil {
		return err
	}
	if nonce != tx.Nonce() {
		return errors.New("executor nonce changed")
	}
	if err := w.chain.SendTransaction(ctx, &tx); err != nil {
		return fmt.Errorf("broadcast unconfirmed, check original hash %s", hash)
	}
	log.Print("broadcast ", hash)
	return nil
}
