package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

// Actions ----------------------------------------------------------------------

type ActionRequest struct {
	WidgetVersion int               `json:"widgetVersion,omitempty"`
	SurfaceID     string            `json:"surfaceId"`
	ActionID      string            `json:"actionId"`
	Params        map[string]string `json:"params"`
	RequestID     string            `json:"requestId"`
}

func (s *Service) SubmitAction(deviceID string, req ActionRequest) (model.Event, []string, bool, error) {
	if req.Params == nil {
		req.Params = map[string]string{}
	}
	req.SurfaceID = strings.TrimSpace(req.SurfaceID)
	req.ActionID = strings.TrimSpace(req.ActionID)
	if req.SurfaceID == "" || req.ActionID == "" {
		return model.Event{}, nil, false, apperr.BadRequest("invalid_action", "surfaceId and actionId are required")
	}
	if len(req.ActionID) > 80 || len(req.Params) > 16 {
		return model.Event{}, nil, false, apperr.BadRequest("invalid_action", "actionId or params exceeds limits")
	}
	for k, v := range req.Params {
		if len(k) > 64 || len(v) > 256 {
			return model.Event{}, nil, false, apperr.BadRequest("invalid_action", "params exceed limits")
		}
	}
	sf, err := s.interactiveSurface(req.SurfaceID)
	if err != nil {
		return model.Event{}, nil, false, err
	}
	// An independent widget can signal only its linked writer. Old taps
	// must never be delivered to a newly linked automation.
	target := sf.ProgramID
	if w := sf.LocalWidget; w != nil {
		if req.WidgetVersion != sf.Version || w.AutomationID == "" || (&WidgetInput{LocalWidgetDefinition: *w}).RequiresOfflineWidget() {
			return model.Event{}, nil, false, apperr.Conflict("widget_changed", "refresh widget before sending a cloud action")
		}
		target = &w.AutomationID
	} else if req.WidgetVersion != 0 {
		return model.Event{}, nil, false, apperr.Conflict("widget_changed", "widget is unavailable")
	}
	var origin *string
	if deviceID != "" {
		origin = &deviceID
	}
	requestID := strings.TrimSpace(req.RequestID)
	if requestID == "" {
		requestID = store.NewID("req")
	}
	if len(requestID) > 120 {
		requestID = requestID[:120]
	}
	evt := s.recordEvent(model.Event{
		Type: "action.received", Level: "info", ProgramID: target, SurfaceID: &sf.ID, DeviceID: origin,
		Message: req.ActionID,
		Data: mustJSON(map[string]any{
			"actionId": req.ActionID, "params": req.Params, "requestId": requestID,
		}),
	})
	var batch []store.EnqueueJobData
	if target != nil {
		triggers, err := s.Store.ActionTriggers(target, req.ActionID)
		if err != nil {
			return evt, nil, false, err
		}
		if sf.LocalWidget != nil && len(triggers) == 0 {
			return evt, nil, false, apperr.Conflict("action_unavailable", "no enabled automation trigger for this action")
		}
		for _, t := range triggers {
			payload := mustJSON(map[string]any{
				"surfaceId": sf.ID, "actionId": req.ActionID, "params": req.Params,
				"deviceId": deviceID, "requestId": requestID,
			})
			triggerID := t.ID
			batch = append(batch, store.EnqueueJobData{
				ProgramID:      *target,
				TriggerID:      &triggerID,
				Kind:           "action",
				Payload:        payload,
				IdempotencyKey: fmt.Sprintf("action:%s:%s", t.ID, requestID),
				RunAtMs:        s.now(),
			})
		}
	}
	jobIDs, err := s.Store.EnqueueActions(batch)
	return evt, jobIDs, len(jobIDs) > 0, queueError(err)
}

func (s *Service) HandleWebhook(key string, body json.RawMessage, contentType string) (string, error) {
	if len(body) == 0 {
		body = json.RawMessage(`{}`)
	}
	if len(body) > 64*1024 {
		return "", apperr.BadRequest("payload_too_large", "webhook body exceeds 64 KB")
	}
	var parsed any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", apperr.BadRequest("invalid_json", "webhook body must be valid JSON")
	}
	t, err := s.Store.FindWebhookTrigger(key)
	if err != nil {
		return "", err
	}
	if t == nil {
		return "", apperr.NotFound("webhook_not_found", "webhook not found")
	}
	payload := mustJSON(map[string]any{"body": parsed, "contentType": contentType})
	triggerID := t.ID
	jobID, _, err := s.Store.EnqueueJob(store.EnqueueJobData{
		ProgramID:      t.ProgramID,
		TriggerID:      &triggerID,
		Kind:           "webhook",
		Payload:        payload,
		IdempotencyKey: fmt.Sprintf("webhook:%s:%s", t.ID, store.NewID("wh")),
		RunAtMs:        s.now(),
	})
	return jobID, queueError(err)
}

func queueError(err error) error {
	if errors.Is(err, store.ErrQueueFull) {
		return apperr.New(429, "queue_full", err.Error())
	}
	return err
}

func (s *Service) ManualRun(programID string, payload map[string]any) (string, error) {
	enabled, err := s.Store.ProgramEnabled(programID)
	if errors.Is(err, store.ErrProgramNotFound) {
		return "", apperr.NotFound("program_not_found", "program not found")
	}
	if err != nil {
		return "", err
	}
	if !enabled {
		return "", apperr.Conflict("program_disabled", "program is disabled")
	}
	if payload == nil {
		payload = map[string]any{}
	}
	jobID, _, err := s.Store.EnqueueJob(store.EnqueueJobData{
		ProgramID:      programID,
		Kind:           "manual",
		Payload:        mustJSON(payload),
		IdempotencyKey: fmt.Sprintf("manual:%s:%s", programID, store.NewID("req")),
		RunAtMs:        s.now(),
	})
	return jobID, queueError(err)
}
