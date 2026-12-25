package aevum

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

type Client struct {
	RPC        *ethclient.Client
	ABI        abi.ABI
	Bytecode   []byte
	Settlement common.Address
	DeployKey  *ecdsa.PrivateKey
}

func New(ctx context.Context, rpcURL, artifactPath, deploymentKey string, settlement common.Address) (*Client, error) {
	if settlement == (common.Address{}) {
		return nil, errors.New("settlement token is required")
	}
	raw, err := os.ReadFile(artifactPath)
	if err != nil {
		return nil, err
	}
	var artifact struct {
		ABI      json.RawMessage `json:"abi"`
		Bytecode struct {
			Object hexutil.Bytes `json:"object"`
		} `json:"bytecode"`
	}
	if err = json.Unmarshal(raw, &artifact); err != nil {
		return nil, err
	}
	contractABI, err := abi.JSON(strings.NewReader(string(artifact.ABI)))
	if err != nil {
		return nil, err
	}
	args := contractABI.Constructor.Inputs
	if len(args) != 6 || args[0].Type.String() != "string" || args[1].Type.String() != "string" ||
		args[2].Type.String() != "address" || args[3].Type.String() != "address" ||
		args[4].Type.String() != "(uint256,uint256,uint256,uint256,uint256)" ||
		strings.Join(args[4].Type.TupleRawNames, ",") != "cap,initial,incentive,funding,unallocated" ||
		args[5].Type.String() != "bytes" {
		return nil, errors.New("expected Corporate name, symbol, asset, founder, plan and signature")
	}
	for _, method := range []string{
		"treasury", "proposeChange", "voteChange", "executeChange", "reserveReward", "releaseReward", "cancelReward",
		"rewardExecutor", "setRewardExecutor",
		"reservations", "lockedRewards", "remainingRewards", "remainingFunding", "unallocated",
		"contributionIssued", "maxSupply", "founder", "cumulativeIssued", "balanceOf",
		"name", "symbol", "owner", "settlementToken", "totalSupply",
	} {
		if _, ok := contractABI.Methods[method]; !ok {
			return nil, fmt.Errorf("missing %s", method)
		}
	}
	if len(artifact.Bytecode.Object) == 0 {
		return nil, errors.New("Corporate bytecode is empty")
	}
	key, err := crypto.HexToECDSA(strings.TrimPrefix(deploymentKey, "0x"))
	if err != nil {
		return nil, errors.New("invalid deployment key")
	}
	rpc, err := ethclient.DialContext(ctx, rpcURL)
	if err != nil {
		return nil, err
	}
	chain, err := rpc.ChainID(ctx)
	if err != nil || chain.Cmp(big.NewInt(44005)) != 0 {
		rpc.Close()
		return nil, errors.New("deployment RPC must use chain 44005")
	}
	return &Client{rpc, contractABI, artifact.Bytecode.Object, settlement, key}, nil
}

func (c *Client) SignDeployment(ctx context.Context, name, symbol string, owner common.Address, plan Plan, signature []byte) (*types.Transaction, error) {
	args, err := c.ABI.Pack("", name, symbol, c.Settlement, owner, plan, signature)
	if err != nil {
		return nil, err
	}
	data := append(append([]byte(nil), c.Bytecode...), args...)
	from := c.Deployer()
	nonce, err := c.RPC.PendingNonceAt(ctx, from)
	if err != nil {
		return nil, err
	}
	price, err := c.RPC.SuggestGasPrice(ctx)
	if err != nil {
		return nil, err
	}
	gas, err := c.RPC.EstimateGas(ctx, ethereum.CallMsg{From: from, GasPrice: price, Data: data})
	if err != nil {
		return nil, err
	}
	tx := types.NewTx(&types.LegacyTx{Nonce: nonce, GasPrice: price, Gas: gas, Data: data})
	return types.SignTx(tx, types.LatestSignerForChainID(big.NewInt(44005)), c.DeployKey)
}

