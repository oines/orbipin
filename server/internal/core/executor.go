package core

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/orbipin/orbipin/server/internal/billing"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/opsmetrics"
	"github.com/orbipin/orbipin/server/internal/runtime"
	"github.com/orbipin/orbipin/server/internal/sandbox"
	"github.com/orbipin/orbipin/server/internal/store"
)

type executionStore interface {
	LoadExecution(model.Job) (store.ExecutionProgram, error)
	CommitExecutionWithRequests(model.Job, string, store.StateChanges, []store.SurfaceChange, []model.RequestInput, ...model.Notification) error
	FailAttempt(model.Job, int64, string) error
	SkipAttempt(model.Job, string) error
}

type scriptRunner interface {
	Run(context.Context, runtime.RunSpec, runtime.Host) error
}

type executor struct {
	workspace       string
	jobs            executionStore
	runner          scriptRunner
	newHost         func(model.Job, store.ExecutionProgram) *programHost
	requestsChanged func()
	afterSurfaces   func([]store.SurfaceChange, string)
	wakeDelivery    func()
	record          func(model.Event) model.Event
	now             func() int64
	timeout         time.Duration
}

func (s *Service) runTimeout() time.Duration {
	ms := s.Runtime.TimeoutMs
	if ms <= 0 {
		ms = runtime.DefaultTimeoutMs
	}
	return time.Duration(ms) * time.Millisecond
}

// ExecuteJob is also used by tooling to execute a single claimed attempt.
func (s *Service) ExecuteJob(ctx context.Context, job model.Job) error {
	e := executor{
		workspace: s.Store.WorkspaceID(),
		jobs:      s.Store, runner: s.Runtime, newHost: s.newProgramHost,
		requestsChanged: s.RequestsChanged, afterSurfaces: s.afterSurfaces, wakeDelivery: s.wakeDelivery, record: s.recordEvent, now: s.now, timeout: s.runTimeout(),
	}
	err := e.execute(ctx, job)
	// A newer lease or deletion already settled this attempt's ownership.
	if errors.Is(err, store.ErrAttemptSuperseded) {
		return nil
	}
	return err
}

func (e executor) execute(ctx context.Context, job model.Job) error {
	now := e.now()
	program, err := e.jobs.LoadExecution(job)
	if errors.Is(err, store.ErrExampleChanged) {
		return e.skip(job, err.Error())
	}
	if err != nil {
		return e.handleError(job, err, errors.Is(err, store.ErrExternalWritePending), 0)
	}
	if job.ExpiresAtMs != nil && now >= *job.ExpiresAtMs {
		return e.skip(job, "expired")
	}
	input, err := jobInput(job, now)
	if err != nil {
		return e.handleError(job, err, false, 0)
	}

	host := e.newHost(job, program)
	planned := job.RunAtMs
	if job.Kind == "trigger" {
		// The scheduler owns this envelope. Include cron jitter and queue delay,
		// and preserve the original slot across retries.
		var slot struct {
			At int64 `json:"scheduledAtMs"`
		}
		if json.Unmarshal(job.Payload, &slot) == nil && slot.At > 0 {
			planned = slot.At
			if job.Attempts == 1 {
				opsmetrics.Local.Schedule(e.now() - planned)
			}
		}
	}
	start := time.Now()
	runCtx, cancel := context.WithTimeout(ctx, e.timeout)
	defer cancel()
	err = e.runner.Run(runCtx, runtime.RunSpec{
		ProgramID: job.ProgramID, VersionID: program.VersionID, Source: program.Source, Hook: "run", Input: input,
	}, host)
	elapsed := time.Since(start)
	duration := elapsed.Milliseconds()
	opsmetrics.Local.Script(e.workspace, elapsed, scriptOutcome(err), host.fetchStats)
	if err != nil {
		if host.containsSecret(err.Error()) {
			err = errors.New("script error [redacted]")
		}
		return e.handleError(job, err, host.externalWrite, duration)
	}

	changes := host.surfaces.Changes()
	if err := e.jobs.CommitExecutionWithRequests(job, program.VersionID, host.changes, changes, host.requests, host.notifications...); err != nil {
		return e.handleError(job, err, host.externalWrite, duration)
	}
	if len(changes) > 0 && planned > 0 {
		opsmetrics.Local.Publish(e.now() - planned)
	}
	e.afterSurfaces(changes, job.ID)
	if len(host.requests) > 0 && e.requestsChanged != nil {
		e.requestsChanged()
	}
	if len(changes) == 0 && (len(host.notifications) > 0 || len(host.requests) > 0) && e.wakeDelivery != nil {
		e.wakeDelivery()
	}
	e.record(model.Event{
		Type: "program.run", Level: "info", ProgramID: &job.ProgramID, Message: "completed",
		Data: mustJSON(map[string]any{"jobId": job.ID, "kind": job.Kind, "attempt": job.Attempts, "durationMs": duration}),
	})
	return nil
}

