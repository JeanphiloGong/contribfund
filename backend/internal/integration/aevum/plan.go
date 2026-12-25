package aevum

import (
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

// Allocation uses decimal strings in the API and PostgreSQL, in millionths of a share.
type Allocation struct {
	Cap         string `json:"cap"`
	Initial     string `json:"initial"`
	Incentive   string `json:"incentive"`
	Funding     string `json:"funding"`
	Unallocated string `json:"unallocated"`
}

// Plan matches the Solidity constructor tuple.
type Plan struct {
	Cap, Initial, Incentive, Funding, Unallocated *big.Int
}

func (a Allocation) Plan() (Plan, error) {
	var p Plan
	for _, field := range []struct {
		raw string
		dst **big.Int
	}{
		{a.Cap, &p.Cap}, {a.Initial, &p.Initial}, {a.Incentive, &p.Incentive}, {a.Funding, &p.Funding}, {a.Unallocated, &p.Unallocated},
	} {
		if len(field.raw) > 63 {
			return Plan{}, errors.New("share amount exceeds uint208")
		}
		v, ok := new(big.Int).SetString(field.raw, 10)
		if !ok || v.Sign() < 0 || v.BitLen() > 208 || v.String() != field.raw {
			return Plan{}, errors.New("invalid share amount")
		}
		*field.dst = v
	}
	sum := new(big.Int).Add(p.Initial, p.Incentive)
	sum.Add(sum, p.Funding).Add(sum, p.Unallocated)
	if p.Initial.Sign() == 0 || p.Incentive.Sign() == 0 || sum.Cmp(p.Cap) != 0 {
		return Plan{}, errors.New("invalid allocation")
	}
	return p, nil
}

func (c *Client) Deployer() common.Address {
	return crypto.PubkeyToAddress(c.DeployKey.PublicKey)
}

func (c *Client) PlanDigest(name, symbol string, owner common.Address, a Allocation) ([]byte, error) {
	digest, _, err := apitypes.TypedDataAndHash(apitypes.TypedData{
		Domain:      apitypes.TypedDataDomain{Name: "ContribFund", Version: "1", ChainId: math.NewHexOrDecimal256(44005), VerifyingContract: c.Deployer().Hex()},
		PrimaryType: "Plan",
		Types: apitypes.Types{
			"EIP712Domain": {{Name: "name", Type: "string"}, {Name: "version", Type: "string"}, {Name: "chainId", Type: "uint256"}, {Name: "verifyingContract", Type: "address"}},
			"Plan": {{Name: "name", Type: "string"}, {Name: "symbol", Type: "string"}, {Name: "asset", Type: "address"}, {Name: "founder", Type: "address"},
				{Name: "cap", Type: "uint256"}, {Name: "initial", Type: "uint256"}, {Name: "incentive", Type: "uint256"}, {Name: "funding", Type: "uint256"}, {Name: "unallocated", Type: "uint256"}},
		},
		Message: apitypes.TypedDataMessage{"name": name, "symbol": symbol, "asset": c.Settlement.Hex(), "founder": owner.Hex(),
			"cap": a.Cap, "initial": a.Initial, "incentive": a.Incentive, "funding": a.Funding, "unallocated": a.Unallocated},
	})
	return digest, err
}
