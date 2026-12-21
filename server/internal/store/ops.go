package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/orbipin/orbipin/server/internal/opsmetrics"
)

// RunOpsMetrics flushes at UTC minute boundaries, including the partial minute
// at shutdown. Failed samples are gaps, not zeros; missing coverage is visible
// in sample_seconds. This goroutine is the only writer and never holds the
// collector lock while reading /proc or writing to PostgreSQL.
func (p *Postgres) RunOpsMetrics(ctx context.Context) {
	start, prev := time.Now().UTC(), opsmetrics.ReadHost()
	for {
		timer := time.NewTimer(time.Until(start.Truncate(time.Minute).Add(time.Minute)))
		stopping := false
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			stopping = true
		}
		end := time.Now().UTC()
		sample, users := opsmetrics.Local.Drain()
		curr := opsmetrics.ReadHost()
		sample.Host = curr.Since(prev)
		sample.ElapsedMS = max(end.UnixMilli()-start.UnixMilli(), 0)
		writeCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		err := p.saveOps(writeCtx, start, sample, users)
		cancel()
		if err != nil {
			log.Print("operational metrics sample unavailable")
		}
		start, prev = end, curr
		if stopping {
			return
		}
	}
}

func (p *Postgres) saveOps(ctx context.Context, start time.Time, s opsmetrics.Sample, users map[string]opsmetrics.Usage) error {
	tx, err := p.pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var size int64
	if err := tx.QueryRowContext(ctx, "SELECT pg_database_size(current_database())").Scan(&size); err != nil {
		return err
	}
	s.Host.Database = &size
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO ops_samples(started_at,sample) VALUES ($1,$2)", start, string(data)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM ops_samples WHERE started_at < $1", start.Add(-72*time.Hour)); err != nil {
		return err
	}

	day := start.UTC().Truncate(24 * time.Hour).UnixMilli()
	for id, usage := range users {
		// The FK and FOR KEY SHARE prevent a deletion racing the insert.
		// No business tables are changed. An already-deleted tenant is skipped.
		var scope string
		err := tx.QueryRowContext(ctx, `SELECT set_config('orbipin.workspace', workspace_id, true)
				FROM accounts WHERE workspace_id=$1 FOR KEY SHARE`, id).Scan(&scope)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ops_usage(day_ms, script_attempts, script_total_ms, fetch_attempts, fetch_response_bytes)
				VALUES($1,$2,$3,$4,$5)
				ON CONFLICT (workspace_id, day_ms) DO UPDATE SET
				script_attempts=ops_usage.script_attempts+excluded.script_attempts,
				script_total_ms=ops_usage.script_total_ms+excluded.script_total_ms,
				fetch_attempts=ops_usage.fetch_attempts+excluded.fetch_attempts,
				fetch_response_bytes=ops_usage.fetch_response_bytes+excluded.fetch_response_bytes`,
			day, usage.Attempts, usage.ScriptMS, usage.Fetches, usage.ResponseBytes); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// readOps runs within ReadStats' existing read-only repeatable-read transaction.
// Only the per-process aggregates are public to this reporting role without RLS.
func readOps(ctx context.Context, tx pgx.Tx, from, until time.Time) (map[string]int64, error) {
	rows, err := tx.Query(ctx, `SELECT sample FROM ops_samples
		WHERE started_at >= $1 AND started_at < $2 ORDER BY started_at`, from, until)
	if err != nil {
		return nil, errors.New("cannot load operational samples")
	}
	defer rows.Close()
	var report opsmetrics.Report
	for rows.Next() {
		var sample opsmetrics.Sample
		if err := rows.Scan(&sample); err != nil {
			return nil, errors.New("cannot decode operational sample")
		}
		report.Add(sample)
	}
	if rows.Err() != nil {
		return nil, errors.New("incomplete operational samples")
	}
	return report.Values(), nil
}
