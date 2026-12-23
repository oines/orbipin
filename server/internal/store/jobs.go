package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
)

type EnqueueJobData struct {
	ProgramID      string
	TriggerID      *string
	Kind           string
	Payload        json.RawMessage
	IdempotencyKey string
	RunAtMs        int64
	ExpiresAtMs    *int64
	MaxAttempts    int
}

// The idempotency key must stay stable across a deployment. Keep the
// originating version beside the event instead, out of the JS payload.
const surfaceActionPrefix = "action:"

type surfaceAction struct {
	VersionID string          `json:"versionId"`
	Payload   json.RawMessage `json:"payload"`
}

// EnqueueJob inserts a job unless its idempotency key already exists.
func (s *Store) EnqueueJob(d EnqueueJobData) (string, bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	id, created, err := enqueueJob(tx, d)
	if err != nil {
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return id, created, nil
}

// EnqueueActions is all-or-nothing even when a tap matches multiple triggers
// and the account has only one remaining job slot.
func (s *Store) EnqueueActions(batch []EnqueueJobData) ([]string, error) {
	if len(batch) == 0 {
		return nil, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ids := make([]string, 0, len(batch))
	for _, data := range batch {
		if data.Kind == "action" {
			var action surfaceAction
			err = tx.QueryRow(`SELECT v.id FROM program_versions v
				JOIN programs p ON p.id=v.program_id AND p.enabled=1
				JOIN triggers t ON t.program_id=p.id AND t.enabled=1
				WHERE p.id=? AND t.id=? AND t.kind='action'
				ORDER BY v.version DESC LIMIT 1`, data.ProgramID, data.TriggerID).Scan(&action.VersionID)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrProgramChanged
			}
			if err != nil {
				return nil, err
			}
			action.Payload = data.Payload
			data.Payload, err = json.Marshal(action)
			if err != nil {
				return nil, err
			}
		}
		id, _, err := enqueueJob(tx, data)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}

// AdvanceSchedule claims exactly one scheduled slot and inserts its job in the
// same transaction. A concurrently removed or disabled trigger cannot fire.
func (s *Store) AdvanceSchedule(d EnqueueJobData, slot, next int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`UPDATE triggers SET next_run_at = ?
		WHERE id = ? AND program_id = ? AND next_run_at = ? AND enabled = 1
		AND EXISTS (SELECT 1 FROM programs WHERE id = ? AND enabled = 1)`,
		next, d.TriggerID, d.ProgramID, slot, d.ProgramID)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return err
	}
	_, _, err = enqueueJob(tx, d)
	if errors.Is(err, ErrQueueFull) {
		// Advance rather than continually firing the same overdue slot.
		_, err = tx.Exec(`INSERT INTO events(id,type,level,program_id,message,created_at)
            VALUES(?,'job.skipped','warn',?,?,?)`, NewID("evt"), d.ProgramID, ErrQueueFull.Error(), model.NowMs())
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func enqueueJob(db *transaction, d EnqueueJobData) (string, bool, error) {
	if id, err := db.queueCapacity(d.IdempotencyKey); err != nil || id != "" {
		return id, false, err
	}
	now := model.NowMs()
	if d.MaxAttempts <= 0 {
		d.MaxAttempts = 3
	}
	if len(d.Payload) == 0 {
		d.Payload = json.RawMessage(`{}`)
	}
	id := NewID("job")
	var expires any
	if d.ExpiresAtMs != nil {
		expires = *d.ExpiresAtMs
	}
	res, err := db.Exec(`INSERT INTO jobs(id, program_id, trigger_id, kind, payload, idempotency_key, run_at, expires_at, status, attempts, max_attempts, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, 'pending', 0, ?, ?, ?) ON CONFLICT DO NOTHING`,
		id, d.ProgramID, d.TriggerID, d.Kind, string(d.Payload), d.IdempotencyKey, d.RunAtMs, expires, d.MaxAttempts, now, now)
	if err != nil {
		return "", false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", false, err
	}
	if n == 1 {
		return id, true, nil
	}
	var existing string
	if err := db.QueryRow(`SELECT id FROM jobs WHERE idempotency_key = ?`, d.IdempotencyKey).Scan(&existing); err != nil {
		return "", false, err
	}
	return existing, false, nil
}

func (s *Store) GetJob(id string) (*model.Job, error) {
	row := s.db.QueryRow(`SELECT id, program_id, trigger_id, kind, payload, idempotency_key, run_at, expires_at, status, attempts, max_attempts, lease_until, last_error FROM jobs WHERE id = ?`, id)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return j, err
}

func scanJob(row rowScanner) (*model.Job, error) {
	var j model.Job
	var triggerID sql.NullString
	var payload string
	var expires, lease sql.NullInt64
	if err := row.Scan(&j.ID, &j.ProgramID, &triggerID, &j.Kind, &payload, &j.IdempotencyKey, &j.RunAtMs, &expires, &j.Status, &j.Attempts, &j.MaxAttempts, &lease, &j.LastError); err != nil {
		return nil, err
	}
	j.Payload = json.RawMessage(payload)
	if j.Kind == "action" && strings.HasPrefix(j.IdempotencyKey, surfaceActionPrefix) {
		var action surfaceAction
		if err := json.Unmarshal(j.Payload, &action); err != nil {
			return nil, err
		}
		if action.VersionID != "" {
			j.ActionVersionID, j.Payload = action.VersionID, action.Payload
		}
	}
	if triggerID.Valid {
		j.TriggerID = &triggerID.String
	}
	j.ExpiresAtMs = nullInt(expires)
	j.LeaseUntilMs = nullInt(lease)
	return &j, nil
}

// ClaimDueJobs leases due pending jobs or jobs whose lease expired.
func (s *Store) ClaimDueJobs(nowMs int64, leaseMs int64, limit int) ([]model.Job, error) {
	if limit <= 0 {
		limit = 4
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Take one due job per idle program. Interactive actions and manual runs
	// preempt background schedules; expired leases recover first per program.
	rows, err := tx.Query(`WITH due AS (
		SELECT rowid AS seq, program_id, kind, run_at,
			ROW_NUMBER() OVER (PARTITION BY program_id ORDER BY status = 'running' DESC, (kind IN ('action','manual')) DESC, run_at, rowid) AS priority
		FROM jobs
		WHERE (status = 'pending' AND run_at <= ?) OR (status = 'running' AND lease_until <= ?)
	)
	SELECT id, program_id, trigger_id, kind, payload, idempotency_key, run_at, expires_at, status, attempts, max_attempts, lease_until, last_error
	FROM jobs WHERE rowid IN (SELECT seq FROM due WHERE priority = 1 AND NOT EXISTS (
		SELECT 1 FROM jobs busy WHERE busy.program_id = due.program_id
		AND busy.status = 'running' AND busy.lease_until > ?
	)
	ORDER BY (kind IN ('action','manual')) DESC, run_at, seq LIMIT ?)
	ORDER BY (kind IN ('action','manual')) DESC, run_at, rowid`, nowMs, nowMs, nowMs, limit)
	if err != nil {
		return nil, err
	}
	var jobs []model.Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		jobs = append(jobs, *j)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	claimed := jobs[:0]
	for i := range jobs {
		if jobs[i].Kind == "request" {
			err := s.requestCallback(tx, &jobs[i])
			if errors.Is(err, ErrRequestUnavailable) {
				if _, err := tx.Exec("UPDATE jobs SET status='skipped',lease_until=NULL,updated_at=? WHERE id=?", nowMs, jobs[i].ID); err != nil {
					return nil, err
				}
				continue
			}
			if err != nil {
				return nil, err
			}
		}
		lease := nowMs + leaseMs
		if _, err := tx.Exec(`UPDATE jobs SET status = 'running', attempts = attempts + 1, lease_until = ?, updated_at = ? WHERE id = ?`, lease, nowMs, jobs[i].ID); err != nil {
			return nil, err
		}
		jobs[i].Status = "running"
		jobs[i].Attempts++
		jobs[i].LeaseUntilMs = &lease
		claimed = append(claimed, jobs[i])
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return claimed, nil
}
