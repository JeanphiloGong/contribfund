package identity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrStateUnavailable = errors.New("oauth state unavailable")

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) SaveOAuthState(ctx context.Context, state OAuthState, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO oauth_states (state_hash, return_to, expires_at, created_at)
		VALUES ($1, $2, $3, $4)
	`, state.Hash, state.ReturnTo, state.ExpiresAt, now)
	return err
}

func (s *Store) CompleteOAuthCallback(ctx context.Context, rawState string, profile GiteaProfile, now time.Time, sessionTTL time.Duration) (OAuthState, User, Session, error) {
	digest := sha256.Sum256([]byte(rawState))
	stateHash := hex.EncodeToString(digest[:])

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return OAuthState{}, User{}, Session{}, err
	}
	defer tx.Rollback(ctx)

	var state OAuthState
	var consumedAt *time.Time
	err = tx.QueryRow(ctx, `
		UPDATE oauth_states
		SET consumed_at = $1
		WHERE state_hash = $2
		  AND consumed_at IS NULL
		  AND expires_at > $1
		RETURNING state_hash, return_to, expires_at, consumed_at
	`, now, stateHash).Scan(&state.Hash, &state.ReturnTo, &state.ExpiresAt, &consumedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return OAuthState{}, User{}, Session{}, ErrStateUnavailable
	}
	if err != nil {
		return OAuthState{}, User{}, Session{}, err
	}
	state.ConsumedAt = consumedAt

	var user User
	err = tx.QueryRow(ctx, `
		INSERT INTO users (
			user_id, gitea_user_id, gitea_login, display_name, avatar_url, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $6)
		ON CONFLICT (gitea_user_id)
		DO UPDATE SET
			gitea_login = EXCLUDED.gitea_login,
			display_name = EXCLUDED.display_name,
			avatar_url = EXCLUDED.avatar_url,
			updated_at = EXCLUDED.updated_at
		RETURNING user_id::text, gitea_user_id::text, gitea_login
	`, uuid.New(), profile.ID, profile.Login, profile.FullName, profile.AvatarURL, now).Scan(
		&user.ID,
		&user.GiteaUserID,
		&user.GiteaLogin,
	)
	if err != nil {
		return OAuthState{}, User{}, Session{}, err
	}

	session, err := NewSession(user.ID, now, sessionTTL)
	if err != nil {
		return OAuthState{}, User{}, Session{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO sessions (session_id_hash, user_id, expires_at, last_seen_at, created_at)
		VALUES ($1, $2, $3, $4, $4)
	`, session.Hash, user.ID, session.ExpiresAt, now); err != nil {
		return OAuthState{}, User{}, Session{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return OAuthState{}, User{}, Session{}, err
	}
	return state, user, session, nil
}
