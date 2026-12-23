package contribution

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestMerge(t *testing.T) {
	m := Merge{Repo: 7, Author: 9, Merged: true, Base: "main", SHA: strings.Repeat("ab", 20)}
	key, err := MergeKey(7, "main", m)
	if err != nil {
		t.Fatal(err)
	}
	const want = "423ea8ead5859bc830656752d2fef8e976a171d31396607e469c8cddde64aabd"
	if hex.EncodeToString(key[:]) != want {
		t.Fatalf("unexpected v1 key %x", key)
	}

	m.SHA = strings.ToUpper(m.SHA)
	if got, err := MergeKey(7, "main", m); err != nil || got != key {
		t.Fatalf("SHA case changed the key: %x, %v", got, err)
	}
	m.Repo = 8
	if got, err := MergeKey(8, "main", m); err != nil || got == key {
		t.Fatalf("expected a distinct repository key, got %x, %v", got, err)
	}
	m.Repo = 7
	m.SHA = strings.Repeat("cd", 32)
	if got, err := MergeKey(7, "main", m); err != nil || got == key {
		t.Fatalf("expected a distinct key for a 64-digit SHA, got %x, %v", got, err)
	}
}

func TestMergeKeyRejectsIneligibleMerge(t *testing.T) {
	sha := strings.Repeat("ab", 20)
	for name, m := range map[string]Merge{
		"wrong repository": {8, 9, true, "main", sha},
		"wrong branch":     {7, 9, true, "dev", sha},
		"missing author":   {7, 0, true, "main", sha},
		"unmerged":         {7, 9, false, "main", sha},
		"short SHA":        {7, 9, true, "main", "ab12"},
		"non-hex SHA":      {7, 9, true, "main", strings.Repeat("xy", 20)},
		"zero SHA":         {7, 9, true, "main", strings.Repeat("0", 40)},
	} {
		if got, err := MergeKey(7, "main", m); err == nil || got != [32]byte{} {
			t.Errorf("%s: got %x, %v", name, got, err)
		}
	}
}
