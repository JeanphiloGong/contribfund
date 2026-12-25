package indexer

import (
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCheckpointRecovery(t *testing.T) {
	ctx := t.Context()
	dsn := os.Getenv("INDEXER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set INDEXER_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "indexer_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	migration, err := os.ReadFile("../../migrations/000015_chain_events.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(migration))
	check := func(blocks, events, cursors, height int) {
		t.Helper()
		var b, e, c, h int
		if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM chain_blocks),(SELECT count(*) FROM chain_events),
    count(*),coalesce(max(block_number),0) FROM chain_event_cursors`).Scan(&b, &e, &c, &h); err != nil {
			t.Fatal(err)
		}
		if b != blocks || e != events || c != cursors || h != height {
			t.Fatalf("blocks=%d events=%d cursors=%d height=%d", b, e, c, h)
		}
	}

	// Fail at the last statement, after logs were inserted.
	w := Worker{Pool: pool, RPC: example(project).client(t)}
	exec("ALTER TABLE chain_event_cursors ADD CONSTRAINT interrupt CHECK(false)")
	if err := w.advance(ctx, project); err == nil || !strings.Contains(err.Error(), "interrupt") {
		t.Fatalf("expected forced rollback, got %v", err)
	}
	check(0, 0, 0, 0)
	exec("ALTER TABLE chain_event_cursors DROP CONSTRAINT interrupt")

	// Commit the first block, then restart two workers to finish the range.
	first := example(project)
	first.final = 10
	if err := (Worker{Pool: pool, RPC: first.client(t)}).advance(ctx, project); err != nil {
		t.Fatal(err)
	}
	check(1, 1, 1, 10)
	broken := example(project)
	broken.headers[11].ParentHash = common.Hash{}
	broken.final = 11
	broken.entries[0].BlockHash = broken.headers[11].Hash()
	if err := (Worker{Pool: pool, RPC: broken.client(t)}).advance(ctx, project); err == nil {
		t.Fatal("skipped broken parent")
	}
	check(1, 1, 1, 10)
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- w.advance(ctx, project) }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	check(3, 2, 1, 12)
	if err := w.advance(ctx, project); err != nil {
		t.Fatal(err)
	}
	check(3, 2, 1, 12)

	// Replaying the range must not duplicate logs.
	exec("DELETE FROM chain_event_cursors")
	if err := w.advance(ctx, project); err != nil {
		t.Fatal(err)
	}
	check(3, 2, 1, 12)
	later := source{common.HexToAddress("0x12"), common.HexToHash("0x31")}
	// A different deployment must not write against conflicting shared history.
	split := example(later)
	split.headers[12].Time++
	if err := (Worker{Pool: pool, RPC: split.client(t)}).advance(ctx, later); err == nil {
		t.Fatal("accepted different finalized hashes for the same height")
	}
	check(3, 2, 1, 12)
	late := example(later)
	late.entries[0].TxHash = common.HexToHash("0x32")
	if err := (Worker{Pool: pool, RPC: late.client(t)}).advance(ctx, later); err != nil {
		t.Fatal(err)
	}
	check(3, 4, 2, 12)
	changed := example(project)
	changed.headers[12].Time++
	if err := (Worker{Pool: pool, RPC: changed.client(t)}).advance(ctx, project); err == nil {
		t.Fatal("ignored changed cursor block")
	}
	check(3, 4, 2, 12)
}
