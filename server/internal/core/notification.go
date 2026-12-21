package core

import (
	"context"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

// Keep a burst of alerts from starving the widget and ActivityKit queues.
func (d *dispatcher) drainNotifications(ctx context.Context) {
	for i := 0; i < 10 && ctx.Err() == nil; i++ {
		n, err := d.db.ClaimNotification(model.NowMs())
		if err != nil {
			log.Print("claim notification failed")
			return
		}
		if n == nil {
			return
		}
		if err := d.sendNotification(ctx, *n); err != nil {
			log.Print("settle notification failed")
			return
		}
	}
}

func (d *dispatcher) sendNotification(ctx context.Context, n store.NotificationDelivery) error {
	status, reason, level := "skipped", n.SkipReason, "info"
	data := map[string]any{"kind": "notification", "jobId": n.JobID, "attempt": n.Attempt}
	var retryAt int64
	var size int
	if reason == "" && !d.push.Configured() {
		reason = "APNs not configured"
	}
	var payload []byte
	if reason == "" {
		var err error
		if n.HasAction {
			var id uuid.UUID
			if id, err = uuid.Parse(n.ID); err == nil {
				payload, err = apns.AlertPayloadWithAction(n.Title, n.Body, id)
			}
		} else {
			payload, err = apns.AlertPayloadWithURL(n.Title, n.Body, n.TapURL)
		}
		if err != nil {
			// Never deliver a malformed action or retry an invalid payload.
			reason, level = "invalid notification payload", "warn"
		}
	}
	if reason == "" {
		size = len(payload)
		if !n.HasAction {
			data["apnsId"] = n.ID
		}
		req, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := d.push.Send(req, n.Token, payload, apns.SendOptions{
			NotificationID: n.ID, PushType: "alert", Topic: d.push.Topic(), Priority: "10",
		})
		cancel()
		if err != nil {
			// Never persist arbitrary transport errors, which may contain a
			// URL, push route or the original request payload.
			status, reason, level = "failed", "APNs delivery failed", "warn"
			if apns.InvalidToken(err) {
				_ = d.db.ClearDevicePushToken(n.DeviceID, "app", n.Token)
			}
			if !apns.PermanentRejection(err) {
				retryAt = model.NowMs() + 1000<<(n.Attempt-1)
			}
		} else {
			status = "sent"
		}
	}
	n.Accepted = status == "sent"
	if err := d.db.CompleteNotification(n, retryAt); err != nil {
		return err
	}
	if err := d.db.RecordDelivery(n.DeviceID, "", 1, "notification", "", status, reason, size); err != nil {
		return err
	}
	data["status"] = status
	if reason != "" {
		data["error"] = reason
	}
	event := model.Event{Type: "delivery", Level: level, Message: "notification " + status, Data: mustJSON(data)}
	if n.ProgramID != "" {
		event.ProgramID = &n.ProgramID
	}
	if n.DeviceID != "" {
		event.DeviceID = &n.DeviceID
	}
	d.record(event)
	return nil
}
