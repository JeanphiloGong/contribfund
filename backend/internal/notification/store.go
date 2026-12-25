package notification

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type Message struct {
	EventKey, Category, Kind, Resource, Summary string
	ProjectID, BindingID                        *string
}

// Insert participates in the producer's transaction. A duplicate never reopens a message.
func Insert(ctx context.Context, tx pgx.Tx, userID string, m Message) error {
	// Serialize allocation of inbox IDs per recipient, including across retries.
	var locked string
	if err := tx.QueryRow(ctx, `SELECT user_id::text FROM users
        WHERE user_id=$1 FOR NO KEY UPDATE`, userID).Scan(&locked); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO notifications
        (user_id,event_key,category,kind,resource,summary,project_id,binding_id)
        SELECT $1,$2,$3,$4,$5,$6,$7::uuid,$8::uuid
        WHERE $8::uuid IS NULL OR EXISTS (
            SELECT 1 FROM wallet_bindings
            WHERE binding_id=$8 AND user_id=$1 AND revoked_at IS NULL
        )
        ON CONFLICT (user_id,event_key) DO NOTHING`,
		userID, m.EventKey, m.Category, m.Kind, m.Resource, m.Summary, m.ProjectID, m.BindingID)
	return err
}
