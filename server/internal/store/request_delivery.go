package store

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
)

// RequestDelivery contains no user-authored content. The app retrieves the
// request separately using its installation-specific management credential.
type RequestDelivery struct {
	ID, DeviceID, Token string
	Attempt             int
	lease               int64
}

// A single durable deadline drives push attempts, request expiry, and deferred
// callbacks. A non-nil delivery with an empty token means only local work ran.
func (s *Store) ClaimRequestDelivery(now int64) (*RequestDelivery, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	d := &RequestDelivery{}
	err = tx.QueryRow(`SELECT id,attempts FROM request_work WHERE due<=? ORDER BY due,id LIMIT 1`, now).Scan(&d.ID, &d.Attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	r, err := s.scanRequest(tx.QueryRow(requestSelect+"r.id=?", d.ID))
	switch {
	case errors.Is(err, ErrRequestUnavailable):
		// The original principal or program disappeared. Keep the quota only.
		_, err = tx.Exec("UPDATE request_work SET due=NULL WHERE id=?", d.ID)
	case err != nil:
		return nil, err
	case r.Status != "pending" && r.Status != "executing":
		err = tx.queueRequestCallback(r, now)
	case now >= r.expires:
		err = s.expireRequest(tx, r, now)
	default:
		err = s.leaseRequestPush(tx, r, d, now)
	}
	if err != nil {
		return nil, err
	}
	return d, tx.Commit()
}

func (s *Store) leaseRequestPush(tx *transaction, r *requestRecord, d *RequestDelivery, now int64) error {
	var token, route string
	err := tx.QueryRow(`SELECT d.app_push_token,r.route_hash FROM apple_requests r
		JOIN devices d ON d.id=r.device_id JOIN request_devices c ON c.device_id=d.id AND c.kind=r.kind AND c.protocol=1
		WHERE r.id=? AND `+requestPhone, r.ID).Scan(&token, &route)
	if errors.Is(err, sql.ErrNoRows) {
		result := model.RequestResult{Status: "cancelled"}
		if r.Status == "executing" {
			result = model.RequestResult{Status: "failed", Error: "outcome_unknown"}
		}
		return s.finishRequest(tx, r, result, now)
	}
	if err != nil {
		return err
	}
	// APNs routes can be transferred between accounts. Never replay an old
	// request via a fresh token or notify another registered phone.
	if r.Status != "pending" || token == "" || route != HashToken(strings.ToLower(token)) || d.Attempt >= notificationAttempts || now >= r.created+notificationTTL.Milliseconds() {
		_, err = tx.Exec("UPDATE request_work SET due=? WHERE id=?", r.expires, d.ID)
		return err
	}
	d.DeviceID, d.Token = r.device, token
	d.Attempt++
	d.lease = min(now+notificationLease.Milliseconds(), r.expires)
	_, err = tx.Exec("UPDATE request_work SET attempts=?,due=? WHERE id=?", d.Attempt, d.lease, d.ID)
	return err
}

// A push response, even HTTP 200, says nothing about native execution. Keep
// the original expiry in the queue and fence receipts from prior attempts.
func (s *Store) CompleteRequestDelivery(d RequestDelivery, retryAt int64) error {
	var retry any
	if retryAt > 0 && d.Attempt < notificationAttempts {
		retry = retryAt
	}
	_, err := s.db.Exec(`UPDATE request_work SET due=(
		SELECT CASE WHEN cast(? AS bigint)<expires_at THEN cast(? AS bigint) ELSE expires_at END FROM apple_requests WHERE id=?
	) WHERE id=? AND attempts=? AND due=? AND EXISTS (SELECT 1 FROM apple_requests WHERE id=? AND status='pending')`,
		retry, retry, d.ID, d.ID, d.Attempt, d.lease, d.ID)
	return err
}
