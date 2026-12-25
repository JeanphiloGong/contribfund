package contribution

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/google/uuid"
)

//go:embed reserve.json
var reserveJSON string

var reserveABI, reserveABIErr = abi.JSON(strings.NewReader(reserveJSON))

var ErrWrongReservation = errors.New("wrong reservation transaction")
var ErrReverted = errors.New("reservation reverted")

func ShareOwner(ctx context.Context, c *ethclient.Client, token common.Address) (common.Address, error) {
	raw, err := c.CallContract(ctx, ethereum.CallMsg{To: &token, Data: crypto.Keccak256([]byte("owner()"))[:4]}, nil)
	if err != nil {
		return common.Address{}, err
	}
	owner := common.BytesToAddress(raw)
	if len(raw) != 32 || owner == (common.Address{}) || !bytes.Equal(raw[:12], make([]byte, 12)) {
		return common.Address{}, errors.New("invalid share owner")
	}
	return owner, nil
}

func ReserveData(id uuid.UUID, recipient common.Address, amount *big.Int) ([]byte, error) {
	if recipient == (common.Address{}) || amount == nil || amount.Sign() <= 0 {
		return nil, errors.New("invalid reservation")
	}
	if reserveABIErr != nil {
		return nil, reserveABIErr
	}
	return reserveABI.Pack("reserveReward", common.BytesToHash(id[:]), recipient, amount)
}

// FinalReservation verifies the original call at target and the corresponding event at token.
// A false result without an error means the transaction is still unconfirmed.
func FinalReservation(ctx context.Context, c *ethclient.Client, hash common.Hash, signer, target, token common.Address, call, data []byte) (bool, error) {
	if reserveABIErr != nil {
		return false, reserveABIErr
	}
	if len(data) != 4+3*32 || !bytes.Equal(data[:4], reserveABI.Methods["reserveReward"].ID) {
		return false, ErrWrongReservation
	}
	tx, pending, err := c.TransactionByHash(ctx, hash)
	if errors.Is(err, ethereum.NotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	chain := big.NewInt(44005)
	from, err := types.Sender(types.LatestSignerForChainID(chain), tx)
	if err != nil || from != signer || tx.ChainId().Cmp(chain) != 0 || tx.Hash() != hash ||
		tx.To() == nil || *tx.To() != target || tx.Value().Sign() != 0 || !bytes.Equal(tx.Data(), call) {
		return false, ErrWrongReservation
	}
	if pending {
		return false, nil
	}

	receipt, err := c.TransactionReceipt(ctx, hash)
	if errors.Is(err, ethereum.NotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if receipt.TxHash != hash || receipt.BlockNumber == nil {
		return false, ErrWrongReservation
	}
	finalized, err := c.HeaderByNumber(ctx, big.NewInt(int64(rpc.FinalizedBlockNumber)))
	if err != nil {
		return false, err
	}
	if finalized.Number.Cmp(receipt.BlockNumber) < 0 {
		return false, nil
	}
	block, err := c.HeaderByNumber(ctx, receipt.BlockNumber)
	if err != nil {
		return false, err
	}
	if block.Hash() != receipt.BlockHash {
		return false, ErrWrongReservation
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return false, ErrReverted
	}

	// RewardReserved indexes the first two ABI words and stores the amount in the log data.
	decision := common.BytesToHash(data[4:36])
	recipient := common.BytesToHash(data[36:68])
	for _, log := range receipt.Logs {
		if log.Address == token && len(log.Topics) == 3 && log.Topics[0] == reserveABI.Events["RewardReserved"].ID &&
			log.Topics[1] == decision && log.Topics[2] == recipient && bytes.Equal(log.Data, data[68:]) {
			return true, nil
		}
	}
	return false, ErrWrongReservation
}
