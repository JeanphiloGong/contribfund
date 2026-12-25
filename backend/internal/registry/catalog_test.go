package registry

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestCatalog(t *testing.T) {
	if os.Getenv("CONTRACT_CATALOG") == "" {
		t.Skip("set CONTRACT_CATALOG to the published catalog")
	}
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for kind, size := range map[string]int{"subscription": 128, "lifetime": 96} {
		t.Run(kind, func(t *testing.T) {
			a := c.Templates[kind]
			if a.Name == "" || a.Description == "" || len(a.Guide) == 0 || len(a.ABI) == 0 {
				t.Fatal("missing template documentation or ABI")
			}
			code, err := hex.DecodeString(a.Creation)
			if err != nil || len(code) == 0 {
				t.Fatal("invalid creation code")
			}
			input := append(code, make([]byte, size)...)
			if got := c.Match(input); got != kind {
				t.Fatalf("got %q, want %q", got, kind)
			}
			input[len(input)-1] = 1
			if c.Match(input) != kind {
				t.Fatal("constructor values changed the template identity")
			}
			if c.Match(input[:len(input)-1]) != "" || c.Match(append(input, 0)) != "" {
				t.Fatal("accepted incorrect constructor length")
			}
			input[0] ^= 1
			if c.Match(input) != "" {
				t.Fatal("accepted modified creation code")
			}
		})
	}
}

func TestCatalogRejectsInvalidRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	t.Setenv("CONTRACT_CATALOG", path)
	for _, body := range []string{
		`{"version":"other","input":{}}`,
		`{"version":"095f964"}`,
		`{"version":"095f964","input":null}`,
	} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadCatalog(); err == nil {
			t.Errorf("accepted invalid catalog %s", body)
		}
	}
}
