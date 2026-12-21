package core

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/opsmetrics"
	"github.com/orbipin/orbipin/server/internal/store"
)

// Each invocation owns its staged state and surfaces. No writes are visible
// elsewhere until CommitExecution, except diagnostic logs and external effects.
type programHost struct {
	job           model.Job
	program       store.ExecutionProgram
	data          programData
	changes       store.StateChanges
	surfaces      *surfaceBatch
	notifications []model.Notification
	requests      []model.RequestInput
	record        func(model.Event) model.Event
	client        *http.Client
	externalWrite bool
	fetchStats    opsmetrics.Fetch
	sensitive     map[string]struct{}
}

type programData interface {
	StateGet(programID, key string) ([]byte, bool, error)
	StateList(programID, prefix string) (map[string]json.RawMessage, error)
	ProgramSecret(programID, versionID, name string) (string, bool, error)
	BeginExternalWrite(job model.Job, versionID string) error
}

func (s *Service) newProgramHost(job model.Job, program store.ExecutionProgram) *programHost {
	return &programHost{
		job: job, program: program, data: s.Store, changes: make(store.StateChanges),
		surfaces: s.newSurfaceBatch(job.ProgramID), record: s.recordEvent, client: s.HTTPClient,
	}
}

func (h *programHost) Secret(name string) (string, bool, error) {
	if !slices.Contains(h.program.Permissions.Secrets, name) {
		return "", false, fmt.Errorf("secret %q is not allowed by program permissions", name)
	}
	value, ok, err := h.data.ProgramSecret(h.job.ProgramID, h.program.VersionID, name)
	if err == nil && ok && value != "" {
		if h.sensitive == nil {
			h.sensitive = make(map[string]struct{})
		}
		h.sensitive[value] = struct{}{}
		quoted, _ := json.Marshal(value)
		h.sensitive[string(quoted[1:len(quoted)-1])] = struct{}{}
		// A notification might have been staged before the authenticated
		// request that revealed this credential to the host.
		if len(h.requests) > 0 && h.containsSecret(string(mustJSON(h.requests))) {
			h.requests = nil
			return "", false, fmt.Errorf("device request contains a credential")
		}
		if len(h.notifications) != 0 && h.sensitiveNotification(h.notifications[0]) {
			h.notifications = nil
			return "", false, fmt.Errorf("notification contains a credential")
		}
	}
	return value, ok, err
}

// Keep accidental echoes out of history. A grant still requires trusted code:
// arbitrary transformations or outbound requests cannot be redacted here.
func (h *programHost) containsSecret(text string) bool {
	for value := range h.sensitive {
		if strings.Contains(text, value) {
			return true
		}
	}
	return false
}

// Notify stages an alert. Permission, data validation and the per-run limit
// live here so the worker cannot skip them by constructing a raw RPC.
func (h *programHost) Notify(input map[string]any) error {
	if !h.program.Permissions.Notifications {
		return fmt.Errorf("notification permission denied")
	}
	if len(h.notifications) != 0 {
		return fmt.Errorf("only one notification is allowed per run")
	}
	alert, err := model.ParseNotification(input)
	if err != nil {
		return err
	}
	if h.sensitiveNotification(alert) {
		return fmt.Errorf("notification contains a credential")
	}
	h.notifications = append(h.notifications, alert)
	return nil
}

func (h *programHost) sensitiveNotification(alert model.Notification) bool {
	if h.containsSecret(alert.Key) || h.containsSecret(alert.Title) || h.containsSecret(alert.Body) {
		return true
	}
	if raw := alert.TapURL(); raw != "" {
		decoded, _ := url.PathUnescape(raw)
		form, _ := url.QueryUnescape(raw)
		return h.containsSecret(raw) || h.containsSecret(decoded) || h.containsSecret(form)
	}
	if tap := alert.OnTap; tap != nil {
		if h.containsSecret(tap.ActionID) {
			return true
		}
		for k, v := range tap.Params {
			if h.containsSecret(k) || h.containsSecret(v) {
				return true
			}
		}
	}
	return false
}

// Request stages a single typed operation (or batch) in this job's transaction.
func (h *programHost) Request(input map[string]any) error {
	if !h.program.Permissions.Requests {
		return fmt.Errorf("requests permission denied")
	}
	if len(h.requests) > 0 || h.job.Kind == "request" {
		return fmt.Errorf("device requests require a new non-callback run")
	}
	if h.containsSecret(string(mustJSON(input))) {
		return fmt.Errorf("device request contains a credential")
	}
	req, err := model.ParseRequest(input)
	if err != nil {
		return err
	}
	h.requests = append(h.requests, req)
	return nil
}

func (h *programHost) Log(message string, data any) error {
	if h.job.Kind == "request" {
		return nil
	}
	if h.containsSecret(message) {
		message = "[redacted]"
	}
	if len([]rune(message)) > 1000 {
		message = string([]rune(message)[:1000])
	}
	payload := map[string]any{}
	if data != nil {
		b, err := json.Marshal(data)
		if err == nil && len(b) <= 16*1024 && !h.containsSecret(string(b)) {
			payload["data"] = json.RawMessage(b)
		}
	}
	pid := h.job.ProgramID
	h.record(model.Event{
		Type: "program.log", Level: "info", ProgramID: &pid, Message: message, Data: mustJSON(payload),
	})
	return nil
}
