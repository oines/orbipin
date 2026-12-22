package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/runtime"
	"github.com/orbipin/orbipin/server/internal/store"
)

// Preview is a single invocation with no database, credentials or delivery.
// The real host keeps changes in its normal staging area. Never commit them.
type Preview struct {
	Widgets []WidgetInput `json:"widgets"`
	Now     string        `json:"now"`
	Event   struct {
		Type    string         `json:"type"`
		Payload map[string]any `json:"payload"`
	} `json:"event"`
	State         map[string]any       `json:"state"`
	HTTP          []PreviewResponse    `json:"http"`
	Notifications []model.Notification `json:"-"`
	Requests      []model.RequestInput `json:"-"`
}
type PreviewResponse struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// RoundTrip never delegates, including redirects and missing responses.
func (p *Preview) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	for _, item := range p.HTTP {
		if item.URL != req.URL.String() || item.Method != req.Method {
			continue
		}
		resp := &http.Response{StatusCode: item.Status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(item.Body)), Request: req}
		for k, v := range item.Headers {
			resp.Header.Set(k, v)
		}
		return resp, nil
	}
	return nil, fmt.Errorf("missing offline HTTP response for %s %s", req.Method, req.URL.Hostname())
}

// Empty storage supplies no prior surfaces or secret material. State is
// preloaded through StateSet so keys and values use production validation.
type emptyPreview struct{ widgets map[string]*model.Surface }

func (emptyPreview) StateGet(string, string) ([]byte, bool, error) { return nil, false, nil }
func (emptyPreview) StateList(string, string) (map[string]json.RawMessage, error) {
	return make(map[string]json.RawMessage), nil
}
func (emptyPreview) ProgramSecret(string, string, string) (string, bool, error) {
	return "mock-credential", true, nil
}
func (emptyPreview) BeginExternalWrite(model.Job, string) error { return nil }
func (emptyPreview) GetSurfaceForWriter(string, string) (*model.Surface, error) {
	return nil, store.ErrSurfaceNotFound
}
func (p emptyPreview) FindSurface(owner *string, key string) (*model.Surface, error) {
	if owner != nil {
		return nil, nil
	}
	return p.widgets[key], nil
}
func (emptyPreview) ActiveSurfacesForProgram(string) ([]model.Surface, error) { return nil, nil }

