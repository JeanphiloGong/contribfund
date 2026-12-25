package aevum

import (
	"bytes"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rpc"
)

func TestVerifyDual(t *testing.T) {
	endpoint := os.Getenv("LAB_DUAL_RPC")
	if endpoint == "" {
		t.Skip("requires a dedicated local Anvil")
	}
	if endpoint != "http://127.0.0.1:48545" {
		t.Fatal("use the dedicated Anvil on 127.0.0.1:48545")
	}
	ctx := t.Context()
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	asset := common.HexToAddress(os.Getenv("TUSD8_ADDRESS"))
	c, err := New(ctx, endpoint, os.Getenv("CORPORATE_ARTIFACT"), hexutil.Encode(crypto.FromECDSA(key)), asset)
	if err != nil {
		t.Fatal(err)
	}
	defer c.RPC.Close()
	from := crypto.PubkeyToAddress(key.PublicKey)
	if err := c.RPC.Client().CallContext(ctx, nil, "anvil_setBalance", from, "0x56BC75E2D63100000"); err != nil {
		t.Fatal(err)
	}

	founderKey, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	owner := crypto.PubkeyToAddress(founderKey.PublicKey)
	allocation := Allocation{"10000000000000", "3000000000000", "1000000000000", "1000000000000", "5000000000000"}
	plan, err := allocation.Plan()
	if err != nil {
		t.Fatal(err)
	}
	digest, err := c.PlanDigest("jean/lab", "lab@jean", owner, allocation)
	if err != nil {
		t.Fatal(err)
	}
	signature, err := crypto.Sign(digest, founderKey)
	if err != nil {
		t.Fatal(err)
	}
	signature[64] += 27
	tampered := plan
	tampered.Initial, tampered.Incentive = plan.Incentive, plan.Initial
	if _, err = c.SignDeployment(ctx, "jean/lab", "lab@jean", owner, tampered, signature); err == nil {
		t.Fatal("tampered plan accepted")
	}
	signed, err := c.SignDeployment(ctx, "jean/lab", "lab@jean", owner, plan, signature)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := signed.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	var tx types.Transaction
	if err := tx.UnmarshalBinary(raw); err != nil {
		t.Fatal(err)
	}
	chain := big.NewInt(44005)
	sender, err := types.Sender(types.LatestSignerForChainID(chain), &tx)
	if err != nil || sender != from || tx.ChainId().Cmp(chain) != 0 || tx.To() != nil || tx.Hash() != signed.Hash() {
		t.Fatalf("unexpected deployment transaction: sender=%s chain=%s err=%v", sender, tx.ChainId(), err)
	}
	args, ok := bytes.CutPrefix(tx.Data(), c.Bytecode)
	if !ok {
		t.Fatal("unexpected creation bytecode")
	}
	values, err := c.ABI.Constructor.Inputs.Unpack(args)
	if err != nil || len(values) != 6 || values[0] != "jean/lab" || values[1] != "lab@jean" || values[2] != asset || values[3] != owner {
		t.Fatalf("constructor arguments %v: %v", values, err)
	}
	if err := c.RPC.SendTransaction(ctx, &tx); err != nil {
		t.Fatal(err)
	}
	if err := c.RPC.Client().CallContext(ctx, nil, "anvil_mine", "0x80"); err != nil {
		t.Fatal(err)
	}
	receipt, err := c.RPC.TransactionReceipt(ctx, tx.Hash())
	if err != nil {
		t.Fatal(err)
	}
	final, err := c.RPC.HeaderByNumber(ctx, big.NewInt(int64(rpc.FinalizedBlockNumber)))
	if err != nil {
		t.Fatal(err)
	}
	if final.Number.Cmp(receipt.BlockNumber) < 0 {
		t.Fatalf("receipt block %s not finalized at %s", receipt.BlockNumber, final.Number)
	}
	if err := c.CheckDeployment(ctx, &tx, receipt, "jean/lab", "lab@jean", owner, plan); err != nil {
		t.Fatal(err)
	}
	if err := c.CheckDeployment(ctx, &tx, receipt, "jean/lab", "lab@jean", from, plan); err == nil || err.Error() != "owner mismatch" {
		t.Fatalf("expected owner mismatch, got %v", err)
	}
	treasury, err := c.Read(ctx, receipt.ContractAddress, receipt.BlockNumber, "treasury")
	if err != nil {
		t.Fatal(err)
	}
	data, err := c.ABI.Pack("balanceOf", treasury)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []common.Address{asset, receipt.ContractAddress} {
		balance, err := c.RPC.CallContract(ctx, ethereum.CallMsg{To: &token, Data: data}, receipt.BlockNumber)
		if err != nil || len(balance) != 32 || new(big.Int).SetBytes(balance).Sign() != 0 {
			t.Fatalf("unexpected treasury balance for %s: %x, %v", token, balance, err)
		}
	}
	t.Logf("tx=%s receipt=%s finalized=%s project=%s treasury=%s", tx.Hash(), receipt.BlockNumber, final.Number, receipt.ContractAddress, treasury)
}
