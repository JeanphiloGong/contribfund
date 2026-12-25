package projecthttp

import (
	"bytes"
	"errors"
	"math/big"
	"net/http"
	"strings"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The test site's allowlist grants no repository or project management rights.
type fundingProject struct {
	ProjectID  string          `json:"projectId"`
	UserID     string          `json:"userId"`
	ChainID    int64           `json:"chainId"`
	Status     string          `json:"status"`
	Version    string          `json:"version,omitempty"`
	Token      common.Address  `json:"token"`
	Treasury   common.Address  `json:"treasury"`
	Asset      common.Address  `json:"asset"`
	Deployment common.Hash     `json:"deployment"`
	Wallet     *common.Address `json:"wallet"`
	Eligible   bool            `json:"eligible"`
}

func (h Handler) fundingProject(w http.ResponseWriter, r *http.Request) (fundingProject, bool) {
	var p fundingProject
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		fail(w, 404, "PROJECT_NOT_FOUND")
		return p, false
	}
	p.UserID = user.ID
	p.ProjectID = id.String()
	for _, entry := range strings.Split(h.FundingInvestors, ",") {
		if strings.TrimSpace(entry) == p.ProjectID+"/"+user.ID {
			p.Eligible = true
			break
		}
	}
	var addr, hash *string
	var raw []byte
	err = h.Pool.QueryRow(r.Context(), `SELECT chain_id,status,contract_address,deployment_tx_hash,signed_transaction
    FROM projects JOIN project_contracts USING(project_id)
    WHERE project_id=$1 AND (owner_id=$2 OR $3)`, id, user.ID, p.Eligible).Scan(&p.ChainID, &p.Status, &addr, &hash, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "PROJECT_NOT_FOUND")
		return p, false
	}
	if err != nil {
		internal(w, err)
		return p, false
	}
	if p.Status != "deployed" {
		return p, true
	}
	if b := user.ActiveWalletBinding; b != nil && b.ChainID == 44005 {
		wallet := common.HexToAddress(b.WalletAddress)
		p.Wallet = &wallet
	}
	var tx types.Transaction
	if p.ChainID != 44005 || tx.UnmarshalBinary(raw) != nil || tx.To() != nil || tx.ChainId().Cmp(big.NewInt(44005)) != 0 ||
		tx.Hash() != common.HexToHash(*hash) || !bytes.HasPrefix(tx.Data(), h.Chain.Bytecode) {
		p.Status = "unsupported"
		return p, true
	}
	signer, err := types.Sender(types.LatestSignerForChainID(tx.ChainId()), &tx)
	if err != nil || signer != h.Chain.Deployer() || crypto.CreateAddress(signer, tx.Nonce()) != common.HexToAddress(*addr) {
		p.Status = "unsupported"
		return p, true
	}
	for _, method := range []string{"round", "roundLeft", "price", "closes", "subscribe"} {
		if _, ok := h.Chain.ABI.Methods[method]; !ok {
			p.Status = "unsupported"
			return p, true
		}
	}
	p.Token = common.HexToAddress(*addr)
	// The first CREATE in Corporate's constructor deploys its treasury.
	p.Treasury = crypto.CreateAddress(p.Token, 1)
	p.Asset = h.Chain.Settlement
	p.Deployment = tx.Hash()
	p.Version = crypto.Keccak256Hash(h.Chain.Bytecode).Hex()
	return p, true
}

func (h Handler) Funding(w http.ResponseWriter, r *http.Request) {
	if p, ok := h.fundingProject(w, r); ok {
		send(w, 200, p)
	}
}
