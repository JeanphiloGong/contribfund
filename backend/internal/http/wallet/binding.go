package wallethttp

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct {
	Pool   *pgxpool.Pool
	Origin string
}

type bindingInput struct {
	ChainID   int64  `json:"chainId"`
	Address   string `json:"walletAddress"`
	Nonce     string `json:"nonce"`
	Signature string `json:"signature"`
}

func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func reject(w http.ResponseWriter, status int, code string) {
	write(w, status, map[string]any{"error": map[string]any{
		"code": code, "message": code, "details": map[string]any{},
	}})
}

func (h Handler) input(w http.ResponseWriter, r *http.Request) (bindingInput, string, bool) {
	user, ok := identityhttp.AuthenticatedUserFromContext(r.Context())
	if !ok {
		reject(w, 401, "AUTHENTICATION_REQUIRED")
		return bindingInput{}, "", false
	}
	if r.Header.Get("Origin") != h.Origin || h.Origin == "" {
		reject(w, 403, "ORIGIN_DENIED")
		return bindingInput{}, "", false
	}
	var in bindingInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	if decoder.Decode(&in) != nil || decoder.Decode(new(any)) != io.EOF {
		reject(w, 400, "INVALID_JSON")
		return bindingInput{}, "", false
	}
	if in.ChainID != 44005 {
		reject(w, 422, "UNSUPPORTED_CHAIN")
		return bindingInput{}, "", false
	}
	if !common.IsHexAddress(in.Address) || common.HexToAddress(in.Address) == (common.Address{}) {
		reject(w, 422, "INVALID_WALLET_ADDRESS")
		return bindingInput{}, "", false
	}
	in.Address = common.HexToAddress(in.Address).Hex()
	return in, user.ID, true
}

func digest(nonce string) string {
	sum := sha256.Sum256([]byte(nonce))
	return hex.EncodeToString(sum[:])
}

func (h Handler) Nonce(w http.ResponseWriter, r *http.Request) {
	in, userID, ok := h.input(w, r)
	if !ok {
		return
	}
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		reject(w, 500, "INTERNAL_ERROR")
		return
	}
	nonce := hex.EncodeToString(random[:])
	expires := time.Now().UTC().Add(10 * time.Minute).Truncate(time.Second)
	message := fmt.Sprintf("ContribFund wallet binding\nOrigin: %s\nUser: %s\nChain ID: %d\nWallet: %s\nNonce: %s\nExpires at: %s",
		h.Origin, userID, in.ChainID, in.Address, nonce, expires.Format(time.RFC3339))
	_, err := h.Pool.Exec(r.Context(), `
        INSERT INTO wallet_nonces (nonce_hash, user_id, chain_id, wallet_address, message, expires_at)
        VALUES ($1, $2, $3, $4, $5, $6)`, digest(nonce), userID, in.ChainID, in.Address, message, expires)
	if err != nil {
		reject(w, 500, "INTERNAL_ERROR")
		return
	}
	write(w, 201, map[string]any{"nonce": nonce, "message": message, "expiresAt": expires,
		"chainId": in.ChainID, "walletAddress": in.Address})
}

func (h Handler) Verify(w http.ResponseWriter, r *http.Request) {
	in, userID, ok := h.input(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		reject(w, 500, "INTERNAL_ERROR")
		return
	}
	defer tx.Rollback(ctx)
	var message string
	var expires time.Time
	var consumed *time.Time
	err = tx.QueryRow(ctx, `
        SELECT message, expires_at, consumed_at FROM wallet_nonces
        WHERE nonce_hash = $1 AND user_id = $2 AND chain_id = $3 AND wallet_address = $4 FOR UPDATE
    `, digest(in.Nonce), userID, in.ChainID, in.Address).Scan(&message, &expires, &consumed)
	if errors.Is(err, pgx.ErrNoRows) {
		reject(w, 422, "SIGNATURE_INVALID")
		return
	}
	if err != nil {
		reject(w, 500, "INTERNAL_ERROR")
		return
	}
	now := time.Now().UTC()
	if consumed != nil {
		reject(w, 422, "NONCE_ALREADY_USED")
		return
	}
	if !now.Before(expires) {
		reject(w, 422, "NONCE_EXPIRED")
		return
	}
	signature, err := hex.DecodeString(strings.TrimPrefix(in.Signature, "0x"))
	if err != nil || len(signature) != 65 || (signature[64] != 27 && signature[64] != 28) {
		reject(w, 422, "SIGNATURE_INVALID")
		return
	}
	signature[64] -= 27
	publicKey, err := crypto.SigToPub(accounts.TextHash([]byte(message)), signature)
	if err != nil || crypto.PubkeyToAddress(*publicKey) != common.HexToAddress(in.Address) {
		reject(w, 422, "SIGNATURE_INVALID")
		return
	}
	hash := digest(in.Nonce)
	_, err = tx.Exec(ctx, `
        INSERT INTO wallet_bindings (binding_id, user_id, chain_id, wallet_address, nonce_hash, verified_at, created_at)
        VALUES ($1, $2, $3, $4, $5, $6, $6)`, uuid.New(), userID, in.ChainID, in.Address, hash, now)
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "23505" {
		reject(w, 409, "WALLET_ALREADY_BOUND")
		return
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE wallet_nonces SET consumed_at = $2 WHERE nonce_hash = $1`, hash, now)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		reject(w, 500, "INTERNAL_ERROR")
		return
	}
	write(w, 200, map[string]any{"walletBinding": map[string]any{
		"chainId": in.ChainID, "walletAddress": in.Address, "verifiedAt": now,
	}})
}
