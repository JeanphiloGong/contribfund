package wallethttp

import (
	"encoding/hex"
	"testing"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestVerifyWalletSignature(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	const message = "ContribFund wallet binding\nNonce: test"
	address := crypto.PubkeyToAddress(key.PublicKey)
	signature, err := crypto.Sign(accounts.TextHash([]byte(message)), key)
	if err != nil {
		t.Fatal(err)
	}
	signature[crypto.RecoveryIDOffset] += 27
	encoded := "0x" + hex.EncodeToString(signature)
	if !verifyWalletSignature(message, encoded, address) {
		t.Fatal("valid personal_sign signature rejected")
	}
	if verifyWalletSignature(message+"\n", encoded, address) {
		t.Fatal("accepted a signature for a different message")
	}
	if verifyWalletSignature(message, encoded, common.HexToAddress("0x01")) {
		t.Fatal("accepted a signature for a different address")
	}
	for _, invalid := range []string{"", "0xzz", encoded[:len(encoded)-2], encoded[:len(encoded)-2] + "ff"} {
		if verifyWalletSignature(message, invalid, address) {
			t.Fatal("accepted malformed signature")
		}
	}
}
