package store

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
)

// Every read checks the current manager, capability and immutable recipient
// snapshot. As soon as a decision wins, only that installation can retry or
// see the receipt. A pre-v2 request has only its original recipient.
const requestTarget = `EXISTS (SELECT 1 FROM devices d JOIN request_devices c ON c.device_id=d.id
    WHERE d.id=? AND c.protocol IN (1,2) AND c.kind=r.kind AND ` + requestPhone + `
    AND (r.device_id=d.id OR (r.status='pending' AND EXISTS(
        SELECT 1 FROM request_targets t WHERE t.request_id=r.id AND t.device_id=d.id))))`

func (s *Store) ListDeviceRequests(deviceID string) ([]model.Request, error) {
	rows, err := s.db.Query(requestSelect+requestTarget+` AND r.status='pending' AND r.expires_at>? ORDER BY q.created_at,r.id`, deviceID, model.NowMs())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Request{}
	for rows.Next() {
		r, err := s.scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r.Request)
	}
	return out, rows.Err()
}

func (s *Store) GetRequest(agentID, id string) (*model.Request, error) {
	return s.readRequest("r.agent_id=?", agentID, id)
}

func (s *Store) GetDeviceRequest(deviceID, id string) (*model.Request, error) {
	return s.readRequest(requestTarget, deviceID, id)
}

// Each snapshot rechecks the calling principal. Only expiration requires a
// write; reread under the account lock before committing a timeout or callback.
func (s *Store) readRequest(filter, principal, id string) (*model.Request, error) {
	r, err := s.scanRequest(s.db.QueryRow(requestSelect+filter+" AND r.id=?", principal, id))
	if err != nil {
		return nil, err
	}
	if (r.Status == "pending" || r.Status == "executing") && model.NowMs() >= r.expires {
		return s.withRequest(filter, principal, id, nil)
	}
	return &r.Request, nil
}

// The receipt deadline is independent of the time the user had to approve.
// No expired lease ever transitions back to pending after native execution.
func (s *Store) ClaimRequest(deviceID, id, claimID string) (*model.Request, error) {
	if claimID == "" {
		return nil, ErrRequestConflict
	}
	return s.withRequest(requestTarget, deviceID, id, func(tx *transaction, r *requestRecord, now int64) error {
		hash := HashToken(claimID)
		if r.Status == "executing" && r.device == deviceID && r.claim == hash {
			return nil
		}
		if r.Status != "pending" {
			return ErrRequestConflict
		}
		r.Status = "executing"
		r.expires = now + requestExecution.Milliseconds()
		r.ExpiresAt = model.FormatMs(r.expires)
		if _, err := tx.Exec(`UPDATE apple_requests SET device_id=?,status='executing',claim_hash=?,route_hash='',expires_at=? WHERE id=?`, deviceID, hash, r.expires, id); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM request_targets WHERE request_id=?", id); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE request_work SET due=? WHERE id=?", r.expires, id)
		return err
	})
}

func (s *Store) CancelRequest(agentID, id string) (*model.Request, error) {
	return s.withRequest("r.agent_id=?", agentID, id, func(tx *transaction, r *requestRecord, now int64) error {
		if r.Status == "cancelled" {
			return nil
		}
		if r.Status != "pending" {
			return ErrRequestConflict
		}
		return s.finishRequest(tx, r, model.RequestResult{Status: "cancelled"}, now)
	})
}

func (s *Store) FinishRequest(deviceID, id, claimID string, result model.RequestResult) (*model.Request, error) {
	switch result.Status {
	case "completed", "partial", "failed":
	case "rejected":
		if claimID != "" || len(result.Data) != 0 || result.Error != "" {
			return nil, ErrRequestConflict
		}
	default:
		return nil, ErrRequestConflict
	}
	return s.withRequest(requestTarget, deviceID, id, func(tx *transaction, r *requestRecord, now int64) error {
		// Rejecting a pending request needs no claim. Every execution receipt
		// must carry the exact nonce that fenced the original side effect.
		if r.claim == "" {
			if result.Status != "rejected" || claimID != "" {
				return ErrRequestConflict
			}
		} else if claimID == "" || r.claim != HashToken(claimID) {
			return ErrRequestConflict
		}
		if r.Status == result.Status {
			return nil
		}
		if r.Status != "pending" && r.Status != "executing" {
			return ErrRequestConflict
		}
		r.device = deviceID
		return s.finishRequest(tx, r, result, now)
	})
}

