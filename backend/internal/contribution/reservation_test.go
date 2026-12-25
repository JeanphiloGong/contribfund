package contribution

import (
	"context"
	"errors"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/google/uuid"
)

func TestReserveData(t *testing.T) {
	id := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	data, err := ReserveData(id, common.HexToAddress("0x000000000000000000000000000000000000000a"), big.NewInt(50_000_000))
	if err != nil {
		t.Fatal(err)
	}
	want := "f2afc9d70000000000000000000000000000000011111111111141118111111111111111000000000000000000000000000000000000000000000000000000000000000a0000000000000000000000000000000000000000000000000000000002faf080"
	if common.Bytes2Hex(data) != want {
		t.Fatalf("unexpected calldata %x", data)
	}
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
	gotOwner, err := ShareOwner(context.Background(), client, token)
	if err != nil || gotOwner != owner {
		t.Fatalf("unexpected share owner: %s %v", gotOwner, err)
	}
	okFinal, err := FinalReservation(context.Background(), client, hash, owner, token, data)
	if err != nil || !okFinal {
		t.Fatalf("expected final reservation, ok=%t err=%v", okFinal, err)
	}
	other := common.HexToAddress("0x000000000000000000000000000000000000000b")
	okFinal, err = FinalReservation(context.Background(), client, hash, owner, token, mustReserveData(id, other, amount))
	if okFinal || !errors.Is(err, ErrWrongReservation) {
		t.Fatalf("expected recipient mismatch, ok=%t err=%v", okFinal, err)
	}
}

func mustReserveData(id uuid.UUID, recipient common.Address, amount *big.Int) []byte {
	data, err := ReserveData(id, recipient, amount)
	if err != nil {
		panic(err)
	}
	return data
}

func TestFinalReservationUnknown(t *testing.T) {
	rpcURL := os.Getenv("RESERVATION_RPC_URL")
	if rpcURL == "" {
		t.Skip("set RESERVATION_RPC_URL for the Anvil replay")
	}
	client, err := ethclient.Dial(rpcURL)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	id := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	data, err := ReserveData(
		id,
		common.HexToAddress("0x0000000000000000000000000000000000000002"),
		big.NewInt(50_000_000),
	)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := FinalReservation(
		context.Background(),
		client,
		common.HexToHash("0x1111111111111111111111111111111111111111111111111111111111111111"),
		common.HexToAddress("0x0000000000000000000000000000000000000001"),
		common.HexToAddress("0x0000000000000000000000000000000000000002"),
		data,
	)
	if ok || err != nil {
		t.Fatalf("unknown transaction should remain pending, ok=%t err=%v", ok, err)
	}
}
