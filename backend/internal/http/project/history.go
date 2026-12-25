package projecthttp

import (
	"errors"
	"math/big"
	"net/http"
	"slices"
	"strconv"

	"github.com/JeanphiloGong/contribfund/internal/indexer"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/jackc/pgx/v5"
)

type roundRecord struct {
	Round  string      `json:"round"`
	Cap    string      `json:"cap"`
	Price  string      `json:"price"`
	Closes string      `json:"closes"`
	Sold   string      `json:"sold"`
	Raised string      `json:"raised"`
	Hash   common.Hash `json:"hash"`
}

type investment struct {
	Round  string      `json:"round"`
	Units  string      `json:"units"`
	Amount string      `json:"amount"`
	Block  string      `json:"block"`
	Hash   common.Hash `json:"hash"`
	Index  int         `json:"index"`
}

func (h Handler) FundingHistory(w http.ResponseWriter, r *http.Request) {
	p, ok := h.fundingProject(w, r)
	if !ok {
		return
	}
	if p.Status != "deployed" {
		fail(w, 409, "UNSUPPORTED_FUNDING")
		return
	}
	q := r.URL.Query()
	page := 0
	if q.Has("page") {
		n, err := strconv.ParseUint(q.Get("page"), 10, 31)
		if err != nil {
			fail(w, 400, "INVALID_PAGE")
			return
		}
		page = int(n)
	}
	ctx := r.Context()
	var end int64
	var hash common.Hash
	err := h.Pool.QueryRow(ctx, `SELECT block_number,block_hash FROM chain_event_cursors
    WHERE chain_id=44005 AND contract_address=$1 AND deployment_tx_hash=$2 AND scope=$3`,
		p.Token[:], p.Deployment[:], indexer.CorporateScope).Scan(&end, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 503, "INDEX_PENDING")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	final, err := h.Chain.RPC.HeaderByNumber(ctx, big.NewInt(int64(rpc.FinalizedBlockNumber)))
	if err != nil || final.Number.Int64() < end {
		fail(w, 503, "INDEX_PENDING")
		return
	}
	dep, err := h.Chain.RPC.TransactionReceipt(ctx, p.Deployment)
	if err != nil || dep.ContractAddress != p.Token || dep.Status != 1 || dep.BlockNumber == nil || dep.BlockNumber.Int64() > end {
		fail(w, 503, "INDEX_PENDING")
		return
	}
	rows, err := h.Pool.Query(ctx, `SELECT e.topics,e.data,e.transaction_hash,e.block_number,e.log_index
    FROM chain_events e JOIN chain_blocks b USING(chain_id,block_number,block_hash)
    WHERE e.chain_id=44005 AND e.contract_address=$1
      AND e.block_number BETWEEN $2 AND $3 AND e.topics[1] IN ($4,$5)
    ORDER BY e.block_number,e.transaction_index,e.log_index`,
		p.Token[:], dep.BlockNumber.Int64(), end, indexer.Offered[:], indexer.Subscribed[:])
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	rounds := []roundRecord{}
	mine := []investment{}
	sold, raised := new(big.Int), new(big.Int)
	for rows.Next() {
		var topics [][]byte
		var data []byte
		var tx common.Hash
		var block int64
		var pos int
		if err := rows.Scan(&topics, &data, &tx, &block, &pos); err != nil {
			internal(w, err)
			return
		}
		if len(topics) < 2 {
			fail(w, 503, "INDEX_PENDING")
			return
		}
		round := new(big.Int).SetBytes(topics[1]).String()
		if common.BytesToHash(topics[0]) == indexer.Offered {
			if len(topics) != 2 || len(data) != 96 || round != strconv.Itoa(len(rounds)+1) {
				fail(w, 503, "INDEX_PENDING")
				return
			}
			rounds = append(rounds, roundRecord{round, new(big.Int).SetBytes(data[:32]).String(), new(big.Int).SetBytes(data[32:64]).String(), new(big.Int).SetBytes(data[64:]).String(), "0", "0", tx})
			sold.SetInt64(0)
			raised.SetInt64(0)
			continue
		}
		if len(topics) != 3 || len(data) != 64 || len(rounds) == 0 || rounds[len(rounds)-1].Round != round {
			fail(w, 503, "INDEX_PENDING")
			return
		}
		units, amount := new(big.Int).SetBytes(data[:32]), new(big.Int).SetBytes(data[32:])
		current := &rounds[len(rounds)-1]
		current.Sold = sold.Add(sold, units).String()
		current.Raised = raised.Add(raised, amount).String()
		if p.Wallet != nil && common.BytesToAddress(topics[2]) == *p.Wallet {
			mine = append(mine, investment{round, units.String(), amount.String(), strconv.FormatInt(block, 10), tx, pos})
		}
	}
	if err := rows.Err(); err != nil {
		internal(w, err)
		return
	}
	tip, err := h.Chain.RPC.HeaderByNumber(ctx, big.NewInt(end))
	if err != nil || tip.Hash() != hash {
		fail(w, 503, "INDEX_PENDING")
		return
	}
	slices.Reverse(rounds)
	slices.Reverse(mine)
	const size = 10
	first, last := page*size, (page+1)*size
	send(w, 200, map[string]any{"project": p, "from": dep.BlockNumber.String(), "through": strconv.FormatInt(end, 10),
		"rounds": rounds[min(first, len(rounds)):min(last, len(rounds))],
		"mine":   mine[min(first, len(mine)):min(last, len(mine))], "more": max(len(rounds), len(mine)) > last})
}
