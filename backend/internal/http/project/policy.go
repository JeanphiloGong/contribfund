package projecthttp

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"strings"
	"time"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

//go:embed role.json
var roleJSON string

var roleABI, roleABIErr = abi.JSON(strings.NewReader(roleJSON))

type ticket struct {
	Decision, Pr, Head, Member [32]byte
	Version                    *big.Int
	Wallet, Recipient          common.Address
	Amount, Deadline           *big.Int
}

var errPolicyRejected = errors.New("reward policy rejected the reservation")

type grant struct {
	Policy, Wallet, Role, Verifier string
	Version                        int64
}

func (h Handler) PolicyInfo(w http.ResponseWriter, r *http.Request) {
	p, ok := h.find(w, r)
	if !ok {
		return
	}
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	var policy, template string
	err := h.Pool.QueryRow(r.Context(), `SELECT coalesce(a.policy,''),c.template
 FROM project_contracts c LEFT JOIN reward_policies a USING(project_id)
 WHERE project_id=$1`, p.ID).Scan(&policy, &template)
	if err != nil {
		internal(w, err)
		return
	}
	member, err := uuid.Parse(user.ID)
	if err != nil {
		internal(w, err)
		return
	}
	send(w, 200, map[string]any{"policy": policy, "token": p.Address, "template": template,
		"member": common.BytesToHash(member[:]).Hex()})
}

func (h Handler) policyCall(ctx context.Context, tx pgx.Tx, p projectRecord, uid string,
	id uuid.UUID, n int64, head, to string, amount *big.Int) (common.Address, common.Address, []byte, error) {
	var g grant
	err := tx.QueryRow(ctx, `SELECT a.policy,m.wallet,m.role_key,a.verifier,m.version
 FROM reward_policies a JOIN reward_members m USING(project_id)
 JOIN wallet_bindings b ON b.user_id=m.user_id AND b.chain_id=44005
 AND lower(b.wallet_address)=m.wallet AND b.revoked_at IS NULL
 WHERE a.project_id=$1 AND m.user_id=$2 AND m.active FOR SHARE OF m,b,a`, p.ID, uid).
		Scan(&g.Policy, &g.Wallet, &g.Role, &g.Verifier, &g.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return common.Address{}, common.Address{}, nil, nil
	}
	if err != nil {
		return common.Address{}, common.Address{}, nil, err
	}
	member, err := uuid.Parse(uid)
	if err != nil {
		return common.Address{}, common.Address{}, nil, err
	}
	target := common.HexToAddress(g.Policy)
	wallet := common.HexToAddress(g.Wallet)
	mid := common.BytesToHash(member[:])
	version := big.NewInt(g.Version)
	rpc := h.Chain.RPC
	active, err := h.matchesMember(ctx, target, mid, wallet, common.HexToHash(g.Role), version)
	if err != nil || !active {
		return common.Address{}, common.Address{}, nil, err
	}
	key, err := crypto.HexToECDSA(os.Getenv("LAB_REWARD_VERIFIER_KEY"))
	if err != nil || crypto.PubkeyToAddress(key.PublicKey) != common.HexToAddress(g.Verifier) {
		return common.Address{}, common.Address{}, nil, fmt.Errorf("verifier unavailable")
	}
	pr := crypto.Keccak256Hash([]byte(fmt.Sprintf("%s/%d/%d", p.ID, *p.Repository, n)))
	deadline := time.Now().Unix() + 600
	a := ticket{common.BytesToHash(id[:]), pr, crypto.Keccak256Hash([]byte(head)), mid, version,
		wallet, common.HexToAddress(to), amount, big.NewInt(deadline)}
	encoded, err := roleABI.Methods["digest"].Inputs.Pack(a)
	if err != nil {
		return common.Address{}, common.Address{}, nil, err
	}
	token := common.HexToAddress(*p.Address)
	digest := crypto.Keccak256(common.LeftPadBytes(big.NewInt(44005).Bytes(), 32),
		common.LeftPadBytes(token.Bytes(), 32), common.LeftPadBytes(target.Bytes(), 32), encoded)
	proof, err := crypto.Sign(digest, key)
	if err != nil {
		return common.Address{}, common.Address{}, nil, err
	}
	proof[64] += 27
	data, err := roleABI.Pack("confirm", a, proof)
	if err != nil {
		return common.Address{}, common.Address{}, nil, err
	}
	if _, err = rpc.CallContract(ctx, ethereum.CallMsg{From: wallet, To: &target, Data: data}, nil); err != nil {
		if _, reverted := ethclient.RevertErrorData(err); reverted {
			return common.Address{}, common.Address{}, nil, errPolicyRejected
		}
		return common.Address{}, common.Address{}, nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO reward_evidence
 (decision_id,policy,role_key,member_version,wallet,expires,call_data) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		id, g.Policy, g.Role, g.Version, g.Wallet, deadline, data)
	if err != nil {
		return common.Address{}, common.Address{}, nil, err
	}
	return wallet, target, data, nil
}

func (h Handler) validRole(ctx context.Context, a approval) bool {
	var role string
	var version int64
	err := h.Pool.QueryRow(ctx, `SELECT e.role_key,e.member_version FROM reward_evidence e
 JOIN reward_members m ON m.project_id=$2 AND m.user_id=$3 AND m.active
 JOIN reward_policies p ON p.project_id=m.project_id AND p.policy=e.policy
 WHERE e.decision_id=$1 AND e.wallet=m.wallet AND e.member_version=m.version
 AND e.role_key=m.role_key AND lower(e.policy)=lower($4) AND e.call_data=$5
 AND lower(e.wallet)=lower($6)`, a.id, a.project.ID, a.reviewer, a.target, a.data, a.signer).Scan(&role, &version)
	if err != nil {
		return false
	}
	member := uuid.MustParse(a.reviewer)
	active, err := h.matchesMember(ctx, common.HexToAddress(a.target), common.BytesToHash(member[:]), common.HexToAddress(a.signer), common.HexToHash(role), big.NewInt(version))
	return err == nil && active
}

func (h Handler) matchesMember(ctx context.Context, policy common.Address, member common.Hash, wallet common.Address, role common.Hash, version *big.Int) (bool, error) {
	if roleABIErr != nil {
		return false, roleABIErr
	}
	input, err := roleABI.Pack("members", member)
	if err != nil {
		return false, err
	}
	got, err := h.Chain.RPC.CallContract(ctx, ethereum.CallMsg{To: &policy, Data: input}, nil)
	if err != nil {
		return false, err
	}
	want, err := roleABI.Methods["members"].Outputs.Pack(wallet, role, version)
	return bytes.Equal(got, want), err
}
