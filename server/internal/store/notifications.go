package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/orbipin/orbipin/server/internal/model"
)

const (
	notificationWindow   = 24 * time.Hour
	notificationTTL      = 5 * time.Minute
	notificationLease    = 30 * time.Second
	notificationLimit    = 10
	notificationAttempts = 3
)

var ErrNotificationLimit = errors.New("notification limit reached")

// One row per original installation, with a route fingerprint rather than a
// second copy of the token. The owning execution transaction serializes all
// quota checks and includes state, cards, the outbox and the job receipt.
func queueNotification(tx *transaction, job model.Job, version string, alert model.Notification, now int64) error {
	if err := alert.Validate(); err != nil {
		return err
	}
	var raw string
	if err := tx.QueryRow("SELECT permissions FROM program_versions WHERE id=? AND program_id=?", version, job.ProgramID).Scan(&raw); err != nil {
		return err
	}
	var perms model.Permissions
	if err := json.Unmarshal([]byte(raw), &perms); err != nil || !perms.Notifications {
		return errors.New("notifications permission required")
	}
	var trigger, params, state string
	if tap := alert.OnTap; tap != nil && tap.ActionID != "" {
		id, err := tx.notificationTrigger(job.ProgramID, tap.ActionID)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(tap.Params)
		if err != nil {
			return err
		}
		trigger, params, state = id, string(raw), "pending"
	}
	if _, err := tx.Exec("DELETE FROM notification_outbox WHERE created_at<=?", now-notificationWindow.Milliseconds()); err != nil {
		return err
	}
	key := HashToken(alert.Key)
	var duplicate bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM notification_outbox WHERE program_id=? AND key_hash=?)", job.ProgramID, key).Scan(&duplicate); err != nil || duplicate {
		return err
	}
	var count int
	if err := tx.QueryRow("SELECT COUNT(DISTINCT job_id) FROM notification_outbox WHERE created_at>?", now-time.Hour.Milliseconds()).Scan(&count); err != nil {
		return err
	}
	if count >= notificationLimit {
		return ErrNotificationLimit
	}
	rows, err := tx.Query("SELECT id,app_push_token FROM devices WHERE revoked_at IS NULL AND app_push_token<>'' ORDER BY created_at DESC,id")
	if err != nil {
		return err
	}
	routes := map[string]string{}
	for rows.Next() {
		var device, token string
		if err := rows.Scan(&device, &token); err != nil {
			rows.Close()
			return err
		}
		hash := HashToken(strings.ToLower(token))
		if _, ok := routes[hash]; !ok {
			routes[hash] = device
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	const insert = `INSERT INTO notification_outbox
		(id,job_id,program_id,version_id,key_hash,created_at,device_id,route_hash,title,body,tap_url,tap_trigger,tap_params,tap_state,due)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	if len(routes) == 0 {
		// Preserve deduplication and emit a skipped receipt. Never send past
		// notifications to a device that signs in or opts in later.
		_, err := tx.Exec(insert, uuid.NewString(), job.ID, job.ProgramID, version, key, now, nil, "", "", "", "", "", "", "", now)
		return err
	}
	for hash, device := range routes {
		if _, err := tx.Exec(insert, uuid.NewString(), job.ID, job.ProgramID, version, key, now, device, hash, alert.Title, alert.Body, alert.TapURL(), trigger, params, state, now); err != nil {
			return err
		}
	}
	return nil
}

type NotificationDelivery struct {
	ID, JobID, ProgramID, DeviceID string
	Token, Title, Body, TapURL     string
	HasAction, Accepted            bool
	Attempt                        int
	leaseUntil                     int64
	SkipReason                     string
}

// Lease a single route. Resolve it again here, so revocation, token rotation,
// account transfers and program edits invalidate outstanding deliveries.
func (s *Store) ClaimNotification(now int64) (*NotificationDelivery, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n NotificationDelivery
	var created int64
	var route string
	var current bool
	err = tx.QueryRow(`SELECT o.id,o.job_id,coalesce(o.program_id,''),coalesce(o.device_id,''),
		o.title,o.body,o.tap_url,o.tap_state='pending',o.created_at,o.attempts,o.route_hash,coalesce(d.app_push_token,''),
		coalesce(p.enabled=1 AND o.version_id=(SELECT id FROM program_versions WHERE program_id=p.id ORDER BY version DESC LIMIT 1),false)
		FROM notification_outbox o LEFT JOIN devices d ON d.id=o.device_id AND d.revoked_at IS NULL
		LEFT JOIN programs p ON p.id=o.program_id
		WHERE o.due<=? ORDER BY o.due,o.id LIMIT 1`, now).Scan(&n.ID, &n.JobID, &n.ProgramID, &n.DeviceID, &n.Title, &n.Body, &n.TapURL, &n.HasAction, &created, &n.Attempt, &route, &n.Token, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch {
	case now >= created+notificationTTL.Milliseconds():
		n.SkipReason = "notification expired"
	case n.Attempt >= notificationAttempts:
		n.SkipReason = "attempt limit reached"
	case !current:
		n.SkipReason = "program unavailable"
	case n.Token == "" || route != HashToken(strings.ToLower(n.Token)):
		n.SkipReason = "app push route unavailable"
	}
	lease := "UPDATE notification_outbox SET attempts=?,due=? WHERE id=?"
	if n.SkipReason != "" {
		// Scrub undeliverable contents now, even if the worker stops before
		// writing its receipt. An interrupted skip can never recover the URL.
		n.Token, n.Title, n.Body, n.TapURL, n.HasAction = "", "", "", "", false
		lease = "UPDATE notification_outbox SET attempts=?,due=?,title='',body='',tap_url='',tap_trigger='',tap_params='',tap_state='',route_hash='' WHERE id=?"
	}
	n.Attempt++
	n.leaseUntil = now + notificationLease.Milliseconds()
	if _, err := tx.Exec(lease, n.Attempt, n.leaseUntil, n.ID); err != nil {
		return nil, err
	}
	return &n, tx.Commit()
}

// Fence late acknowledgements by attempt. No title, body, URL or token is retained
// for deduplication. A crashed worker can only reclaim within the retry budget.
func (s *Store) CompleteNotification(n NotificationDelivery, retryAt int64) error {
	if retryAt > 0 && n.SkipReason == "" && n.Attempt < notificationAttempts {
		_, err := s.db.Exec("UPDATE notification_outbox SET due=? WHERE id=? AND attempts=? AND due=?", retryAt, n.ID, n.Attempt, n.leaseUntil)
		return err
	}
	if n.Accepted && n.HasAction && n.SkipReason == "" {
		// Do not recreate a capability that was invalidated or used while
		// this delivery was in flight. Preserve only the route fingerprint.
		_, err := s.db.Exec(`UPDATE notification_outbox SET due=NULL,title='',body='',tap_url='',tap_state='sent'
			WHERE id=? AND attempts=? AND due=? AND tap_state='pending'`, n.ID, n.Attempt, n.leaseUntil)
		return err
	}
	_, err := s.db.Exec(`UPDATE notification_outbox SET due=NULL,title='',body='',tap_url='',tap_trigger='',tap_params='',tap_state='',route_hash=''
		WHERE id=? AND attempts=? AND due=?`, n.ID, n.Attempt, n.leaseUntil)
	return err
}
