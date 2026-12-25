// Package indexer collects finalized contract logs without a signing key.
package indexer

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"slices"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
)

const chainID = 44005
const batchSize = 32

// Scan reads one inclusive range. Empty blocks are part of the result.
func Scan(ctx context.Context, client *ethclient.Client, address common.Address, topics []common.Hash, from uint64) ([]*types.Header, []types.Log, error) {
	if address == (common.Address{}) || len(topics) == 0 {
		return nil, nil, fmt.Errorf("an address and event topics are required")
	}
	id, err := client.ChainID(ctx)
	if err != nil {
		return nil, nil, err
	}
	if id.Cmp(big.NewInt(chainID)) != 0 {
		return nil, nil, fmt.Errorf("unexpected chain %s", id)
	}
	final, err := client.HeaderByNumber(ctx, big.NewInt(int64(rpc.FinalizedBlockNumber)))
	if err != nil {
		return nil, nil, err
	}
	if final.Number.Uint64() < from {
		return nil, nil, nil
	}
	to := min(from+batchSize-1, final.Number.Uint64())
	headers := make([]*types.Header, to-from+1)
	calls := make([]rpc.BatchElem, len(headers))
	for i := range headers {
		calls[i] = rpc.BatchElem{Method: "eth_getBlockByNumber", Args: []any{fmt.Sprintf("0x%x", from+uint64(i)), false}, Result: &headers[i]}
	}
	if err := client.Client().BatchCallContext(ctx, calls); err != nil {
		return nil, nil, err
	}
	for i, h := range headers {
		if calls[i].Error != nil {
			return nil, nil, calls[i].Error
		}
		if h == nil || h.Number.Uint64() != from+uint64(i) || (i > 0 && h.ParentHash != headers[i-1].Hash()) {
			return nil, nil, fmt.Errorf("discontinuous chain at block %d", from+uint64(i))
		}
	}
	last := headers[len(headers)-1]
	if last.Number.Cmp(final.Number) == 0 && last.Hash() != final.Hash() {
		return nil, nil, fmt.Errorf("finalized block %d changed", to)
	}
	logs, err := client.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: headers[0].Number, ToBlock: last.Number,
		Addresses: []common.Address{address}, Topics: [][]common.Hash{topics},
	})
	if err != nil {
		return nil, nil, err
	}
	for _, l := range logs {
		if l.Removed || l.Address != address || len(l.Topics) == 0 || !slices.Contains(topics, l.Topics[0]) ||
			l.BlockNumber < from || l.BlockNumber > to || l.BlockHash != headers[l.BlockNumber-from].Hash() || l.TxHash == (common.Hash{}) {
			return nil, nil, fmt.Errorf("unexpected log at block %d index %d", l.BlockNumber, l.Index)
		}
	}
	// A stable tip commits to the entire parent-linked range, including empty blocks.
	check, err := client.HeaderByNumber(ctx, last.Number)
	if err != nil {
		return nil, nil, err
	}
	if check.Hash() != last.Hash() {
		return nil, nil, fmt.Errorf("block %d changed while reading logs", to)
	}
	slices.SortFunc(logs, func(a, b types.Log) int {
		return cmp.Or(cmp.Compare(a.BlockNumber, b.BlockNumber), cmp.Compare(a.TxIndex, b.TxIndex), cmp.Compare(a.Index, b.Index))
	})
	return headers, logs, nil
}
