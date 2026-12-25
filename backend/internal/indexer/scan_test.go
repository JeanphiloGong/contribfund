package indexer

import (
	"context"
	"fmt"
	"math/big"
	"sync/atomic"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
)

var project = source{common.HexToAddress("0x11"), common.HexToHash("0x21")}

type ledger struct {
	chain     hexutil.Uint64
	headers   map[uint64]*types.Header
	final     uint64
	entries   []types.Log
	changed   bool
	afterLogs atomic.Bool
}

func example(s source) *ledger {
	l := &ledger{chain: chainID, headers: map[uint64]*types.Header{}, final: 12}
	var parent common.Hash
	for n := uint64(10); n <= 45; n++ {
		h := &types.Header{Number: new(big.Int).SetUint64(n), Difficulty: big.NewInt(0), ParentHash: parent}
		l.headers[n] = h
		parent = h.Hash()
	}
	for _, n := range []uint64{11, 10} {
		entry := types.Log{Address: s.Address, Topics: []common.Hash{topics[0], {}, common.HexToHash("0xab")}, Data: common.LeftPadBytes([]byte{42}, 32), BlockNumber: n, BlockHash: l.headers[n].Hash(), TxHash: s.Deployment}
		if n == 11 {
			entry.TxHash = common.HexToHash("0x22")
		}
		l.entries = append(l.entries, entry)
	}
	return l
}

func (l *ledger) client(t *testing.T) *ethclient.Client {
	t.Helper()
	server := rpc.NewServer()
	if err := server.RegisterName("eth", l); err != nil {
		t.Fatal(err)
	}
	c := ethclient.NewClient(rpc.DialInProc(server))
	t.Cleanup(func() { c.Close(); server.Stop() })
	return c
}

func (l *ledger) ChainId() hexutil.Uint64 { return l.chain }

func (l *ledger) GetBlockByNumber(n rpc.BlockNumber, full bool) *types.Header {
	if n == rpc.FinalizedBlockNumber {
		return l.headers[l.final]
	}
	h := l.headers[uint64(n)]
	if l.changed && l.afterLogs.Load() && h != nil {
		changed := types.CopyHeader(h)
		changed.Time++
		return changed
	}
	return h
}

func (l *ledger) GetTransactionReceipt(hash common.Hash) *types.Receipt {
	return &types.Receipt{ContractAddress: l.entries[0].Address, TxHash: hash, BlockNumber: big.NewInt(10), BlockHash: l.headers[10].Hash(), Status: 1, Logs: []*types.Log{}}
}

type filter struct {
	From    hexutil.Uint64 `json:"fromBlock"`
	To      hexutil.Uint64 `json:"toBlock"`
	Address []common.Address
	Topics  [][]common.Hash
}

func (l *ledger) GetLogs(f filter) ([]types.Log, error) {
	l.afterLogs.Store(true)
	if len(f.Address) != 1 || len(f.Topics) != 1 || f.Topics[0][0] != topics[0] || uint64(f.To) > l.final || f.To-f.From >= batchSize {
		return nil, fmt.Errorf("invalid filter %+v", f)
	}
	var entries []types.Log
	for _, e := range l.entries {
		if e.BlockNumber >= uint64(f.From) && e.BlockNumber <= uint64(f.To) {
			entries = append(entries, e)
		}
	}
	return entries, nil
}

func TestScanFinalizedRange(t *testing.T) {
	l := example(project)
	c := l.client(t)
	headers, logs, err := Scan(t.Context(), c, project.Address, topics, 10)
	if err != nil || len(headers) != 3 || len(logs) != 2 || logs[0].BlockNumber != 10 || logs[1].BlockNumber != 11 || headers[2].Hash() != l.headers[12].Hash() {
		t.Fatalf("blocks=%d events=%v error=%v", len(headers), logs, err)
	}
	h, e, err := Scan(t.Context(), c, project.Address, topics, 13)
	if err != nil || len(h)+len(e) != 0 {
		t.Fatal("scanned beyond finality", err)
	}
	long := example(project)
	long.final = 45
	h, _, err = Scan(t.Context(), long.client(t), project.Address, topics, 10)
	if err != nil || len(h) != batchSize {
		t.Fatalf("bounded range: %d, %v", len(h), err)
	}
}

func TestScanRejectsInvalidBatch(t *testing.T) {
	for name, mutate := range map[string]func(*ledger){
		"chain":         func(l *ledger) { l.chain = 1 },
		"address":       func(l *ledger) { l.entries[0].Address = common.Address{} },
		"topic":         func(l *ledger) { l.entries[0].Topics = []common.Hash{{}} },
		"removed":       func(l *ledger) { l.entries[0].Removed = true },
		"block hash":    func(l *ledger) { l.entries[0].BlockHash = common.Hash{} },
		"tip changed":   func(l *ledger) { l.changed = true },
		"broken parent": func(l *ledger) { l.headers[12].ParentHash = common.Hash{} },
	} {
		t.Run(name, func(t *testing.T) {
			l := example(project)
			mutate(l)
			h, e, err := Scan(t.Context(), l.client(t), project.Address, topics, 10)
			if err == nil || h != nil || e != nil {
				t.Fatal("accepted invalid batch")
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := Scan(ctx, example(project).client(t), project.Address, topics, 10); err == nil {
		t.Fatal("accepted canceled request")
	}
}
