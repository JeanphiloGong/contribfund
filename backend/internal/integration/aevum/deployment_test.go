package aevum

import (
	"context"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
)

func TestRejectIncompleteArtifact(t *testing.T) {
	path := t.TempDir() + "/share.json"
	raw := `{"abi":[{"type":"constructor","inputs":[{"type":"string"},{"type":"string"},{"type":"address"},{"type":"address"}]}],"bytecode":{"object":"0x01"}}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := New(t.Context(), "", path, "", common.HexToAddress("0x1234"))
	if err == nil || !strings.Contains(err.Error(), "expected Corporate") {
		t.Fatal(err)
	}
}

type deploymentRPC struct {
	t           *testing.T
	block       *types.Header
	treasury    common.Address
	missingCode bool
	values      map[common.Address]map[string]hexutil.Bytes
}

func (r *deploymentRPC) GetBlockByNumber(n string, full bool) *types.Header {
	if n != "0x2a" {
		r.t.Errorf("block %s", n)
	}
	return r.block
}
func (r *deploymentRPC) GetCode(addr common.Address, n string) hexutil.Bytes {
	if n != "0x2a" {
		r.t.Errorf("code read at %s", n)
	}
	if r.missingCode && addr == r.treasury {
		return nil
	}
	return []byte{1}
}
func (r *deploymentRPC) Call(_ context.Context, call struct {
	To    common.Address
	Input string
}, n string) hexutil.Bytes {
	if n != "0x2a" {
		r.t.Errorf("call at %s", n)
	}
	return r.values[call.To][call.Input]
}
func TestCheckDeployment(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	owner := crypto.PubkeyToAddress(key.PublicKey)
	p := crypto.CreateAddress(owner, 0)
	vault := crypto.CreateAddress(p, 1)
	asset := common.HexToAddress("0xbeef")
	header := &types.Header{Number: big.NewInt(42), Difficulty: big.NewInt(1)}
	fixture := &deploymentRPC{t: t, block: header, treasury: vault, values: map[common.Address]map[string]hexutil.Bytes{p: {}, vault: {}}}
	server := rpc.NewServer()
	defer server.Stop()
	if err := server.RegisterName("eth", fixture); err != nil {
		t.Fatal(err)
	}
	c := Client{RPC: ethclient.NewClient(rpc.DialInProc(server)), DeployKey: key, Settlement: asset, ABI: abi.ABI{Methods: map[string]abi.Method{}}}
	defer c.RPC.Close()
	for name, value := range map[string]any{"name": "jean/test", "symbol": "TST", "owner": owner, "settlementToken": asset, "treasury": vault, "totalSupply": big.NewInt(300), "maxSupply": big.NewInt(1000), "founder": owner, "cumulativeIssued": big.NewInt(300), "remainingRewards": big.NewInt(400), "remainingFunding": big.NewInt(200), "unallocated": big.NewInt(100), "lockedRewards": big.NewInt(0)} {
		typ := "uint256"
		switch value.(type) {
		case common.Address:
			typ = "address"
		case string:
			typ = "string"
		case bool:
			typ = "bool"
		}
		output, _ := abi.NewType(typ, "", nil)
		m := abi.NewMethod(name, name, abi.Function, "view", true, false, nil, abi.Arguments{{Type: output}})
		c.ABI.Methods[name] = m
		fixture.values[p][hexutil.Encode(m.ID)], err = m.Outputs.Pack(value)
		if err != nil {
			t.Fatal(err)
		}
	}
	selector := func(sig string) string { return hexutil.Encode(crypto.Keccak256([]byte(sig))[:4]) }
	for sig, value := range map[string]common.Address{"share()": p, "asset()": asset, "owner()": owner} {
		fixture.values[vault][selector(sig)] = common.LeftPadBytes(value.Bytes(), 32)
	}
	plan, err := (Allocation{"1000", "300", "400", "200", "100"}).Plan()
	if err != nil {
		t.Fatal(err)
	}
	addrType, _ := abi.NewType("address", "", nil)
	uintType, _ := abi.NewType("uint256", "", nil)
	c.ABI.Methods["balanceOf"] = abi.NewMethod("balanceOf", "balanceOf", abi.Function, "view", true, false, abi.Arguments{{Type: addrType}}, abi.Arguments{{Type: uintType}})
	input, _ := c.ABI.Pack("balanceOf", owner)
	fixture.values[p][hexutil.Encode(input)] = common.LeftPadBytes(plan.Initial.Bytes(), 32)
	tx := types.NewTx(&types.LegacyTx{})
	receipt := &types.Receipt{BlockHash: header.Hash(), BlockNumber: header.Number, ContractAddress: p, TxHash: tx.Hash(), Status: 1}
	check := func() error { return c.CheckDeployment(t.Context(), tx, receipt, "jean/test", "TST", owner, plan) }
	if err := check(); err != nil {
		t.Fatal(err)
	}
	for _, sig := range []string{"owner()", "share()", "asset()"} {
		k := selector(sig)
		original := fixture.values[vault][k]
		fixture.values[vault][k] = make([]byte, 32)
		if err := check(); err == nil || !strings.Contains(err.Error(), sig) {
			t.Errorf("%s: %v", sig, err)
		}
		fixture.values[vault][k] = original
	}
	fixture.values[p][hexutil.Encode(input)] = make([]byte, 32)
	if err := check(); err == nil || !strings.Contains(err.Error(), "founder balance") {
		t.Fatal(err)
	}
	fixture.values[p][hexutil.Encode(input)] = common.LeftPadBytes(plan.Initial.Bytes(), 32)
	fixture.missingCode = true
	if err := check(); err == nil {
		t.Fatal("accepted treasury with no code")
	}
	fixture.missingCode = false
	receipt.BlockHash = common.Hash{}
	if err := check(); err == nil {
		t.Fatal("accepted changed block")
	}
}
