package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/orbipin/orbipin/server/internal/opsmetrics"
)

func TestOpsTenantIsolationReportingAndPruning(t *testing.T) {
	p := migrationDatabase(t)
	ctx := t.Context()
	mustPG(t, p.migrate(ctx))
	a, sub := account(t, p)
	b, _ := account(t, p)
	var c opsmetrics.Collector
	c.Script(a.WorkspaceID(), 50*time.Millisecond, opsmetrics.Success, opsmetrics.Fetch{Attempts: 3, ResponseBytes: 10})
	c.Script(b.WorkspaceID(), time.Second, opsmetrics.Timeout, opsmetrics.Fetch{})
	c.HTTP(429, 25*time.Millisecond)
	sample, users := c.Drain()
	sample.ElapsedMS = 60000
	start := time.Now().UTC().Truncate(24 * time.Hour)
	for _, when := range []time.Time{start.Add(-32 * 24 * time.Hour), start.Add(-4 * 24 * time.Hour), start.Add(-time.Minute), start} {
		mustPG(t, p.saveOps(ctx, when, sample, users))
	}
	var count int
	mustPG(t, p.pool.QueryRow("SELECT count(*) FROM ops_usage").Scan(&count))
	if count != 0 {
		t.Fatal("unscoped tenant data exposed")
	}
	mustPG(t, p.pool.QueryRow("SELECT count(*) FROM ops_samples").Scan(&count))
	if count != 2 {
		t.Fatal("expired service samples")
	}
	mustPG(t, a.pruneHistory(ctx, start.Add(-72*time.Hour).UnixMilli()))
	mustPG(t, a.db.QueryRow("SELECT sum(fetch_response_bytes) FROM ops_usage").Scan(&count))
	if count != 30 {
		t.Fatalf("tenant daily usage retained incorrectly: %d", count)
	}
	mustPG(t, b.db.QueryRow("SELECT sum(script_total_ms) FROM ops_usage").Scan(&count))
	if count != 4000 {
		t.Fatal("wrong tenant totals")
	}
	mustPG(t, p.DeleteAccount(ctx, a.WorkspaceID(), sub))
	mustPG(t, p.saveOps(ctx, start.Add(time.Minute), sample, users)) // must ignore deleted account
	mustPG(t, b.db.QueryRow("SELECT script_attempts FROM ops_usage WHERE day_ms=?", start.UnixMilli()).Scan(&count))
	if count != 2 {
		t.Fatal("counters overwritten")
	}

	cfg, err := pgx.ParseConfig(os.Getenv("ORBIPIN_TEST_POSTGRES"))
	mustPG(t, err)
	var schema string
	mustPG(t, p.pool.QueryRow("SHOW search_path").Scan(&schema))
	cfg.RuntimeParams["search_path"] = schema
	conn, err := pgx.ConnectConfig(ctx, cfg)
	mustPG(t, err)
	defer conn.Close(ctx)
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	mustPG(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, "SELECT set_config('orbipin.workspace',$1,true)", a.WorkspaceID())
	mustPG(t, err)
	mustPG(t, tx.QueryRow(ctx, "SELECT count(*) FROM ops_usage").Scan(&count))
	if count != 0 {
		t.Fatal("usage retained after deletion")
	}
	v, err := readOps(ctx, tx, start.Add(-24*time.Hour), start)
	mustPG(t, err)
	if v["http_requests"] != 1 || v["http_429"] != 1 || v["http_p95_ms"] != 25 || v["script_attempts"] != 2 || v["db_bytes"] <= 0 || v["sample_seconds"] != 60 {
		t.Fatalf("snapshot mismatch: %v", v)
	}
}

func TestOpsFlushOnShutdown(t *testing.T) {
	p := migrationDatabase(t)
	mustPG(t, p.migrate(t.Context()))
	a, _ := account(t, p)
	opsmetrics.Local.Drain()
	opsmetrics.Local.Script(a.WorkspaceID(), time.Second, opsmetrics.WorkerExit, opsmetrics.Fetch{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p.RunOpsMetrics(ctx)
	var n int
	mustPG(t, p.pool.QueryRow("SELECT sum((sample->>'Exits')::int) FROM ops_samples").Scan(&n))
	if n != 1 {
		t.Fatal("lost final supervisor failure")
	}
	mustPG(t, a.db.QueryRow("SELECT sum(script_total_ms) FROM ops_usage").Scan(&n))
	if n != 1000 {
		t.Fatal("lost final usage")
	}
}
