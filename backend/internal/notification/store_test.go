package notification

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDelivery(t *testing.T) {
	ctx := t.Context()
	dsn := os.Getenv("NOTIFICATION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("use a disposable notification test database")
	}
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	alice, bob := uuid.NewString(), uuid.NewString()
	for _, id := range []string{alice, bob} {
		if _, err := db.Exec(ctx, `INSERT INTO users(user_id,gitea_user_id,gitea_login,created_at,updated_at)
            VALUES($1,hashtextextended($1::uuid::text,0),'lab',now(),now())`, id); err != nil {
			t.Fatal(err)
		}
		defer db.Exec(ctx, "DELETE FROM users WHERE user_id=$1", id)
		defer db.Exec(ctx, "DELETE FROM notifications WHERE user_id=$1", id)
	}
	send := func(id, key string, commit bool, binding *string) error {
		tx, err := db.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if err = Insert(ctx, tx, id, Message{BindingID: binding, EventKey: key, Category: "system", Kind: "wallet_review", Resource: "settings", Summary: "核对钱包"}); err != nil {
			return err
		}
		if commit {
			return tx.Commit(ctx)
		}
		return nil
	}
	results := make(chan error, 4)
	for _, id := range []string{alice, bob, alice, bob} {
		go func() { results <- send(id, "wallet:1", true, nil) }()
	}
	for range 4 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if err := send(alice, "wallet:2", false, nil); err != nil {
		t.Fatal(err)
	}
	var a, b int
	if err := db.QueryRow(ctx, `SELECT count(*) FILTER(WHERE user_id=$1),
        count(*) FILTER(WHERE user_id=$2) FROM inbox`, alice, bob).Scan(&a, &b); err != nil || a != 1 || b != 1 {
		t.Fatalf("alice=%d bob=%d err=%v", a, b, err)
	}
	if _, err := db.Exec(ctx, "UPDATE notifications SET read_at=now() WHERE user_id=$1", alice); err != nil {
		t.Fatal(err)
	}
	if err := send(alice, "wallet:1", true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "UPDATE notifications SET invalidated_at=now() WHERE user_id=$1", bob); err != nil {
		t.Fatal(err)
	}
	var unread int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM inbox WHERE user_id IN ($1,$2)
        AND read_at IS NULL`, alice, bob).Scan(&unread); err != nil || unread != 0 {
		t.Fatalf("unread=%d %v", unread, err)
	}

	binding := uuid.NewString()
	_, err = db.Exec(ctx, `INSERT INTO wallet_bindings
        (binding_id,user_id,chain_id,wallet_address,nonce_hash,verified_at,created_at)
        VALUES ($1,$2,44005,'0x'||md5($1::uuid::text)||'00000000',repeat('a',64),now(),now())`, binding, alice)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Exec(ctx, "DELETE FROM wallet_bindings WHERE binding_id=$1", binding)
	defer db.Exec(ctx, "DELETE FROM notifications WHERE binding_id=$1", binding)
	for _, user := range []string{alice, bob} {
		if err := send(user, "bound", true, &binding); err != nil {
			t.Fatal(err)
		}
	}
	var recipient string
	if err := db.QueryRow(ctx, "SELECT user_id::text FROM inbox WHERE binding_id=$1", binding).Scan(&recipient); err != nil || recipient != alice {
		t.Fatalf("binding recipient=%s err=%v", recipient, err)
	}
	if _, err := db.Exec(ctx, "UPDATE wallet_bindings SET revoked_at=now() WHERE binding_id=$1", binding); err != nil {
		t.Fatal(err)
	}
	if err := send(alice, "revoked", true, &binding); err != nil {
		t.Fatal(err)
	}
	var saved, visible int
	err = db.QueryRow(ctx, `SELECT count(*),(SELECT count(*) FROM inbox WHERE binding_id=$1)
        FROM notifications WHERE binding_id=$1`, binding).Scan(&saved, &visible)
	if err != nil || saved != 1 || visible != 0 {
		t.Fatalf("saved=%d visible=%d err=%v", saved, visible, err)
	}
}