func scriptOutcome(err error) opsmetrics.Outcome {
	switch {
	case err == nil:
		return opsmetrics.Success
	case errors.Is(err, context.DeadlineExceeded):
		return opsmetrics.Timeout
	case errors.Is(err, sandbox.ErrQuota):
		return opsmetrics.Quota
	case errors.Is(err, sandbox.ErrWorkerExit):
		return opsmetrics.WorkerExit
	case runtime.SandboxFailed(err):
		return opsmetrics.SandboxFailure
	default:
		return opsmetrics.ScriptFailure
	}
}

// The persisted scheduled job is an envelope, not user input. Keep its timing
// rules out of event.payload so a periodic tick cannot overwrite app config.
func jobInput(job model.Job, now int64) (map[string]any, error) {
	trigger := map[string]any{"kind": job.Kind, "id": "", "config": map[string]any{}}
	if job.TriggerID != nil {
		trigger["id"] = *job.TriggerID
	}
	payload := map[string]any{}
	if len(job.Payload) > 0 {
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return nil, err
		}
	}
	if job.Kind == "trigger" {
		if id, ok := payload["triggerId"].(string); ok {
			trigger["id"] = id
		}
		if kind, ok := payload["kind"].(string); ok {
			trigger["kind"] = kind
		}
		if config, ok := payload["config"].(map[string]any); ok {
			trigger["config"] = config
		}
		payload = map[string]any{"scheduledAtMs": payload["scheduledAtMs"]}
	}
	eventType := job.Kind
	if job.Kind == "request" {
		status, _ := payload["status"].(string)
		eventType = "request." + status
	}
	return map[string]any{
		"trigger": trigger,
		"event":   map[string]any{"id": job.ID, "type": eventType, "payload": payload},
		"jobId":   job.ID, "now": model.FormatMs(now),
	}, nil
}

func (e executor) skip(job model.Job, reason string) error {
	if err := e.jobs.SkipAttempt(job, reason); err != nil {
		return err
	}
	e.record(model.Event{
		Type: "job.skipped", Level: "info", ProgramID: &job.ProgramID,
		Message: reason, Data: mustJSON(map[string]any{"jobId": job.ID}),
	})
	return nil
}

func (e executor) handleError(job model.Job, cause error, externalWrite bool, duration int64) error {
	if errors.Is(cause, store.ErrAttemptSuperseded) {
		return cause
	}
	if errors.Is(cause, store.ErrProgramDisabled) && !externalWrite {
		return e.skip(job, "program disabled")
	}
	if job.Kind == "action" && errors.Is(cause, store.ErrProgramChanged) && !externalWrite {
		return e.skip(job, "the program or action changed after this tap")
	}

	reason := strings.TrimSpace(cause.Error())
	if job.Kind == "request" {
		reason = "device request callback failed"
	}
	if externalWrite {
		reason = "external write may have succeeded, automatic retry disabled: " + reason
	}
	if len(reason) > 2000 {
		reason = reason[:2000]
	}
	data := map[string]any{"jobId": job.ID, "attempt": job.Attempts, "durationMs": duration, "error": reason}
	event := model.Event{Type: "program.failed", Level: "error", ProgramID: &job.ProgramID, Message: "run failed"}
	var nextRun int64
	widgetLimit := errors.Is(cause, billing.ErrWidgetLimit)
	if widgetLimit {
		data["code"] = billing.WidgetLimitCode
	}
	notificationLimit := errors.Is(cause, store.ErrNotificationLimit)
	if notificationLimit {
		opsmetrics.Local.Limit()
		data["code"] = "notification_limit"
	}
	quotaExceeded := errors.Is(cause, store.ErrRequestLimit) || errors.Is(cause, store.ErrRequestDevice) || notificationLimit || widgetLimit || errors.Is(cause, store.ErrSurfaceLimit) || errors.Is(cause, store.ErrStateKeys) || errors.Is(cause, store.ErrStateBytes)
	if !externalWrite && !quotaExceeded && job.Attempts < job.MaxAttempts {
		backoff := min(int64(30_000), int64(1000)<<min(5, max(0, job.Attempts-1)))
		nextRun = e.now() + backoff
		data["retryInMs"] = backoff
		event.Type, event.Level, event.Message = "program.run", "warn", "retry scheduled"
	}
	if err := e.jobs.FailAttempt(job, nextRun, reason); err != nil {
		return err
	}
	event.Data = mustJSON(data)
	e.record(event)
	return nil
}
