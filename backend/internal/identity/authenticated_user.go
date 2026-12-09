package identity

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrSessionUnavailable = errors.New("session unavailable")

const aevumTestnetChainID int64 = 44005

type ActiveWalletBinding struct {
	ChainID       int64
	WalletAddress string
	VerifiedAt    time.Time
}

type AuthenticatedUser struct {
	User
	DisplayName         *string
	AvatarURL           *string
	ActiveWalletBinding *ActiveWalletBinding
}

func (s *Store) LoadAuthenticatedUser(ctx context.Context, token string, now time.Time) (AuthenticatedUser, error) {
	var user AuthenticatedUser
	var chainID *int64
	var address *string
	var verifiedAt *time.Time

	err := s.pool.QueryRow(ctx, `
        WITH active_session AS (
            UPDATE sessions
            SET last_seen_at = GREATEST(last_seen_at, $2)
            WHERE session_id_hash = $1 AND expires_at > $2
            RETURNING user_id
        )
        SELECT u.user_id::text, u.gitea_user_id::text, u.gitea_login,
               u.display_name, u.avatar_url, wb.chain_id, wb.wallet_address, wb.verified_at
        FROM active_session AS s
        JOIN users AS u ON u.user_id = s.user_id
        LEFT JOIN wallet_bindings AS wb
          ON wb.user_id = u.user_id AND wb.chain_id = $3 AND wb.revoked_at IS NULL
    `, hashSessionToken(token), now, aevumTestnetChainID).Scan(
		&user.ID, &user.GiteaUserID, &user.GiteaLogin, &user.DisplayName, &user.AvatarURL,
		&chainID, &address, &verifiedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AuthenticatedUser{}, ErrSessionUnavailable
	}
	if err != nil {
		return AuthenticatedUser{}, err
	}
	if chainID != nil {
		user.ActiveWalletBinding = &ActiveWalletBinding{
			ChainID:       *chainID,
			WalletAddress: *address,
			VerifiedAt:    *verifiedAt,
		}
	}
	return user, nil
}
