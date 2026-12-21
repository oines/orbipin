package store

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"
)

// Rotate through accounts in bounded batches. Maintenance uses ordinary tenant
// transactions so cleanup never needs a role capable of bypassing row security.
type retentionCursor struct {
	mu    sync.Mutex
	after string
}

func (p *Postgres) Prune(ctx context.Context, beforeMs int64) error {
	c := &p.retention
	if !c.mu.TryLock() {
		return nil
	}
	defer c.mu.Unlock()
	const batch = 32
	rows, err := p.pool.QueryContext(ctx, "SELECT workspace_id FROM accounts WHERE workspace_id > $1 ORDER BY workspace_id LIMIT $2", c.after, batch)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var firstErr error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := p.scoped(id).pruneHistory(ctx, beforeMs)
		if err != nil && !errors.Is(err, sql.ErrNoRows) && firstErr == nil {
			firstErr = err
		}
		c.after = id
	}
	if len(ids) < batch {
		c.after = ""
	}
	return firstErr
}

const (
	actionRetention = 30 * 24 * time.Hour
	maxHistoryRows  = 2000
)

// Retain actionable deduplication keys, ongoing leases and uncertain writes.
// A live activity may start once per cycle, and an existing widget may need a
// final invalidation even when its presentation is no longer requested.
const pruneJobs = `DELETE FROM jobs WHERE id IN (
        SELECT j.id FROM jobs j WHERE j.workspace_id=current_setting('orbipin.workspace') AND j.updated_at < $1 AND j.status IN ('done','failed','skipped')
        AND NOT EXISTS (SELECT 1 FROM job_external_writes WHERE job_id=j.id)
        AND (j.kind!='action' OR j.updated_at < $2)
        ORDER BY j.updated_at LIMIT 256)`

// Trim noisy tenants too. Bounded deletes avoid long transactions and preserve
// the most recent events when a script produces a burst between sweeps.
var pruneLogs = []string{
	`DELETE FROM events WHERE id IN (
        SELECT id FROM events WHERE created_at < $1 OR (created_at,id) <= (
            SELECT created_at,id FROM events ORDER BY created_at DESC,id DESC OFFSET $2 LIMIT 1)
        ORDER BY created_at,id LIMIT 4096)`,
	`DELETE FROM delivery_logs WHERE id IN (
        SELECT l.id FROM delivery_logs l WHERE (l.created_at < $1 OR (l.created_at,l.id) <= (
            SELECT created_at,id FROM delivery_logs ORDER BY created_at DESC,id DESC OFFSET $2 LIMIT 1))
        AND NOT (l.status='sent'
            AND EXISTS (SELECT 1 FROM devices WHERE id=l.device_id AND revoked_at IS NULL)
            AND (
                (l.kind='liveactivity_start' AND EXISTS (
                    SELECT 1 FROM surfaces WHERE id=l.surface_id AND cycle=l.cycle AND status='active'))
                OR (l.kind='widget_push' AND NOT EXISTS (
                    SELECT 1 FROM delivery_logs newer WHERE newer.device_id=l.device_id AND newer.surface_id=l.surface_id
                    AND newer.kind='widget_push' AND newer.status='sent'
                    AND (newer.created_at,newer.id)>(l.created_at,l.id)))
            ))
        ORDER BY l.created_at,l.id LIMIT 2048)`,
}

func (s *Store) pruneHistory(ctx context.Context, beforeMs int64) error {
	tx, err := s.db.beginContext(ctx, true)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, pruneJobs, beforeMs, time.Now().Add(-actionRetention).UnixMilli()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM notification_outbox WHERE created_at <= $1", time.Now().Add(-notificationWindow).UnixMilli()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM request_work WHERE created_at <= $1 AND due IS NULL", time.Now().Add(-requestRetention).UnixMilli()); err != nil {
		return err
	}
	cutoff := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -30).UnixMilli()
	if _, err = tx.ExecContext(ctx, "DELETE FROM ops_usage WHERE day_ms < $1", cutoff); err != nil {
		return err
	}
	day := time.Now().UnixMilli() / 86400000
	if _, err = tx.ExecContext(ctx, "DELETE FROM product_days WHERE day_no < $1", day-62); err != nil {
		return err
	}
	for _, stmt := range pruneLogs {
		if _, err = tx.ExecContext(ctx, stmt, beforeMs, maxHistoryRows); err != nil {
			return err
		}
	}
	return tx.Commit()
}
