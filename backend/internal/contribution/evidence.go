package contribution

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

type Merge struct {
	Repo, Author int64
	Merged       bool
	Base, SHA    string
}

func MergeKey(repo int64, branch string, m Merge) ([32]byte, error) {
	if repo <= 0 || m.Repo != repo || m.Author <= 0 || !m.Merged || branch == "" || m.Base != branch {
		return [32]byte{}, errors.New("ineligible merge")
	}

	raw, err := hex.DecodeString(m.SHA)
	if err != nil || (len(raw) != 20 && len(raw) != 32) || strings.Trim(m.SHA, "0") == "" {
		return [32]byte{}, errors.New("invalid merge SHA")
	}
	return sha256.Sum256([]byte(fmt.Sprintf("contribfund:merge:v1:%d:%x", repo, raw))), nil
}
