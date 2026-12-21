package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/orbipin/orbipin/server/internal/opsmetrics"
)

const (
	MaxPrograms        = 10
	MaxTriggers        = 8
	MaxSchedules       = 5
	MinIntervalSeconds = 300
	MaxQueuedJobs      = 32
	MaxStateKeys       = 128
	MaxStateBytes      = 1 << 20
	MaxSurfaces        = 128
)

var (
	ErrProgramLimit  = fmt.Errorf("limit of %d programs per account reached", MaxPrograms)
	ErrTriggerLimit  = fmt.Errorf("a program can have at most %d triggers", MaxTriggers)
	ErrScheduleLimit = fmt.Errorf("an account can have at most %d interval or cron triggers", MaxSchedules)
	ErrIntervalLimit = fmt.Errorf("interval.everySeconds must be at least %d", MinIntervalSeconds)
	ErrStateKeys     = fmt.Errorf("program state is limited to %d keys. Delete unused keys before adding more", MaxStateKeys)
	ErrStateBytes    = errors.New("program state exceeds 1 MiB including keys and JSON values. Store a smaller result")
	ErrSurfaceLimit  = fmt.Errorf("account limit of %d surfaces reached. Publish with an existing key or update by ID", MaxSurfaces)
	ErrQueueFull     = fmt.Errorf("an account can have at most %d pending or running jobs", MaxQueuedJobs)
)

// Writers hold the account lock. Inspect the resulting trigger set rather than
// charging an update twice for rules it is about to replace.
func (tx *transaction) checkProgramLimits(id string, create bool) error {
	if tx.db.scope == "" {
		return nil
	}
	if create {
		var count int
		if err := tx.QueryRow("SELECT count(*) FROM programs WHERE workspace_id=?", tx.db.scope).Scan(&count); err != nil {
			return err
		}
		if count > MaxPrograms {
			opsmetrics.Local.Limit()
			return ErrProgramLimit
		}
	}
	var triggers, scheduled, tooFast int
	err := tx.QueryRow(`SELECT
        count(*) FILTER (WHERE program_id=?),
        count(*) FILTER (WHERE kind IN ('interval','cron')),
        count(*) FILTER (WHERE program_id=? AND kind='interval' AND coalesce((config->>'everySeconds')::bigint,0) < ?)
        FROM triggers WHERE workspace_id=?`, id, id, MinIntervalSeconds, tx.db.scope).Scan(&triggers, &scheduled, &tooFast)
	switch {
	case err != nil:
		return err
	case triggers > MaxTriggers:
		opsmetrics.Local.Limit()
		return ErrTriggerLimit
	case tooFast != 0:
		opsmetrics.Local.Limit()
		return ErrIntervalLimit
	case scheduled > MaxSchedules:
		opsmetrics.Local.Limit()
		return ErrScheduleLimit
	}
	return nil
}

// At capacity a retried button press still receives its original job ID.
func (tx *transaction) queueCapacity(key string) (string, error) {
	if tx.db.scope == "" {
		return "", nil
	}
	var count int
	err := tx.QueryRow("SELECT count(*) FROM jobs WHERE workspace_id=? AND status IN ('pending','running')", tx.db.scope).Scan(&count)
	if err != nil || count < MaxQueuedJobs {
		return "", err
	}
	var existing string
	err = tx.QueryRow("SELECT id FROM jobs WHERE workspace_id=? AND idempotency_key=?", tx.db.scope, key).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		opsmetrics.Local.Limit()
		return "", ErrQueueFull
	}
	return existing, err
}

// Check the final state, irrespective of map iteration order. Fetch only the
// lengths of old values. An oversized batch must not generate database writes
// just to discover that it needs to be rolled back.
func (tx *transaction) checkStateBudget(programID string, changes StateChanges) error {
	if tx.db.scope == "" || len(changes) == 0 {
		return nil
	}
	rows, err := tx.Query("SELECT key,octet_length(value) FROM program_state WHERE program_id=?", programID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var keys, size, oldKeys, oldSize int
	for rows.Next() {
		var key string
		var n int
		if err := rows.Scan(&key, &n); err != nil {
			return err
		}
		oldKeys++
		oldSize += len(key) + n
		if _, changed := changes[key]; !changed {
			keys++
			size += len(key) + n
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for key, raw := range changes {
		if raw != nil {
			keys++
			size += len(key) + len(raw)
		}
	}
	// Allow a legacy program above the limit to shrink in multiple steps.
	if keys > MaxStateKeys && keys >= oldKeys {
		opsmetrics.Local.Limit()
		return ErrStateKeys
	}
	if size > MaxStateBytes && size >= oldSize {
		opsmetrics.Local.Limit()
		return ErrStateBytes
	}
	return nil
}

// Ended surfaces occupy storage too. Never evict user data or charge an
// existing-key update as a new surface. The account lock guards this count.
func (tx *transaction) checkSurfaceBudget(changes []SurfaceChange) error {
	if tx.db.scope == "" {
		return nil
	}
	inserts := 0
	for _, change := range changes {
		if change.PreviousVersion == 0 {
			inserts++
		}
	}
	return tx.checkAdditionalSurfaces(inserts)
}

func (tx *transaction) checkAdditionalSurfaces(inserts int) error {
	if tx.db.scope == "" || inserts == 0 {
		return nil
	}
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM surfaces WHERE workspace_id=? AND status!='retiring'", tx.db.scope).Scan(&count); err != nil {
		return err
	}
	if count+inserts > MaxSurfaces {
		opsmetrics.Local.Limit()
		return ErrSurfaceLimit
	}
	return nil
}