func (c *Client) Read(ctx context.Context, contract common.Address, block *big.Int, method string, args ...any) (any, error) {
	data, err := c.ABI.Pack(method, args...)
	if err != nil {
		return nil, err
	}
	raw, err := c.RPC.CallContract(ctx, ethereum.CallMsg{To: &contract, Data: data}, block)
	if err != nil {
		return nil, err
	}
	result, err := c.ABI.Unpack(method, raw)
	if err != nil {
		return nil, err
	}
	if len(result) != 1 {
		return nil, fmt.Errorf("unexpected output from %s", method)
	}
	return result[0], nil
}

func (c *Client) CheckDeployment(ctx context.Context, tx *types.Transaction, receipt *types.Receipt, name, symbol string, owner common.Address, plan Plan) error {
	from := c.Deployer()
	if receipt == nil || receipt.Status != types.ReceiptStatusSuccessful || receipt.BlockNumber == nil || tx.To() != nil {
		return errors.New("not a successful deployment")
	}
	code, err := c.RPC.CodeAt(ctx, receipt.ContractAddress, receipt.BlockNumber)
	if err != nil || len(code) == 0 {
		return errors.New("missing deployed code")
	}
	if receipt.ContractAddress != crypto.CreateAddress(from, tx.Nonce()) || receipt.TxHash != tx.Hash() {
		return errors.New("deployment address or hash mismatch")
	}
	for _, expected := range []struct {
		method string
		value  string
	}{
		{"name", name}, {"symbol", symbol}, {"owner", owner.Hex()},
		{"settlementToken", c.Settlement.Hex()}, {"founder", owner.Hex()},
		{"totalSupply", plan.Initial.String()}, {"cumulativeIssued", plan.Initial.String()},
		{"maxSupply", plan.Cap.String()}, {"remainingRewards", plan.Incentive.String()},
		{"remainingFunding", plan.Funding.String()}, {"unallocated", plan.Unallocated.String()}, {"lockedRewards", "0"},
	} {
		value, err := c.Read(ctx, receipt.ContractAddress, receipt.BlockNumber, expected.method)
		if err != nil {
			return err
		}
		if fmt.Sprint(value) != expected.value {
			return fmt.Errorf("%s mismatch", expected.method)
		}
	}
	balance, err := c.Read(ctx, receipt.ContractAddress, receipt.BlockNumber, "balanceOf", owner)
	if err != nil {
		return err
	}
	if fmt.Sprint(balance) != plan.Initial.String() {
		return errors.New("founder balance mismatch")
	}
	value, err := c.Read(ctx, receipt.ContractAddress, receipt.BlockNumber, "treasury")
	if err != nil {
		return err
	}
	treasury, ok := value.(common.Address)
	if !ok || treasury == (common.Address{}) || treasury == receipt.ContractAddress || treasury == c.Settlement {
		return errors.New("invalid treasury address")
	}
	code, err = c.RPC.CodeAt(ctx, treasury, receipt.BlockNumber)
	if err != nil {
		return err
	}
	if len(code) == 0 {
		return errors.New("missing treasury code")
	}
	for method, want := range map[string]common.Address{
		"share()": receipt.ContractAddress, "asset()": c.Settlement, "owner()": owner,
	} {
		data := crypto.Keccak256([]byte(method))[:4]
		got, err := c.RPC.CallContract(ctx, ethereum.CallMsg{To: &treasury, Data: data}, receipt.BlockNumber)
		if err != nil {
			return fmt.Errorf("treasury %s: %w", method, err)
		}
		if len(got) != 32 || common.BytesToHash(got) != common.BytesToHash(want.Bytes()) {
			return fmt.Errorf("treasury %s mismatch", method)
		}
	}
	block, err := c.RPC.HeaderByNumber(ctx, receipt.BlockNumber)
	if err != nil {
		return err
	}
	if block.Hash() != receipt.BlockHash {
		return errors.New("deployment block changed during verification")
	}
	return nil
}
