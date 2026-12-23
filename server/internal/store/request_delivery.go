package store

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/model"
)

// A preview exists only for a registered opt-in. It travels directly from the
// sealed request to APNs and is never recorded in delivery events or logs.
type RequestDelivery struct {
	ID, DeviceID, Token string
	Attempt             int
	lease               int64
	Interactive         bool
	Changed             bool
	Preview             *apns.RequestPreview
}

// One account-level work item drives all installation leases, expiry and the
// optional callback. No recipient list or push data enters the global scanner.
func (s *Store) ClaimRequestDelivery(now int64) (*RequestDelivery, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	d := &RequestDelivery{}
	err = tx.QueryRow(`SELECT id FROM request_work WHERE due<=? ORDER BY due,id LIMIT 1`, now).Scan(&d.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r, err := s.scanRequest(tx.QueryRow(requestSelect+"r.id=?", d.ID))
	unfinished := r != nil && r.Result == nil
	switch {
	case errors.Is(err, ErrRequestUnavailable):
		_, err = tx.Exec("UPDATE request_work SET due=NULL WHERE id=?", d.ID)
	case err != nil:
		return nil, err
	case r.Status != "pending" && r.Status != "executing":
		err = tx.queueRequestCallback(r, now)
	case now >= r.expires:
		err = s.expireRequest(tx, r, now)
	case r.Status == "executing":
		var valid bool
		err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM apple_requests r WHERE "+requestTarget+" AND r.id=?)", r.device, r.ID).Scan(&valid)
		if err == nil {
			if valid {
				_, err = tx.Exec("UPDATE request_work SET due=? WHERE id=?", r.expires, r.ID)
			} else {
				err = s.finishRequest(tx, r, model.RequestResult{Status: "failed", Error: "outcome_unknown"}, now)
			}
		}
	default:
		err = s.leaseRequestPush(tx, r, d, now)
	}
	if err != nil {
		return nil, err
	}
	d.Changed = unfinished && r.Result != nil
	return d, tx.Commit()
}

func (tx *transaction) scheduleRequest(id string) error {
	_, err := tx.Exec(`UPDATE request_work SET due=(
        SELECT CASE WHEN min(t.due)<r.expires_at THEN min(t.due) ELSE r.expires_at END
        FROM apple_requests r LEFT JOIN request_targets t ON t.request_id=r.id
        WHERE r.id=? GROUP BY r.expires_at
    ) WHERE id=?`, id, id)
	return err
}

func (s *Store) leaseRequestPush(tx *transaction, r *requestRecord, d *RequestDelivery, now int64) error {
	// Lazy import keeps a pre-upgrade pending request on its one original
	// installation and reuses its exact due time, retry count and token hash.
	_, err := tx.Exec(`INSERT INTO request_targets(request_id,device_id,route_hash,attempts,due)
        SELECT r.id,r.device_id,r.route_hash,q.attempts,q.due FROM apple_requests r
        JOIN request_work q ON q.id=r.id WHERE r.id=? AND NOT EXISTS(
            SELECT 1 FROM request_targets t WHERE t.request_id=r.id)`, r.ID)
	if err != nil {
		return err
	}
	var token, route string
	var due sql.NullInt64
	var protocol int
	var quick bool
	err = tx.QueryRow(`SELECT t.device_id,d.app_push_token,t.route_hash,t.attempts,t.due,c.protocol,
        EXISTS(SELECT 1 FROM request_quick q WHERE q.device_id=t.device_id AND q.kind=c.kind)
        FROM request_targets t JOIN devices d ON d.id=t.device_id
        JOIN request_devices c ON c.device_id=d.id AND c.protocol IN (1,2)
        WHERE t.request_id=? AND c.kind=? AND `+requestPhone+`
        ORDER BY CASE WHEN t.due IS NULL THEN 1 ELSE 0 END,t.due,t.device_id LIMIT 1`, r.ID, r.Type).Scan(&d.DeviceID, &token, &route, &d.Attempt, &due, &protocol, &quick)
	if errors.Is(err, sql.ErrNoRows) {
		return s.finishRequest(tx, r, model.RequestResult{Status: "cancelled"}, now)
	}
	if err != nil {
		return err
	}
	// Losing one eligible device never cancels work on another. Do not
	// resurrect an invalid route if the installation registers again.
	if _, err = tx.Exec(`UPDATE request_targets SET due=NULL,route_hash='' WHERE request_id=? AND due IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM request_devices c JOIN devices d ON d.id=c.device_id
        WHERE c.device_id=request_targets.device_id AND c.kind=? AND c.protocol IN (1,2) AND `+requestPhone+`)`, r.ID, r.Type); err != nil {
		return err
	}
	if due.Valid && due.Int64 <= now {
		var next any
		if token != "" && route == HashToken(strings.ToLower(token)) && d.Attempt < notificationAttempts && now < r.created+notificationTTL.Milliseconds() {
			d.Token = token
			d.Interactive = protocol == 2
			if d.Interactive && quick {
				d.Preview = r.NotificationPreview()
			}
			d.Attempt++
			d.lease = min(now+notificationLease.Milliseconds(), r.expires)
			next = d.lease
		}
		if _, err = tx.Exec(`UPDATE request_targets SET attempts=?,due=? WHERE request_id=? AND device_id=?`, d.Attempt, next, r.ID, d.DeviceID); err != nil {
			return err
		}
	}
	return tx.scheduleRequest(r.ID)
}

// A response settles only this installation's current lease. Decisions and
// cancellations remove leases atomically and cannot be undone by late APNs.
func (s *Store) CompleteRequestDelivery(d RequestDelivery, retryAt int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var retry any
	if retryAt > 0 && d.Attempt < notificationAttempts {
		retry = retryAt
	}
	res, err := tx.Exec(`UPDATE request_targets SET due=? WHERE request_id=? AND device_id=? AND attempts=? AND due=?
        AND EXISTS(SELECT 1 FROM apple_requests r WHERE r.id=request_targets.request_id AND r.status='pending')`, retry, d.ID, d.DeviceID, d.Attempt, d.lease)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		if err := tx.scheduleRequest(d.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
