package indexer

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Change the scope when adding topics so existing contracts are backfilled.
const CorporateScope = "corporate-v2"

var Offered = crypto.Keccak256Hash([]byte("Offered(uint256,uint256,uint256,uint256)"))
var Subscribed = crypto.Keccak256Hash([]byte("Subscribed(uint256,address,uint256,uint256)"))

var topics = []common.Hash{
	crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)")),
	Offered, Subscribed,
	crypto.Keccak256Hash([]byte("Configured(address,uint256)")),
	crypto.Keccak256Hash([]byte("RewardReserved(bytes32,address,uint256)")),
	crypto.Keccak256Hash([]byte("RewardCancelled(bytes32)")),
	crypto.Keccak256Hash([]byte("Awarded(bytes32,bytes32,address,uint256)")),
	crypto.Keccak256Hash([]byte("Proposed(uint256,uint8,uint8,uint256,string,uint48,uint256)")),
	crypto.Keccak256Hash([]byte("Voted(uint256,address,bool,uint256)")),
	crypto.Keccak256Hash([]byte("Reallocated(uint256,uint8,uint8,uint256)")),
}

type Worker struct {
	Pool *pgxpool.Pool
	RPC  *ethclient.Client
}

type source struct {
	Address    common.Address
	Deployment common.Hash
}

func (w Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		rows, err := w.Pool.Query(ctx, `SELECT contract_address, deployment_tx_hash
       FROM project_contracts WHERE chain_id=$1 AND status='deployed' ORDER BY created_at`, chainID)
		if err == nil {
			type deployment struct{ Address, Hash string }
			var sources []deployment
			sources, err = pgx.CollectRows(rows, pgx.RowToStructByPos[deployment])
			for _, row := range sources {
				if ctx.Err() != nil {
					return
				}
				var s source
				if s.Address.UnmarshalText([]byte(row.Address)) != nil || s.Deployment.UnmarshalText([]byte(row.Hash)) != nil {
					log.Printf("invalid indexed deployment %q at %q", row.Hash, row.Address)
					continue
				}
				attempt, cancel := context.WithTimeout(ctx, 20*time.Second)
				e := w.advance(attempt, s)
				cancel()
				if e != nil && ctx.Err() == nil {
					log.Printf("index %s: %v", s.Address, e)
				}
			}
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("list deployed projects: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Lock before reading even the first cursor. A competing worker can skip this
// source instead of holding up other projects while a batch is in progress.
func (w Worker) advance(ctx context.Context, s source) error {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var locked bool
	if err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1, $2))`, CorporateScope+s.Address.Hex(), chainID).Scan(&locked); err != nil || !locked {
		return err
	}

	var height uint64
	var anchor common.Hash
	err = tx.QueryRow(ctx, `SELECT block_number,block_hash FROM chain_event_cursors
    WHERE chain_id=$1 AND contract_address=$2 AND deployment_tx_hash=$3 AND scope=$4`,
		chainID, s.Address[:], s.Deployment[:], CorporateScope).Scan(&height, &anchor)
	initial := errors.Is(err, pgx.ErrNoRows)
	if initial {
		receipt, e := w.RPC.TransactionReceipt(ctx, s.Deployment)
		if e != nil {
			return e
		}
		if receipt.Status != types.ReceiptStatusSuccessful || receipt.ContractAddress != s.Address || receipt.TxHash != s.Deployment || receipt.BlockNumber == nil {
			return fmt.Errorf("invalid deployment receipt %s", s.Deployment)
		}
		height = receipt.BlockNumber.Uint64()
		anchor = receipt.BlockHash
	} else if err != nil {
		return err
	} else {
		previous, e := w.RPC.HeaderByNumber(ctx, new(big.Int).SetUint64(height))
		if e != nil {
			return e
		}
		if previous.Hash() != anchor {
			return fmt.Errorf("saved block %d no longer canonical", height)
		}
		height++
	}
	headers, logs, err := Scan(ctx, w.RPC, s.Address, topics, height)
	if err != nil || len(headers) == 0 {
		return err
	}
	first := headers[0]
	if initial && first.Hash() != anchor || !initial && first.ParentHash != anchor {
		return fmt.Errorf("block %d does not connect to deployment or saved cursor", height)
	}

	batch := &pgx.Batch{}
	hashes := make([][]byte, len(headers))
	for i, h := range headers {
		hashes[i] = h.Hash().Bytes()
		batch.Queue(`INSERT INTO chain_blocks(chain_id,block_number,block_hash,parent_hash)
     VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, chainID, h.Number.Uint64(), hashes[i], h.ParentHash[:])
	}
	// Another project may already have indexed some of these heights.
	last := headers[len(headers)-1]
	batch.Queue(`SELECT array_agg(block_hash ORDER BY block_number) = $4::bytea[]
        FROM chain_blocks WHERE chain_id=$1 AND block_number BETWEEN $2 AND $3`,
		chainID, height, last.Number.Uint64(), hashes).QueryRow(func(row pgx.Row) error {
		var matches bool
		if err := row.Scan(&matches); err != nil {
			return err
		}
		if !matches {
			return fmt.Errorf("conflicting finalized blocks in range %d-%d", height, last.Number.Uint64())
		}
		return nil
	})
	for _, l := range logs {
		ids := make([][]byte, len(l.Topics))
		for i := range l.Topics {
			ids[i] = l.Topics[i][:]
		}
		batch.Queue(`INSERT INTO chain_events
    (chain_id,block_number,block_hash,transaction_hash,transaction_index,log_index,contract_address,topics,data)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`,
			chainID, l.BlockNumber, l.BlockHash[:], l.TxHash[:], l.TxIndex, l.Index, l.Address[:], ids, l.Data)
	}
	batch.Queue(`INSERT INTO chain_event_cursors
    (chain_id,contract_address,deployment_tx_hash,scope,block_number,block_hash)
    VALUES($1,$2,$3,$4,$5,$6)
    ON CONFLICT (chain_id,contract_address,deployment_tx_hash,scope)
    DO UPDATE SET block_number=excluded.block_number,block_hash=excluded.block_hash`,
		chainID, s.Address[:], s.Deployment[:], CorporateScope, last.Number.Uint64(), last.Hash().Bytes())
	if err = tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
