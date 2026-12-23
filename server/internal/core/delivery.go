package core

import (
	"context"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
	"github.com/orbipin/orbipin/server/internal/view"
)

func liveState(sf *model.Surface) apns.LiveActivityContentState {
	viewRaw := sf.View
	if filtered, err := view.LiveActivityView(sf.View); err == nil {
		viewRaw = filtered
	}
	return apns.LiveActivityContentState{
		SurfaceID: sf.ID,
		Version:   sf.Version,
		Title:     sf.Title,
		View:      viewRaw,
		UpdatedAt: sf.UpdatedAt,
	}
}

func liveAttrs(sf *model.Surface) apns.LiveActivityAttributes {
	return apns.LiveActivityAttributes{SurfaceID: sf.ID}
}

type pushSender interface {
	Configured() bool
	Send(context.Context, string, []byte, apns.SendOptions) error
	Topic() string
	LiveActivityTopic() string
	WidgetTopic() string
}

type dispatcher struct {
	db              *store.Store
	push            pushSender
	online          func(string) bool
	record          func(model.Event) model.Event
	requestsChanged func()
	signal          chan struct{}
	drainMu         sync.Mutex
}

func (s *Service) wakeDelivery() {
	if s.OnWakeDelivery != nil {
		s.OnWakeDelivery()
		return
	}
	if !s.delivery.push.Configured() {
		// Local dry-run reports skipped deliveries deterministically without network I/O.
		s.delivery.drain(context.Background())
		return
	}
	select {
	case s.delivery.signal <- struct{}{}:
	default:
	}
}

func (s *Service) RunDelivery(ctx context.Context) {
	d := s.delivery
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for ctx.Err() == nil {
		d.drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-d.signal:
		case <-t.C:
		}
	}
}

func (d *dispatcher) drain(ctx context.Context) {
	d.drainMu.Lock()
	defer d.drainMu.Unlock()
	d.drainRequests(ctx)
	d.drainNotifications(ctx)
	for i := 0; i < 100 && ctx.Err() == nil; i++ {
		now := model.NowMs()
		work, err := d.db.NextDelivery(now)
		if err != nil {
			log.Printf("read delivery queue: %v", err)
			return
		}
		if work == nil {
			return
		}
		err = d.send(ctx, *work)
		if ctx.Err() != nil {
			return
		}
		var retry int64
		if err != nil {
			if !apns.PermanentRejection(err) && work.Attempts < 2 {
				retry = model.NowMs() + 1000<<work.Attempts
			}
			log.Printf("delivery %d attempt %d failed: %v", work.Sequence, work.Attempts+1, err)
		}
		if err := d.db.CompleteDelivery(*work, retry); err != nil {
			log.Printf("settle delivery: %v", err)
			return
		}
	}
}

