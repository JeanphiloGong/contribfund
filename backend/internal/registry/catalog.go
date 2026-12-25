package registry

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type Artifact struct {
	Creation, Name, Description string
	ABI, UserDoc, DevDoc, Guide json.RawMessage
}

type Catalog struct {
	Version, Compiler string
	Input             json.RawMessage
	Templates         map[string]Artifact
}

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
	if err := json.Unmarshal(raw, &c); err != nil {
		return Catalog{}, err
	}
	if c.Version != "095f964" || len(c.Input) == 0 || bytes.Equal(c.Input, []byte("null")) {
		return Catalog{}, errors.New("unexpected catalog version or missing compiler input")
	}
	return c, nil
}

// Match identifies a direct deployment by its creation code and the number
// of 32-byte constructor arguments. The argument values vary by project.
func (c Catalog) Match(input []byte) string {
	for kind, slots := range map[string]int{"subscription": 4, "lifetime": 3} {
		code, err := hex.DecodeString(c.Templates[kind].Creation)
		if err == nil && len(code) > 0 && len(input) == len(code)+slots*32 && bytes.HasPrefix(input, code) {
			return kind
		}
	}
	return ""
}
