package sharerules

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"
)

type Policy struct {
	Version    int    `yaml:"version"`
	BaseBranch string `yaml:"base_branch"`
	Issuance   struct {
		Mode      string `yaml:"mode"`
		Min       int64  `yaml:"min_shares"`
		Max       int64  `yaml:"max_shares"`
		Threshold int    `yaml:"approval_threshold"`
		Approvers []struct {
			GiteaUserID int64 `yaml:"gitea_user_id"`
		} `yaml:"approvers"`
	} `yaml:"issuance"`
}

func Parse(raw []byte, ownerID int64) (Policy, string, error) {
	var policy Policy
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&policy); err != nil {
		return policy, "", err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return policy, "", errors.New("expected one rule document")
	}
	rule := policy.Issuance
	if policy.Version < 1 || policy.BaseBranch != "default" || rule.Mode != "manual_review" ||
		rule.Min < 1 || rule.Max < rule.Min || rule.Threshold != 1 ||
		len(rule.Approvers) != 1 || rule.Approvers[0].GiteaUserID != ownerID || ownerID < 1 {
		return policy, "", errors.New("invalid owner, threshold, branch or share limits")
	}
	return policy, fmt.Sprintf("sha256:%x", sha256.Sum256(raw)), nil
}