func (d *dispatcher) send(ctx context.Context, w store.Delivery) error {
	dev, err := d.db.GetDevice(w.DeviceID)
	if err != nil {
		return err
	}
	if dev.RevokedAt != nil {
		return nil
	}
	sf, err := d.db.DeliverySurface(w.SurfaceID)
	if err != nil {
		return err
	}
	_, widget, start, err := d.db.DevicePushTokens(w.DeviceID)
	if err != nil {
		return err
	}
	if w.Channel == "widget" {
		if widget == "" {
			return nil
		}
		err = d.deliver(ctx, w.DeviceID, sf, "widget_push", widget, apns.WidgetPayload(), apns.SendOptions{PushType: "widgets", Topic: d.push.WidgetTopic()})
		if apns.InvalidToken(err) {
			_ = d.db.ClearDevicePushToken(w.DeviceID, "widget", widget)
		}
		return err
	}
	visible := sf.Status == "active" && !sf.Removed && !sf.Paused && slices.Contains(sf.Presentations, "live_activity") && slices.Contains(sf.Locations, "live_activity")
	if sf.ExpiresAt != "" {
		ms, _ := model.ParseTime(sf.ExpiresAt)
		visible = visible && ms > model.NowMs()
	}
	recs, err := d.db.ActiveLiveActivitiesForSurface(sf.ID)
	if err != nil {
		return err
	}
	started := false
	notify := func(phase, token string, cycle int) error {
		delivery := *sf
		delivery.Cycle = cycle
		if phase == "end" && (cycle != sf.Cycle || sf.Paused || sf.Removed) {
			// An older or hidden activity must never receive the new content.
			delivery.Title = ""
			delivery.View = []byte(`{"version":2,"root":{"type":"spacer"}}`)
		}
		payload, err := apns.LiveActivityPayload(phase, liveAttrs(&delivery), liveState(&delivery))
		if err != nil {
			return err
		}
		return d.deliver(ctx, w.DeviceID, &delivery, "liveactivity_"+phase, token, payload, apns.SendOptions{PushType: "liveactivity", Topic: d.push.LiveActivityTopic(), Priority: "10"})
	}
	for _, rec := range recs {
		if rec.DeviceID != w.DeviceID {
			continue
		}
		if !visible || rec.Cycle != sf.Cycle {
			if rec.PushToken != "" {
				if err = notify("end", rec.PushToken, rec.Cycle); err != nil {
					if apns.InvalidToken(err) {
						_ = d.db.ClearLiveActivityToken(w.DeviceID, rec.ActivityID, rec.PushToken)
						continue
					}
					return err
				}
			}
			if err = d.db.EndLiveActivity(w.DeviceID, rec.ActivityID); err != nil {
				return err
			}
			continue
		}
		started = true
		if rec.PushToken != "" {
			if err = notify("update", rec.PushToken, rec.Cycle); err != nil {
				if apns.InvalidToken(err) {
					_ = d.db.ClearLiveActivityToken(w.DeviceID, rec.ActivityID, rec.PushToken)
					continue
				}
				return err
			}
		}
	}
	if !visible || started || start == "" || d.online(w.DeviceID) {
		return nil
	}
	sent, err := d.db.Started(w.DeviceID, sf.ID, sf.Cycle)
	if err != nil || sent {
		return err
	}
	err = notify("start", start, sf.Cycle)
	if apns.InvalidToken(err) {
		_ = d.db.ClearDevicePushToken(w.DeviceID, "live_activity_start", start)
	}
	return err
}

func (d *dispatcher) deliver(ctx context.Context, deviceID string, sf *model.Surface, kind, token string, payload []byte, opts apns.SendOptions) error {
	status, msg, level := "skipped", "APNs not configured", "info"
	var sendErr error
	if d.push.Configured() {
		// A provider-assigned APNs ID correlates this attempt without logging
		// the device token or request URL.
		opts.NotificationID = uuid.NewString()
		req, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if sendErr = d.push.Send(req, token, payload, opts); sendErr != nil {
			status, msg, level = "failed", sendErr.Error(), "warn"
		} else {
			status, msg = "sent", ""
		}
	}
	if sf.Status == "retiring" {
		return sendErr
	}
	if err := d.db.RecordDelivery(deviceID, sf.ID, sf.Cycle, kind, token, status, msg, len(payload)); err != nil {
		return fmt.Errorf("record delivery: %w", err)
	}
	// A newer update can replace a queued push. Record what the dispatcher
	// actually read, so consumers can match the exact surface revision.
	data := map[string]any{"kind": kind, "status": status, "payloadBytes": len(payload),
		"version": sf.Version, "cycle": sf.Cycle}
	if opts.NotificationID != "" {
		data["apnsId"] = opts.NotificationID
	}
	if msg != "" {
		data["error"] = msg
	}
	d.record(model.Event{Type: "delivery", Level: level, DeviceID: &deviceID, SurfaceID: &sf.ID, ProgramID: sf.ProgramID, Message: kind + " " + status, Data: mustJSON(data)})
	return sendErr
}

// DrainDelivery is called by the shared hosted dispatcher. The local mode
// uses its own RunDelivery loop.
func (s *Service) DrainDelivery(ctx context.Context) { s.delivery.drain(ctx) }
