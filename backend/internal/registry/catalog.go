package registry

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/ethereum/go-ethereum/accounts/abi"
)

type Artifact struct {
	Repository, Version, Compiler      string
	Creation, Name, Description        string
	Input, ABI, UserDoc, DevDoc, Guide json.RawMessage
	Slots                              []string
}

type Catalog struct {
	Templates map[string]Artifact
}

// LoadCatalog reads the local release bundle assembled from templates.lock.json.
func LoadCatalog() (Catalog, error) {
	path := os.Getenv("CONTRACT_CATALOG")
	if !filepath.IsAbs(path) {
		return Catalog{}, errors.New("CONTRACT_CATALOG must be an absolute path")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Catalog{}, err
	}
	var c Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		return Catalog{}, err
	}
	if len(c.Templates) == 0 {
		return Catalog{}, errors.New("empty template catalog")
	}
	for kind, a := range c.Templates {
		if a.Repository != "contribfund-"+kind || a.Version == "" || len(a.Input) == 0 || bytes.Equal(a.Input, []byte("null")) {
			return Catalog{}, errors.New("missing template provenance for " + kind)
		}
	}
	return c, nil
}

// Match requires the exact creation code and canonical ABI constructor arguments.
// It identifies the deployed template without granting any business permissions.
func (c Catalog) Match(input []byte) string {
	for kind, a := range c.Templates {
		code, err := hex.DecodeString(a.Creation)
		if err != nil || len(code) == 0 || !bytes.HasPrefix(input, code) {
			continue
		}
		contract, err := abi.JSON(bytes.NewReader(a.ABI))
		if err != nil {
			continue
		}
		args := contract.Constructor.Inputs
		payload := input[len(code):]
		values, err := args.Unpack(payload)
		if err != nil {
			continue
		}
		packed, err := args.Pack(values...)
		if err == nil && bytes.Equal(packed, payload) {
			return kind
		}
	}
	return ""
}
