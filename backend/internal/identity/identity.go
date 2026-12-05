package identity

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

var (
	ErrInvalidState  = errors.New("invalid oauth state")
	ErrStateMismatch = errors.New("oauth state does not match")
	ErrStateExpired  = errors.New("oauth state expired")
	ErrStateConsumed = errors.New("oauth state already consumed")
	ErrInvalidUser   = errors.New("invalid user")
)

type OAuthState struct {
	Hash       string
	ReturnTo   string
	ExpiresAt  time.Time
	ConsumedAt *time.Time
}

func NewOAuthState(rawState, returnTo string, now time.Time, ttl time.Duration) (OAuthState, error) {
	if strings.TrimSpace(rawState) == "" || returnTo == "" || !strings.HasPrefix(returnTo, "/") || strings.HasPrefix(returnTo, "//") || ttl <= 0 {
		return OAuthState{}, ErrInvalidState
	}

	digest := sha256.Sum256([]byte(rawState))
	return OAuthState{
		Hash:      hex.EncodeToString(digest[:]),
		ReturnTo:  returnTo,
		ExpiresAt: now.Add(ttl),
	}, nil
}

func (s OAuthState) Consume(rawState string, now time.Time) (OAuthState, error) {
	digest := sha256.Sum256([]byte(rawState))
	if s.Hash != hex.EncodeToString(digest[:]) {
		return OAuthState{}, ErrStateMismatch
	}
	if s.ConsumedAt != nil {
		return OAuthState{}, ErrStateConsumed
	}
	if !now.Before(s.ExpiresAt) {
		return OAuthState{}, ErrStateExpired
	}

	consumedAt := now
	s.ConsumedAt = &consumedAt
	return s, nil
}

type User struct {
	ID          string
	GiteaUserID string
	GiteaLogin  string
}

func NewUser(id, giteaUserID, login string) (User, error) {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(giteaUserID) == "" || strings.TrimSpace(login) == "" {
		return User{}, ErrInvalidUser
	}
	return User{ID: id, GiteaUserID: giteaUserID, GiteaLogin: login}, nil
}

func (u User) WithLogin(login string) (User, error) {
	if strings.TrimSpace(login) == "" {
		return User{}, ErrInvalidUser
	}
	u.GiteaLogin = login
	return u, nil
}
