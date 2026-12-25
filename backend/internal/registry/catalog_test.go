package registry

import (
	"encoding/hex"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

func TestCatalog(t *testing.T) {
	if os.Getenv("CONTRACT_CATALOG") == "" {
		t.Skip("set CONTRACT_CATALOG to templates/dist/catalog.json")
	}
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	user, asset := common.HexToAddress("0x01"), common.HexToAddress("0x02")
	amount := big.NewInt(5000000)
	plan := struct{ Cap, Initial, Incentive, Funding, Unallocated *big.Int }{big.NewInt(100), big.NewInt(30), big.NewInt(10), big.NewInt(10), big.NewInt(50)}
	for kind, params := range map[string][]any{
		"subscription": {asset, user, amount, big.NewInt(2592000)},
		"lifetime":     {asset, user, amount},
		"corporate":    {"CF", "C", asset, user, plan, []byte{}},
		"cooperative":  {user, asset},
		"dao":          {user, asset},
	} {
		t.Run(kind, func(t *testing.T) {
			a := c.Templates[kind]
			if a.Name == "" || a.Description == "" || len(a.Slots) == 0 {
				t.Fatal("missing template documentation or slots")
			}
			if (kind == "subscription" || kind == "lifetime") && len(a.Guide) <= 2 {
				t.Fatal("missing access guide")
			}
			contract, err := abi.JSON(strings.NewReader(string(a.ABI)))
			if err != nil {
				t.Fatal(err)
			}
			code, err := hex.DecodeString(a.Creation)
			if err != nil || len(code) == 0 {
				t.Fatal("missing creation code")
			}
			args, err := contract.Pack("", params...)
			if err != nil {
				t.Fatal(err)
			}
			input := append(code, args...)
			if got := c.Match(input); got != kind {
				t.Fatalf("got %q, want %q", got, kind)
			}
			if c.Match(input[:len(input)-1]) != "" || c.Match(append(input, 0)) != "" {
				t.Fatal("accepted incorrect constructor length")
			}
			if kind == "subscription" {
				input[len(input)-1] ^= 1
				if c.Match(input) != kind {
					t.Fatal("duration changed template identity")
				}
			}
			input[0] ^= 1
			if c.Match(input) != "" {
				t.Fatal("accepted modified creation code")
			}
		})
	}
}

func TestCatalogRejectsInvalidRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	t.Setenv("CONTRACT_CATALOG", path)
	for _, body := range []string{`{}`, `{"templates":{"dao":{"version":"v1","repository":"contribfund-dao"}}}`, `{"templates":{"dao":{"version":"v1","repository":"contribfund-dao","input":null}}}`} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadCatalog(); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}