type requestChange func(tx *transaction, r *requestRecord, now int64) error

// Filter by the authenticated principal before decrypting anything. A late
// command cannot roll back a deadline transition by returning a conflict.
func (s *Store) withRequest(filter, principal, id string, change requestChange) (*model.Request, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := s.scanRequest(tx.QueryRow(requestSelect+filter+" AND r.id=?", principal, id))
	if err != nil {
		return nil, err
	}
	now := model.NowMs()
	if err := s.expireRequest(tx, r, now); err != nil {
		return nil, err
	}
	if change != nil {
		if err := change(tx, r, now); err != nil {
			if errors.Is(err, ErrRequestConflict) {
				if commitErr := tx.Commit(); commitErr != nil {
					return nil, commitErr
				}
			}
			return nil, err
		}
	}
	return &r.Request, tx.Commit()
}

func (s *Store) expireRequest(tx *transaction, r *requestRecord, now int64) error {
	if now < r.expires {
		return nil
	}
	switch r.Status {
	case "pending":
		return s.finishRequest(tx, r, model.RequestResult{Status: "expired"}, now)
	case "executing":
		return s.finishRequest(tx, r, model.RequestResult{Status: "failed", Error: "outcome_unknown"}, now)
	}
	return nil
}

func (s *Store) finishRequest(tx *transaction, r *requestRecord, result model.RequestResult, now int64) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	sealed, err := s.requestSeal(r.ID, "result", raw)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM request_targets WHERE request_id=?", r.ID); err != nil {
		return err
	}
	if err := tx.indexRequestResult(r, result); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE apple_requests SET device_id=?,status=?,result=?,route_hash='' WHERE id=?`, r.device, result.Status, sealed, r.ID); err != nil {
		return err
	}
	r.Status, r.Result = result.Status, &result
	return tx.queueRequestCallback(r, now)
}

const requestCallbackPrefix = "request:"

// The jobs table stores no private result, even before a callback runs.
// A saturated script queue must not force the device to repeat a write.
func (tx *transaction) queueRequestCallback(r *requestRecord, now int64) error {
	var due any
	if r.program != "" {
		expires := now + time.Hour.Milliseconds()
		_, _, err := enqueueJob(tx, EnqueueJobData{
			ProgramID: r.program, Kind: "request", RunAtMs: now, ExpiresAtMs: &expires, MaxAttempts: 1,
			IdempotencyKey: requestCallbackPrefix + r.version + ":" + r.ID,
		})
		if errors.Is(err, ErrQueueFull) {
			if now < r.created+requestRetention.Milliseconds() {
				due = now + 5000
			}
		} else if err != nil {
			return err
		}
	}
	_, err := tx.Exec("UPDATE request_work SET due=? WHERE id=?", due, r.ID)
	return err
}

// Hydrate only after selecting the job for execution under the originating
// program version. Missing, expired or changed requests cannot be replayed.
func (s *Store) requestCallback(tx *transaction, job *model.Job) error {
	version, id, ok := strings.Cut(strings.TrimPrefix(job.IdempotencyKey, requestCallbackPrefix), ":")
	if !ok {
		return ErrRequestUnavailable
	}
	r, err := s.scanRequest(tx.QueryRow(requestSelect+"r.id=? AND r.program_id=? AND r.version_id=?", id, job.ProgramID, version))
	if err != nil {
		return err
	}
	if r.Result == nil {
		return ErrRequestUnavailable
	}
	job.Payload, err = json.Marshal(map[string]any{"requestId": r.ID, "key": r.Key, "status": r.Status, "result": r.Result})
	return err
}

func (tx *transaction) invalidateProgramRequests(program string) error {
	if _, err := tx.Exec(`DELETE FROM apple_requests WHERE program_id=?`, program); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE jobs SET payload='{}',status='skipped',lease_until=NULL,updated_at=?
		WHERE program_id=? AND kind='request' AND status IN ('pending','running')`, model.NowMs(), program)
	return err
}

// A revoked installation cannot hand off pending work to a replacement phone.
func (s *Store) invalidateDeviceRequests(tx *transaction, device string) error {
	if _, err := tx.Exec("DELETE FROM request_devices WHERE device_id=?", device); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE request_work SET due=0 WHERE id IN
		(SELECT id FROM apple_requests r WHERE (device_id=? OR EXISTS(SELECT 1 FROM request_targets t WHERE t.request_id=r.id AND t.device_id=?)) AND status IN ('pending','executing'))`, device, device)
	return err
}
