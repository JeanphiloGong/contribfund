package contribution

import (
	"encoding/json"
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/google/uuid"
)

type reservationRPC struct {
	tx               map[string]any
	receipt          *types.Receipt
	block, finalized *types.Header
}

func (s *reservationRPC) GetTransactionByHash(common.Hash) map[string]any  { return s.tx }
func (s *reservationRPC) GetTransactionReceipt(common.Hash) *types.Receipt { return s.receipt }
func (s *reservationRPC) GetBlockByNumber(number string, full bool) *types.Header {
	if number == "finalized" {
		return s.finalized
	}
	return s.block
}

func TestFinalReservation(t *testing.T) {
	id := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	token := common.HexToAddress("0x1234")
	recipient := common.HexToAddress("0x5678")
	amount := big.NewInt(50_000_000)
	data, err := ReserveData(id, recipient, amount)
	if err != nil {
		t.Fatal(err)
	}
	const want = "0xf2afc9d7" +
		"0000000000000000000000000000000011111111222233334444555555555555" +
		"0000000000000000000000000000000000000000000000000000000000005678" +
		"0000000000000000000000000000000000000000000000000000000002faf080"
	if hexutil.Encode(data) != want {
		t.Fatalf("wrong reservation call: %x", data)
	}

	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	owner := crypto.PubkeyToAddress(key.PublicKey)
	signed, err := types.SignNewTx(key, types.LatestSignerForChainID(big.NewInt(44005)), &types.LegacyTx{To: &token, Gas: 150000, Data: data})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := signed.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	var tx map[string]any
	if err := json.Unmarshal(raw, &tx); err != nil {
		t.Fatal(err)
	}
	block := &types.Header{Number: big.NewInt(8), Difficulty: big.NewInt(0)}
	event := &types.Log{Address: token, Topics: []common.Hash{
		crypto.Keccak256Hash([]byte("RewardReserved(bytes32,address,uint256)")),
		common.BytesToHash(id[:]), common.BytesToHash(recipient.Bytes()),
	}, Data: common.LeftPadBytes(amount.Bytes(), 32)}
	receipt := &types.Receipt{TxHash: signed.Hash(), BlockHash: block.Hash(), BlockNumber: block.Number, Status: 1, Logs: []*types.Log{event}}
	s := &reservationRPC{block: block, finalized: block}
	server := rpc.NewServer()
	defer server.Stop()
	if err := server.RegisterName("eth", s); err != nil {
		t.Fatal(err)
	}
	client := ethclient.NewClient(rpc.DialInProc(server))
	defer client.Close()
	check := func(name string, want bool, wantErr error) {
		t.Helper()
		got, err := FinalReservation(t.Context(), client, signed.Hash(), owner, token, data)
		if got != want || !errors.Is(err, wantErr) {
			t.Fatalf("%s: got %v, %v", name, got, err)
		}
	}
	check("not yet visible", false, nil)
	s.tx = tx
	check("pending", false, nil)
	tx["blockNumber"] = "0x8"
	check("receipt not yet visible", false, nil)
	s.receipt = receipt
	s.finalized = &types.Header{Number: big.NewInt(7), Difficulty: big.NewInt(0)}
	check("not final", false, nil)
	s.finalized = block
	check("confirmed", true, nil)
	for _, wrong := range []struct {
		owner, token, recipient common.Address
		amount                  int64
	}{
		{recipient, token, recipient, 50_000_000},
		{owner, recipient, recipient, 50_000_000},
		{owner, token, owner, 50_000_000},
		{owner, token, recipient, 50_000_001},
	} {
		expected, err := ReserveData(id, wrong.recipient, big.NewInt(wrong.amount))
		if err != nil {
			t.Fatal(err)
		}
		ok, err := FinalReservation(t.Context(), client, signed.Hash(), wrong.owner, wrong.token, expected)
		if ok || !errors.Is(err, ErrWrongReservation) {
			t.Fatalf("mismatched decision %+v: got %v, %v", wrong, ok, err)
		}
	}
	receipt.BlockHash = common.Hash{}
	check("orphaned block", false, ErrWrongReservation)
	receipt.BlockHash = block.Hash()
	receipt.Status = 0
	check("final revert", false, ErrReverted)
	receipt.Status = 1
	event.Address = recipient
	check("unrelated emitter", false, ErrWrongReservation)
	event.Address = token
	event.Topics[2] = common.Hash{}
	check("wrong event recipient", false, ErrWrongReservation)
	event.Topics[2] = common.BytesToHash(recipient.Bytes())
	event.Data = make([]byte, 32)
	check("wrong event amount", false, ErrWrongReservation)
	receipt.Logs = []*types.Log{}
	check("missing event", false, ErrWrongReservation)
}
