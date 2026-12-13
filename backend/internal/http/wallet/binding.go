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

const challengeTTL = 10 * time.Minute

type Handler struct {
	Pool   *pgxpool.Pool
	Origin string
}

type bindingRequest struct {
	ChainID   int64  `json:"chainId"`
	Address   string `json:"walletAddress"`
	Nonce     string `json:"nonce"`
	Signature string `json:"signature"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeWalletError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{
		"code": code, "message": code, "details": map[string]any{},
	}})
}

// A false result means the error response has already been written.
func (h Handler) readAndValidateBindingRequest(w http.ResponseWriter, r *http.Request) (bindingRequest, string, bool) {
	user, ok := identityhttp.AuthenticatedUserFromContext(r.Context())
	if !ok {
		writeWalletError(w, http.StatusUnauthorized, "AUTHENTICATION_REQUIRED")
		return bindingRequest{}, "", false
	}
	if h.Origin == "" || r.Header.Get("Origin") != h.Origin {
		writeWalletError(w, http.StatusForbidden, "ORIGIN_DENIED")
		return bindingRequest{}, "", false
	}
	var request bindingRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
		writeWalletError(w, http.StatusBadRequest, "INVALID_JSON")
		return bindingRequest{}, "", false
	}
	if request.ChainID != 44005 {
		writeWalletError(w, http.StatusUnprocessableEntity, "UNSUPPORTED_CHAIN")
		return bindingRequest{}, "", false
	}
	if !common.IsHexAddress(request.Address) || common.HexToAddress(request.Address) == (common.Address{}) {
		writeWalletError(w, http.StatusUnprocessableEntity, "INVALID_WALLET_ADDRESS")
		return bindingRequest{}, "", false
	}
	request.Address = common.HexToAddress(request.Address).Hex()
	return request, user.ID, true
}

func hashNonce(nonce string) string {
	sum := sha256.Sum256([]byte(nonce))
	return hex.EncodeToString(sum[:])
}

// IssueBindingChallenge stores the exact message the wallet must sign.
func (h Handler) IssueBindingChallenge(w http.ResponseWriter, r *http.Request) {
	request, userID, ok := h.readAndValidateBindingRequest(w, r)
	if !ok {
		return
	}
	var randomBytes [32]byte
	if _, err := rand.Read(randomBytes[:]); err != nil {
		writeWalletError(w, http.StatusInternalServerError, "INTERNAL_ERROR")
		return
	}
	nonce := hex.EncodeToString(randomBytes[:])
	expiresAt := time.Now().UTC().Add(challengeTTL).Truncate(time.Second)
	message := fmt.Sprintf("ContribFund wallet binding\nOrigin: %s\nUser: %s\nChain ID: %d\nWallet: %s\nNonce: %s\nExpires at: %s",
		h.Origin, userID, request.ChainID, request.Address, nonce, expiresAt.Format(time.RFC3339))
	_, err := h.Pool.Exec(r.Context(), `
		INSERT INTO wallet_nonces (nonce_hash, user_id, chain_id, wallet_address, message, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)`, hashNonce(nonce), userID, request.ChainID, request.Address, message, expiresAt)
	if err != nil {
		writeWalletError(w, http.StatusInternalServerError, "INTERNAL_ERROR")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"nonce": nonce, "message": message, "expiresAt": expiresAt,
		"chainId": request.ChainID, "walletAddress": request.Address,
	})
}

func verifyWalletSignature(message, encodedSignature string, address common.Address) bool {
	signature, err := hex.DecodeString(strings.TrimPrefix(encodedSignature, "0x"))
	if err != nil || len(signature) != crypto.SignatureLength {
		return false
	}
	// personal_sign uses 27/28; SigToPub expects the recovery ID as 0/1.
	if signature[64] != 27 && signature[64] != 28 {
		return false
	}
	signature[64] -= 27
	messageHash := accounts.TextHash([]byte(message))
	publicKey, err := crypto.SigToPub(messageHash, signature)
	return err == nil && crypto.PubkeyToAddress(*publicKey) == address
}

// VerifyAndBindWallet records the binding and consumes the challenge atomically.
func (h Handler) VerifyAndBindWallet(w http.ResponseWriter, r *http.Request) {
	request, userID, ok := h.readAndValidateBindingRequest(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		writeWalletError(w, http.StatusInternalServerError, "INTERNAL_ERROR")
		return
	}
	defer tx.Rollback(ctx)

	var message string
	var expiresAt time.Time
	var consumedAt *time.Time
	nonceHash := hashNonce(request.Nonce)
	err = tx.QueryRow(ctx, `
		SELECT message, expires_at, consumed_at FROM wallet_nonces
		WHERE nonce_hash = $1 AND user_id = $2 AND chain_id = $3 AND wallet_address = $4
		FOR UPDATE`, nonceHash, userID, request.ChainID, request.Address).Scan(&message, &expiresAt, &consumedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeWalletError(w, http.StatusUnprocessableEntity, "SIGNATURE_INVALID")
		return
	}
	if err != nil {
		writeWalletError(w, http.StatusInternalServerError, "INTERNAL_ERROR")
		return
	}
	// Check expiry after acquiring the lock, including time spent waiting for another verifier.
	now := time.Now().UTC()
	if consumedAt != nil {
		writeWalletError(w, http.StatusUnprocessableEntity, "NONCE_ALREADY_USED")
		return
	}
	if !now.Before(expiresAt) {
		writeWalletError(w, http.StatusUnprocessableEntity, "NONCE_EXPIRED")
		return
	}
	if !verifyWalletSignature(message, request.Signature, common.HexToAddress(request.Address)) {
		writeWalletError(w, http.StatusUnprocessableEntity, "SIGNATURE_INVALID")
		return
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO wallet_bindings (binding_id, user_id, chain_id, wallet_address, nonce_hash, verified_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $6)`, uuid.New(), userID, request.ChainID, request.Address, nonceHash, now)
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "23505" &&
		(conflict.ConstraintName == "wallet_bindings_active_user" || conflict.ConstraintName == "wallet_bindings_active_address") {
		writeWalletError(w, http.StatusConflict, "WALLET_ALREADY_BOUND")
		return
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE wallet_nonces SET consumed_at = $2 WHERE nonce_hash = $1`, nonceHash, now)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeWalletError(w, http.StatusInternalServerError, "INTERNAL_ERROR")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"walletBinding": map[string]any{
		"chainId": request.ChainID, "walletAddress": request.Address, "verifiedAt": now,
	}})
}
