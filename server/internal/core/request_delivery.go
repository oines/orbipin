package core

import (
	"context"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/model"
)

// Requests share APNs transport with ordinary alerts, but never broadcast or
// enter the shared event feed. Only the addressed iPhone can fetch the data.
func (d *dispatcher) drainRequests(ctx context.Context) {
	for i := 0; i < 10 && ctx.Err() == nil; i++ {
		n, err := d.db.ClaimRequestDelivery(model.NowMs())
		if err != nil {
			log.Print("claim device request failed")
			return
		}
		if n == nil {
			return
		}
		if n.Token == "" {
			continue
		}
		var retry int64
		id, err := uuid.Parse(n.ID)
		if err == nil && d.push.Configured() {
			payload, err := apns.RequestPayload(id)
			if err == nil {
				req, cancel := context.WithTimeout(ctx, 15*time.Second)
				err = d.push.Send(req, n.Token, payload, apns.SendOptions{NotificationID: n.ID, PushType: "alert", Topic: d.push.Topic(), Priority: "10"})
				cancel()
				if apns.InvalidToken(err) {
					_ = d.db.ClearDevicePushToken(n.DeviceID, "app", n.Token)
				}
				if err != nil && !apns.PermanentRejection(err) {
					retry = model.NowMs() + 1000<<(n.Attempt-1)
				}
			}
		}
		if err := d.db.CompleteRequestDelivery(*n, retry); err != nil {
			log.Print("settle device request failed")
			return
		}
	}
}
