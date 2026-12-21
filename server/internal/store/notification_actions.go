package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
)

var (
	ErrNotificationTrigger     = errors.New("notify.onTap.actionId requires exactly one matching action trigger")
	ErrNotificationUnavailable = errors.New("notification action unavailable")
)

const notificationActionPrefix = "notification:"
const clearNotificationActions = `UPDATE notification_outbox SET due=NULL,title='',body='',tap_url='',
	route_hash='',tap_state='',tap_params='',tap_trigger=''`

func (tx *transaction) notificationTrigger(program, action string) (string, error) {
	var id string
	var count int
	err := tx.QueryRow(`SELECT count(*),coalesce(min(id),'') FROM triggers
		WHERE program_id=? AND enabled=1 AND kind='action' AND (config ->> 'actionId')=?`, program, action).Scan(&count, &id)
	if err != nil {
		return "", err
	}
	if count != 1 {
		return "", ErrNotificationTrigger
	}
	return id, nil
}

// Superseding a script or disabling a program invalidates even an action
// already queued for execution. Retain unrelated jobs and unchanged triggers.
func (tx *transaction) invalidateNotificationActions(program string, all bool) error {
	alertFilter, jobFilter := "", ""
	if !all {
		alertFilter = ` AND NOT EXISTS(SELECT 1 FROM triggers WHERE id=notification_outbox.tap_trigger
			AND program_id=notification_outbox.program_id AND enabled=1 AND kind='action')`
		jobFilter = ` AND NOT EXISTS(SELECT 1 FROM triggers WHERE id=jobs.trigger_id
			AND program_id=jobs.program_id AND enabled=1 AND kind='action')`
	}
	if _, err := tx.Exec(clearNotificationActions+" WHERE program_id=? AND tap_state<>''"+alertFilter, program); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE jobs SET payload='{}',status='skipped',lease_until=NULL,updated_at=?
		WHERE program_id=? AND kind='action' AND status IN ('pending','running') AND idempotency_key LIKE ?`+jobFilter,
		model.NowMs(), program, notificationActionPrefix+"%")
	return err
}

// SubmitNotificationAction consumes all deliveries of one logical alert and
// enqueues its action atomically under the workspace write lock. The caller
// supplies only a delivery reference. No surface, trigger or params are trusted
// from a device. Only the original app installation can use a sent reference.
func (s *Store) SubmitNotificationAction(device, id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var job, program, state, trigger, params, route, token, action string
	var created int64
	q := `SELECT o.job_id,o.program_id,o.tap_state,o.tap_trigger,o.tap_params,
			o.route_hash,d.app_push_token,o.created_at,coalesce(t.config ->> 'actionId','')
		FROM notification_outbox o
		JOIN devices d ON d.id=o.device_id AND d.revoked_at IS NULL
		JOIN programs p ON p.id=o.program_id AND p.enabled=1
		LEFT JOIN triggers t ON t.id=o.tap_trigger AND t.program_id=p.id AND t.enabled=1 AND t.kind='action'
		WHERE o.id=? AND o.device_id=? AND o.due IS NULL AND o.tap_state IN ('sent','used')
			AND o.version_id=(SELECT id FROM program_versions WHERE program_id=p.id ORDER BY version DESC LIMIT 1)`
	if s.hosted {
		// A route transfer is serialized on the recipient device, even when
		// the new registration was made in a different account.
		q += " FOR SHARE OF d"
	}
	err = tx.QueryRow(q, id, device).Scan(&job, &program, &state, &trigger, &params, &route, &token, &created, &action)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotificationUnavailable
	}
	if err != nil {
		return err
	}
	invalidate := func() error {
		if _, err := tx.Exec(clearNotificationActions+" WHERE id=?", id); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		return ErrNotificationUnavailable
	}
	now := model.NowMs()
	expires := created + notificationWindow.Milliseconds()
	if now >= expires {
		return invalidate()
	}
	if state == "used" {
		return nil
	}
	if token == "" || route != HashToken(strings.ToLower(token)) || action == "" {
		return invalidate()
	}
	current, err := tx.notificationTrigger(program, action)
	if errors.Is(err, ErrNotificationTrigger) {
		return invalidate()
	}
	if err != nil {
		return err
	}
	if current != trigger {
		return invalidate()
	}
	var args map[string]string
	if err := json.Unmarshal([]byte(params), &args); err != nil {
		return invalidate()
	}
	if args == nil {
		args = map[string]string{}
	}
	payload, err := json.Marshal(map[string]any{
		"actionId": action, "params": args, "notificationId": id, "deviceId": device, "requestId": id,
	})
	if err != nil {
		return err
	}
	_, _, err = enqueueJob(tx, EnqueueJobData{
		ProgramID: program, TriggerID: &trigger, Kind: "action", Payload: payload,
		IdempotencyKey: notificationActionPrefix + job, RunAtMs: now, ExpiresAtMs: &expires, MaxAttempts: 1,
	})
	if err != nil {
		return err
	}
	// Stop retries on any remaining devices. Only previously accepted deliveries
	// get an idempotent success response. No submitted parameters are retained.
	_, err = tx.Exec(`UPDATE notification_outbox SET due=NULL,title='',body='',tap_url='',route_hash='',
		tap_trigger='',tap_params='',tap_state=CASE WHEN tap_state='sent' THEN 'used' ELSE '' END
		WHERE job_id=? AND program_id=? AND tap_state IN ('sent','pending')`, job, program)
	if err != nil {
		return err
	}
	return tx.Commit()
}