func (p *Preview) Run(ctx context.Context, program model.ProgramInput, now int64, logs io.Writer) ([]model.Surface, error) {
	p.Notifications = nil
	p.Requests = nil
	if program.Source == nil {
		return nil, errors.New("missing program source")
	}
	permissions := model.DefaultPermissions()
	for i := range p.HTTP {
		item := &p.HTTP[i]
		u, err := url.Parse(item.URL)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, fmt.Errorf("http[%d] needs an HTTP(S) URL", i)
		}
		if item.Method == "" {
			item.Method = "GET"
		}
		item.Method = strings.ToUpper(item.Method)
		if item.Status == 0 {
			item.Status = 200
		}
		if item.Status < 100 || item.Status > 599 {
			return nil, fmt.Errorf("http[%d] invalid status", i)
		}
		permissions.HTTP = append(permissions.HTTP, u.Hostname())
	}
	if program.Permissions == nil {
		program.Permissions = &permissions
	}
	// Share the API's source, permissions and trigger parser without opening a store.
	patch, err := (&Service{Store: &store.Store{}}).programPatch(program, now)
	if err != nil {
		return nil, err
	}
	if program.Triggers != nil {
		if len(*program.Triggers) > store.MaxTriggers {
			return nil, store.ErrTriggerLimit
		}
		scheduled := 0
		for _, t := range *program.Triggers {
			switch t.Kind {
			case "interval":
				if seconds, _ := intervalSeconds(t.Config); seconds < store.MinIntervalSeconds {
					return nil, store.ErrIntervalLimit
				}
				scheduled++
			case "cron":
				if cronTooFrequent(t.Config, store.MinIntervalSeconds) {
					return nil, fmt.Errorf("cron triggers must fire at most once every %d seconds", store.MinIntervalSeconds)
				}
				scheduled++
			}
		}
		if scheduled > store.MaxSchedules {
			return nil, store.ErrScheduleLimit
		}
	}
	permissions = *patch.Permissions
	kind := p.Event.Type
	if kind == "" {
		kind = "manual"
	}
	payload := p.Event.Payload
	if payload == nil {
		payload = map[string]any{}
	}
	switch kind {
	case "manual", "webhook":
	case "request.completed", "request.partial", "request.expired", "request.failed", "request.rejected", "request.cancelled":
		payload["status"] = strings.TrimPrefix(kind, "request.")
		kind = "request"
	case "action":
		id, _ := payload["actionId"].(string)
		if strings.TrimSpace(id) == "" {
			return nil, errors.New("action requires event.payload.actionId")
		}
		if payload["params"] == nil {
			payload["params"] = map[string]string{}
		}
	default:
		return nil, fmt.Errorf("unsupported event.type %q", kind)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	job := model.Job{ID: "job_preview", ProgramID: "prg_preview", Kind: kind, Payload: raw}
	input, err := jobInput(job, now)
	if err != nil {
		return nil, err
	}
	// The fixture explicitly opts each widget into writes from this preview
	// automation. Its JS cannot read the widget source, credentials or state.
	storage := emptyPreview{widgets: make(map[string]*model.Surface)}
	if len(p.Widgets) > store.MaxSurfaces {
		return nil, store.ErrSurfaceLimit
	}
	for i, in := range p.Widgets {
		if err := ValidateWidgetInput(&in); err != nil {
			return nil, fmt.Errorf("widgets[%d]: %w", i, err)
		}
		if _, duplicate := storage.widgets[in.Key]; duplicate {
			return nil, fmt.Errorf("widgets[%d]: duplicate key", i)
		}
		if in.AutomationID == "" {
			in.AutomationID = job.ProgramID
		}
		stamp := model.FormatMs(now)
		storage.widgets[in.Key] = &model.Surface{ID: "preview_widget_" + in.Key, Key: &in.Key, Title: in.Title, Status: "active", Version: 1,
			CreatedAt: stamp, UpdatedAt: stamp, Presentations: []string{"widget"}, View: in.Fallback, LocalWidget: &in.LocalWidgetDefinition}
	}
	host := &programHost{
		job: job, program: store.ExecutionProgram{Source: *program.Source, Permissions: permissions, VersionID: "preview"},
		data: storage, changes: make(store.StateChanges),
		surfaces: &surfaceBatch{owner: job.ProgramID, data: storage, now: func() int64 { return now }, staged: make(map[string]int)},
		client:   &http.Client{Transport: p},
		record:   func(e model.Event) model.Event { fmt.Fprintf(logs, "[log] %q %s\n", e.Message, e.Data); return e },
	}
	for key, value := range p.State {
		if err := host.StateSet(key, value); err != nil {
			return nil, fmt.Errorf("fixture state: %w", err)
		}
	}
	if err := checkPreviewState(host.changes); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, runtime.DefaultTimeoutMs*time.Millisecond)
	defer cancel()
	spec := runtime.RunSpec{ProgramID: job.ProgramID, VersionID: "preview", Source: *program.Source, Hook: "run", Input: input}
	if err := runtime.NewPreview().Run(ctx, spec, host); err != nil {
		return nil, err
	}
	if err := checkPreviewState(host.changes); err != nil {
		return nil, err
	}
	out := make([]model.Surface, 0, len(host.surfaces.Changes()))
	for _, change := range host.surfaces.Changes() {
		out = append(out, change.Surface)
	}
	for _, alert := range host.notifications {
		if tap := alert.OnTap; tap != nil && tap.ActionID != "" {
			matches := 0
			if patch.Triggers != nil {
				for _, trigger := range *patch.Triggers {
					if trigger.Enabled && trigger.Kind == "action" && trigger.Config["actionId"] == tap.ActionID {
						matches++
					}
				}
			}
			if matches != 1 {
				return nil, store.ErrNotificationTrigger
			}
		}
	}
	p.Notifications = host.notifications
	p.Requests = host.requests
	return out, nil
}

func checkPreviewState(changes store.StateChanges) error {
	count, size := 0, 0
	for key, v := range changes {
		if v != nil {
			count++
			size += len(key) + len(v)
		}
	}
	if count > store.MaxStateKeys {
		return store.ErrStateKeys
	}
	if size > store.MaxStateBytes {
		return store.ErrStateBytes
	}
	return nil
}

// PreviewSurface normalizes a publish body or revalidates a saved GET result.
// Existing timestamps and IDs must survive round-tripping an old snapshot.
func PreviewSurface(data json.RawMessage, now int64) (model.Surface, error) {
	var sf model.Surface
	if err := json.Unmarshal(data, &sf); err != nil {
		return sf, err
	}
	if sf.ID == "" {
		var input model.SurfaceInput
		if err := json.Unmarshal(data, &input); err != nil {
			return sf, err
		}
		b := surfaceBatch{data: emptyPreview{}, now: func() int64 { return now }, staged: make(map[string]int)}
		out, err := b.Publish(input)
		if err != nil {
			return sf, err
		}
		return *out, nil
	}
	if sf.Version < 1 || sf.Title == "" || (sf.Status != "active" && sf.Status != "ended") {
		return sf, errors.New("invalid surface version, title or status")
	}
	for _, stamp := range []string{sf.CreatedAt, sf.UpdatedAt} {
		if _, err := model.ParseTime(stamp); err != nil {
			return sf, err
		}
	}
	pres, err := normalizePresentations(sf.Presentations)
	if err != nil {
		return sf, err
	}
	sf.Presentations = pres
	err = prepareSurfaceView(&sf)
	return sf, err
}
