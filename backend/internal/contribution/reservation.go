// Package contribution contains facts derived from a verified repository merge.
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
var reserveJSON []byte

var (
	ErrWrongReservation = errors.New("wrong reservation transaction")
	ErrReverted         = errors.New("reservation reverted")
)

func reservationABI() (abi.ABI, error) {
	return abi.JSON(strings.NewReader(string(reserveJSON)))
}

// ShareOwner reads the share contract owner at the latest available block.
func ShareOwner(ctx context.Context, client *ethclient.Client, token common.Address) (common.Address, error) {
	data := crypto.Keccak256([]byte("owner()"))[:4]
	raw, err := client.CallContract(ctx, ethereum.CallMsg{To: &token, Data: data}, nil)
	if err != nil {
		return common.Address{}, err
	}
	if len(raw) != 32 {
		return common.Address{}, errors.New("missing share owner")
	}
	owner := common.BytesToAddress(raw)
	if owner == (common.Address{}) {
		return common.Address{}, errors.New("missing share owner")
	}
	return owner, nil
}

// ReserveData reconstructs the only allowed reserveReward call from server-side facts.
func ReserveData(id uuid.UUID, recipient common.Address, amount *big.Int) ([]byte, error) {
	if recipient == (common.Address{}) || amount == nil || amount.Sign() <= 0 {
		return nil, errors.New("invalid reservation")
	}
	sdk, err := reservationABI()
	if err != nil {
		return nil, err
	}
	return sdk.Pack("reserveReward", common.BytesToHash(id[:]), recipient, amount)
}

// FinalReservation reports whether hash is a final, successful reservation matching
// the expected owner, token, recipient, amount and RewardReserved event.
func FinalReservation(
	ctx context.Context,
	client *ethclient.Client,
	hash common.Hash,
	owner common.Address,
	token common.Address,
	data []byte,
) (bool, error) {
	if len(data) != 4+32*3 {
		return false, ErrWrongReservation
	}
	tx, pending, err := client.TransactionByHash(ctx, hash)
	if errors.Is(err, ethereum.NotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	chainID := big.NewInt(44005)
	from, err := types.Sender(types.LatestSignerForChainID(chainID), tx)
	if err != nil || tx.Hash() != hash || tx.ChainId().Cmp(chainID) != 0 ||
		from != owner || tx.To() == nil || *tx.To() != token ||
		tx.Value().Sign() != 0 || !bytes.Equal(tx.Data(), data) {
		return false, ErrWrongReservation
	}
	if pending {
		return false, nil
	}

	receipt, err := client.TransactionReceipt(ctx, hash)
	if errors.Is(err, ethereum.NotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	finalized, err := client.HeaderByNumber(ctx, big.NewInt(int64(rpc.FinalizedBlockNumber)))
	if err != nil {
		return false, err
	}
	if finalized.Number.Cmp(receipt.BlockNumber) < 0 {
		return false, nil
	}
	block, err := client.HeaderByNumber(ctx, receipt.BlockNumber)
	if err != nil {
		return false, err
	}
	if receipt.TxHash != hash || block.Hash() != receipt.BlockHash {
		return false, ErrWrongReservation
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return false, ErrReverted
	}

	sdk, err := reservationABI()
	if err != nil {
		return false, err
	}
	for _, log := range receipt.Logs {
		if log.Address == token &&
			len(log.Topics) == 3 &&
			log.Topics[0] == sdk.Events["RewardReserved"].ID &&
			log.Topics[1] == common.BytesToHash(data[4:36]) &&
			log.Topics[2] == common.BytesToHash(data[36:68]) &&
			bytes.Equal(log.Data, data[68:]) {
			return true, nil
		}
	}
	return false, ErrWrongReservation
}
