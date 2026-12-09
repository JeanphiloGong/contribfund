package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

type Session struct {
	Token     string
	Hash      string
	UserID    string
	ExpiresAt time.Time
}

func NewSession(userID string, now time.Time, ttl time.Duration) (Session, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Session{}, err
	}
	token := hex.EncodeToString(raw)
	return Session{
		Token:     token,
		Hash:      hashSessionToken(token),
		UserID:    userID,
		ExpiresAt: now.Add(ttl),
	}, nil
}

func hashSessionToken(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}
