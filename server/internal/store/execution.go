package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
)

var (
	ErrAttemptSuperseded    = errors.New("job no longer belongs to this attempt")
	ErrProgramDisabled      = errors.New("program disabled")
	ErrProgramChanged       = errors.New("program version changed during execution")
	ErrExternalWritePending = errors.New("previous attempt may have sent an external write")
)

type ExecutionProgram struct {
	VersionID   string
	Source      string
	Permissions model.Permissions
}

// Resolve the version at execution time. If a worker disappeared after an
// outbound write was authorized, its replacement must not replay that request.
func (s *Store) LoadExecution(job model.Job) (ExecutionProgram, error) {
	var def ExecutionProgram
	var enabled, external, triggerActive bool
	var perms string
	err := s.db.QueryRow(`SELECT v.id, v.source, v.permissions, p.enabled,
		EXISTS (SELECT 1 FROM job_external_writes WHERE job_id = j.id),
		EXISTS (SELECT 1 FROM triggers WHERE id=j.trigger_id AND program_id=p.id AND enabled=1 AND kind='action')
		FROM jobs j JOIN programs p ON j.program_id = p.id
		JOIN program_versions v ON v.program_id = p.id
		WHERE j.id = ? AND j.program_id = ? AND j.attempts = ? AND j.status = 'running'
		ORDER BY v.version DESC LIMIT 1`, job.ID, job.ProgramID, job.Attempts).
		Scan(&def.VersionID, &def.Source, &perms, &enabled, &external, &triggerActive)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return def, ErrAttemptSuperseded
	case err != nil:
		return def, err
	case strings.HasPrefix(job.IdempotencyKey, exampleRun) && !strings.HasPrefix(job.IdempotencyKey, exampleRun+def.VersionID+":"):
		// Unlike arbitrary manual runs, an installation only requested the
		// catalog version. An intervening edit must not run replacement code.
		return def, ErrExampleChanged
	case job.Kind == "request" && !strings.HasPrefix(job.IdempotencyKey, requestCallbackPrefix+def.VersionID+":"):
		return def, ErrProgramChanged
	case external:
		return def, ErrExternalWritePending
	case !enabled:
		return def, ErrProgramDisabled
	case job.Kind == "action" && strings.HasPrefix(job.IdempotencyKey, surfaceActionPrefix) &&
		(job.ActionVersionID != def.VersionID || !triggerActive):
		// Also skip legacy, unversioned queue entries. A tap may never run a
		// replacement script, even on a retry after the old worker exited.
		return def, ErrProgramChanged
	}
	return def, json.Unmarshal([]byte(perms), &def.Permissions)
}

// attempts is the fencing token for a lease. A paused or replaced program must
// not commit stale state or start a new external write.
func checkAttempt(tx *transaction, job model.Job, versionID string) error {
	var current string
	var enabled bool
	err := tx.QueryRow(`SELECT p.enabled, v.id FROM jobs j JOIN programs p ON j.program_id = p.id
		JOIN program_versions v ON v.program_id = p.id
		WHERE j.id = ? AND j.program_id = ? AND j.attempts = ? AND j.status = 'running'
		ORDER BY v.version DESC LIMIT 1`, job.ID, job.ProgramID, job.Attempts).Scan(&enabled, &current)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrAttemptSuperseded
	case err != nil:
		return err
	case !enabled:
		return ErrProgramDisabled
	case versionID != current:
		return ErrProgramChanged
	}
	return nil
}

// Record the uncertainty before sending the request. A crash between this
// commit and the HTTP response is handled conservatively by LoadExecution.
func (s *Store) BeginExternalWrite(job model.Job, versionID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := checkAttempt(tx, job, versionID); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO job_external_writes(job_id) VALUES(?) ON CONFLICT DO NOTHING", job.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// CommitExecution atomically publishes the local result of one successful run.
// No JavaScript, HTTP, APNs or event subscribers run while this transaction is open.
func (s *Store) CommitExecution(job model.Job, versionID string, state StateChanges, surfaces []SurfaceChange, notifications ...model.Notification) error {
	return s.CommitExecutionWithRequests(job, versionID, state, surfaces, nil, notifications...)
}

func (s *Store) CommitExecutionWithRequests(job model.Job, versionID string, state StateChanges, surfaces []SurfaceChange, requests []model.RequestInput, notifications ...model.Notification) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := checkAttempt(tx, job, versionID); err != nil {
		return err
	}
	if err := applyState(tx, job.ProgramID, state); err != nil {
		return err
	}
	for _, change := range surfaces {
		sf := change.Surface
		if sf.ProgramID == nil || *sf.ProgramID != job.ProgramID || sf.Script != "" || sf.LegacyWidget || len(sf.Data) != 0 {
			return ErrSurfaceNotFound
		}
	}
	if err := ApplySurfaces(tx, surfaces); err != nil {
		return err
	}
	if len(notifications) > 1 {
		return ErrNotificationLimit
	}
	if len(notifications) == 1 {
		if err := queueNotification(tx, job, versionID, notifications[0], model.NowMs()); err != nil {
			return err
		}
	}
	if len(requests) > 0 {
		if err := s.queueProgramRequests(tx, job, versionID, requests); err != nil {
			return err
		}
	}
	if tx.db.scope != "" && (len(surfaces) > 0 || len(notifications) > 0) {
		if err := tx.observeOutput(job, surfaces); err != nil {
			return err
		}
	}
	if err := finishAttempt(tx, job, "done", 0, ""); err != nil {
		return err
	}
	return tx.Commit()
}

// FailAttempt leaves the local changes uncommitted. A nonzero nextRun schedules
// a retry only when that is safe, otherwise the job becomes terminal.
func (s *Store) FailAttempt(job model.Job, nextRun int64, reason string) error {
	status := "failed"
	if nextRun != 0 {
		status = "pending"
	}
	return s.closeAttempt(job, status, nextRun, reason)
}

func (s *Store) SkipAttempt(job model.Job, reason string) error {
	return s.closeAttempt(job, "skipped", 0, reason)
}

func (s *Store) closeAttempt(job model.Job, status string, nextRun int64, reason string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := finishAttempt(tx, job, status, nextRun, reason); err != nil {
		return err
	}
	return tx.Commit()
}

func finishAttempt(tx *transaction, job model.Job, status string, nextRun int64, reason string) error {
	if nextRun == 0 {
		nextRun = job.RunAtMs
	}
	result, err := tx.Exec(`UPDATE jobs SET status = ?, run_at = ?, lease_until = NULL, last_error = ?, updated_at = ?
		WHERE id = ? AND program_id = ? AND attempts = ? AND status = 'running'`,
		status, nextRun, reason, model.NowMs(), job.ID, job.ProgramID, job.Attempts)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return ErrAttemptSuperseded
	}
	if status == "pending" {
		// Guard against an accidental retry by any caller.
		var unsafe bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM job_external_writes WHERE job_id = ?)", job.ID).Scan(&unsafe); err != nil {
			return err
		}
		if unsafe {
			return ErrExternalWritePending
		}
		return nil
	}
	// Long-lived deduplication rows need no private notification parameters.
	if strings.HasPrefix(job.IdempotencyKey, notificationActionPrefix) {
		if _, err = tx.Exec("UPDATE jobs SET payload='{}' WHERE id=?", job.ID); err != nil {
			return err
		}
	}
	_, err = tx.Exec("DELETE FROM job_external_writes WHERE job_id = ?", job.ID)
	return err
}
