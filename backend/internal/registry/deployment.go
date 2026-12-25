package registry

import (
	"bytes"
	"context"
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
)

type Deployment struct {
	Address  common.Address
	Deployer common.Address
	Height   uint64
	Block    common.Hash
	Hash     common.Hash // Keccak-256 of the deployed runtime code.
	Input    []byte      `json:"-"`
	Runtime  []byte      `json:"-"`
}

// Inspect verifies a finalized, direct contract creation on Aevum testnet.
func Inspect(ctx context.Context, c *ethclient.Client, hash string) (Deployment, error) {
	raw, err := hexutil.Decode(hash)
	if err != nil || len(raw) != common.HashLength {
		return Deployment{}, errors.New("bad transaction")
	}
	chain, err := c.ChainID(ctx)
	if err != nil {
		return Deployment{}, err
	}
	if chain.Cmp(big.NewInt(44005)) != 0 {
		return Deployment{}, errors.New("wrong chain")
	}

	txHash := common.BytesToHash(raw)
	tx, pending, err := c.TransactionByHash(ctx, txHash)
	if err != nil {
		return Deployment{}, err
	}
	if pending || tx.To() != nil || tx.ChainId().Cmp(chain) != 0 || tx.Hash() != txHash {
		return Deployment{}, errors.New("direct creation required")
	}
	from, err := types.Sender(types.LatestSignerForChainID(chain), tx)
	if err != nil {
		return Deployment{}, err
	}
	receipt, err := c.TransactionReceipt(ctx, txHash)
	if err != nil {
		return Deployment{}, err
	}
	if receipt.TxHash != txHash || receipt.BlockNumber == nil || receipt.Status != types.ReceiptStatusSuccessful ||
		receipt.ContractAddress != crypto.CreateAddress(from, tx.Nonce()) {
		return Deployment{}, errors.New("creation failed")
	}

	final, err := c.HeaderByNumber(ctx, big.NewInt(int64(rpc.FinalizedBlockNumber)))
	if err != nil {
		return Deployment{}, err
	}
	if final.Number.Cmp(receipt.BlockNumber) < 0 {
		return Deployment{}, errors.New("not final")
	}
	block, err := c.HeaderByNumber(ctx, receipt.BlockNumber)
	if err != nil {
		return Deployment{}, err
	}
	if block.Hash() != receipt.BlockHash {
		return Deployment{}, errors.New("replaced block")
	}

	code, err := c.CodeAt(ctx, receipt.ContractAddress, receipt.BlockNumber)
	if err != nil {
		return Deployment{}, err
	}
	if len(code) == 0 {
		return Deployment{}, errors.New("no code")
	}
	current, err := c.CodeAt(ctx, receipt.ContractAddress, nil)
	if err != nil {
		return Deployment{}, err
	}
	if !bytes.Equal(code, current) {
		return Deployment{}, errors.New("changed code")
	}
	return Deployment{
		Address:  receipt.ContractAddress,
		Deployer: from,
		Height:   receipt.BlockNumber.Uint64(),
		Block:    receipt.BlockHash,
		Hash:     crypto.Keccak256Hash(code),
		Input:    tx.Data(),
		Runtime:  code,
	}, nil
}
