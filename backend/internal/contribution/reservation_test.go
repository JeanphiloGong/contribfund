package contribution

import (
	"encoding/json"
	"errors"
	"math/big"
	"os"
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
		got, err := FinalReservation(t.Context(), client, signed.Hash(), owner, token, token, data, data)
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
		ok, err := FinalReservation(t.Context(), client, signed.Hash(), wrong.owner, wrong.token, wrong.token, expected, expected)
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

func TestReserveDataRejectsInvalidInput(t *testing.T) {
	id := uuid.New()
	for name, tc := range map[string]struct {
		recipient common.Address
		amount    *big.Int
	}{
		"zero recipient":  {common.Address{}, big.NewInt(1)},
		"nil amount":      {common.HexToAddress("0xa"), nil},
		"zero amount":     {common.HexToAddress("0xa"), new(big.Int)},
		"negative amount": {common.HexToAddress("0xa"), big.NewInt(-1)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ReserveData(id, tc.recipient, tc.amount); err == nil {
				t.Fatal("expected invalid reservation")
			}
		})
	}
}

func TestFinalReservationIntegration(t *testing.T) {
	rpcURL := os.Getenv("RESERVATION_RPC_URL")
	hashText := os.Getenv("RESERVATION_HASH")
	if rpcURL == "" || hashText == "" {
		t.Skip("set RESERVATION_RPC_URL and RESERVATION_HASH for the Anvil replay")
	}
	client, err := ethclient.Dial(rpcURL)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	id := uuid.MustParse(os.Getenv("RESERVATION_ID"))
	recipient := common.HexToAddress(os.Getenv("RESERVATION_RECIPIENT"))
	amount, ok := new(big.Int).SetString(os.Getenv("RESERVATION_AMOUNT"), 10)
	if !ok {
		t.Fatal("invalid amount")
	}
	data, err := ReserveData(id, recipient, amount)
	if err != nil {
		t.Fatal(err)
	}
	hash := common.HexToHash(hashText)
	owner := common.HexToAddress(os.Getenv("RESERVATION_OWNER"))
	token := common.HexToAddress(os.Getenv("RESERVATION_TOKEN"))
	gotOwner, err := ShareOwner(t.Context(), client, token)
	if err != nil || gotOwner != owner {
		t.Fatalf("unexpected share owner: %s %v", gotOwner, err)
	}
	okFinal, err := FinalReservation(t.Context(), client, hash, owner, token, token, data, data)
	if err != nil || !okFinal {
		t.Fatalf("expected final reservation, ok=%t err=%v", okFinal, err)
	}
	other := common.HexToAddress("0x000000000000000000000000000000000000000b")
	wrong, err := ReserveData(id, other, amount)
	if err != nil {
		t.Fatal(err)
	}
	okFinal, err = FinalReservation(t.Context(), client, hash, owner, token, token, wrong, wrong)
	if okFinal || !errors.Is(err, ErrWrongReservation) {
		t.Fatalf("expected recipient mismatch, ok=%t err=%v", okFinal, err)
	}

	okFinal, err = FinalReservation(t.Context(), client, common.Hash{}, owner, token, token, data, data)
	if okFinal || err != nil {
		t.Fatalf("unknown transaction should remain pending, ok=%t err=%v", okFinal, err)
	}
}
