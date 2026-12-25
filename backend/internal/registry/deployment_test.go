package registry

import (
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

func TestDeploymentInvalidHash(t *testing.T) {
	for _, hash := range []string{"0x01", "0x" + strings.Repeat("00", 33), "0x" + strings.Repeat("zz", 32)} {
		if _, err := Inspect(t.Context(), nil, hash); err == nil {
			t.Errorf("accepted invalid transaction hash %q", hash)
		}
	}
}

func TestDeployment(t *testing.T) {
	hash := os.Getenv("TX")
	if hash == "" {
		t.Skip("set ETH_RPC_URL, TX and ADDR for a finalized local deployment")
	}
	client, err := ethclient.DialContext(t.Context(), os.Getenv("ETH_RPC_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	d, err := Inspect(t.Context(), client, hash)
	if err != nil {
		t.Fatal(err)
	}
	if want := os.Getenv("ADDR"); !strings.EqualFold(d.Address.Hex(), want) {
		t.Fatalf("contract address = %s, want %s", d.Address, want)
	}
	if d.Deployer == (common.Address{}) || d.Height == 0 || d.Block == (common.Hash{}) {
		t.Fatal("missing deployer or deployment block")
	}
	if len(d.Input) == 0 || len(d.Runtime) == 0 || d.Hash != crypto.Keccak256Hash(d.Runtime) {
		t.Fatal("missing creation input or inconsistent runtime code fingerprint")
	}
}
