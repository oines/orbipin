package store

import (
	"context"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
)

// Count committed visible updates and actual queued routes, not merely the
// presence of a job. Duplicate or skipped notifications have no live route.
func (tx *transaction) observeOutput(job model.Job, changes []SurfaceChange) error {
	output := false
	for _, c := range changes {
		if c.Surface.Status == "active" && !c.Surface.Removed {
			output = true
			break
		}
	}
	if !output {
		if err := tx.QueryRow("SELECT EXISTS(SELECT FROM notification_outbox WHERE job_id=? AND device_id IS NOT NULL AND due IS NOT NULL)", job.ID).Scan(&output); err != nil {
			return err
		}
	}
	if !output {
		return nil
	}
	_, err := tx.Exec(`SELECT orbipin_measure('output',t),
        CASE WHEN creation_path IN ('agent','example') THEN orbipin_measure(creation_path||'_output',t) END,
        CASE WHEN creation_path<>'example' AND ? THEN orbipin_measure('automated',t) END
        FROM programs CROSS JOIN (SELECT ?::bigint AS t) tick WHERE id=?`,
		job.Kind == "trigger" || job.Kind == "webhook", model.NowMs(), job.ProgramID)
	return err
}

// Outcomes known only at the API boundary are best effort, after the business
// transaction. No client-controlled dimensions or messages enter the counter.
func (s *Store) ObserveRequest(kind string) {
	switch kind {
	case "manual_run", "limit_hit", "agent_create_failed", "example_failed", "edit":
	default:
		return
	}
	if !s.hosted {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	tx, err := s.db.beginContext(ctx, true)
	if err != nil {
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT orbipin_measure($1,$2)", kind, model.NowMs()); err == nil {
		_ = tx.Commit()
	}
}
