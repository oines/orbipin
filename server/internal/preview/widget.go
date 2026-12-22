package preview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/MoeForge/moejs"
	"github.com/orbipin/orbipin/server/internal/core"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/tapurl"
	"github.com/orbipin/orbipin/skills"
)

// Every operation is satisfied by a fixture or fails. No networking or device
// credential is installed in the VM, even when a manifest grants access.
type WidgetFixture struct {
	Now     string                 `json:"now"`
	State   Node                   `json:"state"`
	Actions []WidgetAction         `json:"actions"`
	HTTP    []core.PreviewResponse `json:"http"`
	System  []SystemReply          `json:"system"`
}

type WidgetAction struct {
	Family string            `json:"family"`
	Action string            `json:"action"`
	Params map[string]string `json:"params"`
}

type SystemReply struct {
	Type   string          `json:"type"`
	Params Node            `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type WidgetFrame struct {
	Family      string             `json:"family,omitempty"`
	Action      string             `json:"action,omitempty"`
	State       Node               `json:"state"`
	Calls       []string           `json:"calls,omitempty"`
	CloudAction *WidgetCloudAction `json:"cloudAction,omitempty"`
}

// Event can be copied into a separate automation fixture. A widget preview
// has no credentials, trigger catalog, production identifiers or job queue.
type WidgetCloudAction struct {
	Simulated    bool   `json:"simulated"`
	AutomationID string `json:"automationId"`
	Event        Node   `json:"event"`
}

const cloudPrefix = "cloud:"

func checkCloudAction(widget *core.WidgetInput, action string, params map[string]string) error {
	// Static View v3 snapshots omit the widget definition. Check syntax there
	// and apply the full policy whenever rendering or tapping a widget script.
	if widget != nil {
		if widget.RequiresOfflineWidget() {
			return errors.New("health, home and device.storage widgets cannot trigger cloud actions")
		}
		if strings.TrimSpace(widget.AutomationID) == "" {
			return errors.New("cloud action requires a linked automationId")
		}
	}
	name := strings.TrimPrefix(action, cloudPrefix)
	if name == "" || strings.TrimSpace(name) != name || len(name) > 80 || strings.ContainsRune(name, 0) {
		return errors.New("cloud action name must be 1..80 bytes without surrounding whitespace")
	}
	if len(params) > 16 {
		return errors.New("cloud actions accept at most 16 parameters")
	}
	for key, value := range params {
		if len(key) > 64 || len(value) > 256 {
			return errors.New("cloud action keys and values must fit in 64 and 256 bytes")
		}
	}
	return nil
}

type widgetVM struct {
	source  *moejs.Script
	widget  *core.WidgetInput
	fixture *WidgetFixture
	zone    *time.Location
}

func (w widgetVM) run(ctx context.Context, fn func(*moejs.Runtime) error) error {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	rt := moejs.NewRuntime(moejs.Options{MemoryLimit: 8 << 20, DisableDynamicCode: true, TimeZone: w.zone})
	defer rt.ReleaseCallData()
	defer rt.ClearInterrupt()
	return rt.RunContext(ctx, func(runtime *moejs.Runtime) error {
		if _, err := runtime.RunScript(w.source); err != nil {
			return fmt.Errorf("initializing widget: %w", err)
		}
		return fn(runtime)
	})
}

// Only bridge function names supplied by the checker are used here. Quoting
// the JSON treats '__proto__' and embedded JS source as ordinary input data.
func widgetCall(rt *moejs.Runtime, name string, input Node, maxBytes int) (Node, error) {
	var args string
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		quoted, _ := json.Marshal(string(data))
		args = "JSON.parse(" + string(quoted) + ")"
	}
	script, err := moejs.CompileScript("bridge.js", name+"("+args+")")
	if err != nil {
		return nil, err
	}
	value, err := rt.RunScript(script)
	if err != nil || maxBytes == 0 {
		return nil, err
	}
	if !value.IsString() {
		return nil, fmt.Errorf("%s returned no JSON (missing render or unresolved action)", name)
	}
	data := value.AsString().GoString()
	if len(data) > maxBytes {
		return nil, fmt.Errorf("%s result exceeds %d bytes", name, maxBytes)
	}
	var out Node
	if err := json.Unmarshal([]byte(data), &out); err != nil || out == nil {
		return nil, fmt.Errorf("%s did not return a JSON object", name)
	}
	return out, nil
}

func (w widgetVM) render(ctx context.Context, state Node) (map[string]Node, error) {
	views := make(map[string]Node)
	err := w.run(ctx, func(rt *moejs.Runtime) error {
		for _, family := range widgetFamilies {
			limit := 128 << 10
			if family.name == "detail" {
				if !w.widget.Detail {
					continue
				}
				limit = 256 << 10
			}
			input := Node{"state": state, "data": w.widget.Data, "family": family.name}
			tree, err := widgetCall(rt, "orbiRender", input, limit)
			if err != nil {
				return fmt.Errorf("render(%s): %w", family.name, err)
			}
			if _, err := checkTree(tree, family.name == "detail", w.widget); err != nil {
				return fmt.Errorf("render(%s): %w", family.name, err)
			}
			views[family.target.Key] = tree
		}
		return nil
	})
	return views, err
}

// Walk only validated children. A fixture may select a repeated action by
// including the parameter values passed by the visible control.
func actionParams(root Node, a WidgetAction) (map[string]string, error) {
	var matches []map[string]string
	var visit func(Node)
	visit = func(n Node) {
		if n["disabled"] == true || n["loading"] == true || n["skeleton"] == true {
			return
		}
		if n["actionId"] == a.Action {
			fields, _ := n["params"].(Node)
			params := map[string]string{}
			for k, v := range fields {
				value, _ := v.(string)
				if supplied, ok := a.Params[k]; ok && supplied != value {
					return
				}
				params[k] = value
			}
			if n["type"] == "toggle" {
				if n["value"] == true {
					params["value"] = "false"
				} else {
					params["value"] = "true"
				}
			}
			for k, v := range a.Params {
				// A cloud button carries exactly its rendered arguments. A
				// fixture may choose a repeated button, never inject data.
				if strings.HasPrefix(a.Action, cloudPrefix) {
					if actual, ok := params[k]; !ok || actual != v {
						return
					}
				} else if n["type"] != "toggle" || k != "value" {
					params[k] = v
				}
			}
			if len(matches) == 0 || !reflect.DeepEqual(matches[0], params) {
				matches = append(matches, params)
			}
		}
		children, _ := n["children"].([]any)
		for _, v := range children {
			visit(v.(Node))
		}
	}
	visit(root)
	if len(matches) == 0 {
		return nil, fmt.Errorf("no enabled %q action in %s", a.Action, a.Family)
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("ambiguous %q action, supply matching params", a.Action)
	}
	return matches[0], nil
}

func (w widgetVM) act(ctx context.Context, state Node, action WidgetAction, views map[string]Node) (WidgetFrame, error) {
	if action.Family == "" {
		action.Family = "medium"
	}
	var root Node
	for _, f := range widgetFamilies {
		if f.name == action.Family {
			root = views[f.target.Key]
		}
	}
	frame := WidgetFrame{Action: action.Action, Family: action.Family}
	if action.Family == "inline" || action.Family == "menuBar" {
		return frame, fmt.Errorf("%s has no action buttons", action.Family)
	}
	if root == nil || action.Action == "" {
		return frame, errors.New("expected an action and a supported family")
	}
	params, err := actionParams(root, action)
	if err != nil {
		return frame, err
	}
	if name, cloud := strings.CutPrefix(action.Action, cloudPrefix); cloud {
		if err := checkCloudAction(w.widget, action.Action, params); err != nil {
			return frame, err
		}
		frame.State = state
		frame.Calls = []string{action.Action}
		frame.CloudAction = &WidgetCloudAction{
			Simulated: true, AutomationID: w.widget.AutomationID,
			Event: Node{"type": "action", "payload": Node{"actionId": name, "params": params}},
		}
		return frame, nil
	}
	err = w.run(ctx, func(rt *moejs.Runtime) error {
		input := Node{"data": w.widget.Data, "state": state, "family": action.Family, "action": action.Action, "params": params}
		if _, err := widgetCall(rt, "orbiAction", input, 0); err != nil {
			return err
		}
		for call := 0; ; call++ {
			msg, err := widgetCall(rt, "orbiRead", nil, 64<<10)
			if err != nil {
				return err
			}
			if message := str(msg, "error"); message != "" {
				return fmt.Errorf("onAction: %s", message)
			}
			if result, ok := msg["state"].(Node); ok {
				frame.State = result
				return nil
			}
			fields, ok := msg["params"].(Node)
			op := str(msg, "type")
			if !ok || op == "" {
				return errors.New("invalid widget operation")
			}
			if call >= 12 {
				return errors.New("action exceeds 12 operations")
			}
			reply, err := w.reply(op, fields)
			if err != nil {
				return err
			}
			frame.Calls = append(frame.Calls, op)
			if _, err := widgetCall(rt, "orbiStep", reply, 0); err != nil {
				return err
			}
		}
	})
	return frame, err
}

func (w widgetVM) reply(op string, fields Node) (Node, error) {
	if op == "http.fetch" {
		return w.fetch(fields)
	}
	if !slices.Contains(w.widget.Operations, op) {
		return nil, fmt.Errorf("undeclared operation %q", op)
	}
	spec := model.SystemCapabilities[op]
	if spec.Remote {
		in := model.RequestInput{Key: "preview", Type: op, Params: fields, Reason: "Preview"}
		if err := in.Normalize(); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
	}
	for _, key := range spec.Required {
		if fields[key] == nil {
			return nil, fmt.Errorf("%s requires %s", op, key)
		}
	}
	for key := range fields {
		if _, ok := spec.Params[key]; !ok {
			return nil, fmt.Errorf("unknown %s parameter %q", op, key)
		}
	}
	for _, item := range w.fixture.System {
		if item.Type != op || item.Params != nil && !reflect.DeepEqual(item.Params, fields) {
			continue
		}
		if item.Error != "" && len(item.Result) == 0 {
			return Node{"error": item.Error}, nil
		}
		if item.Error == "" && len(item.Result) > 0 && len(item.Result) <= 256<<10 {
			return Node{"result": item.Result}, nil
		}
		return nil, fmt.Errorf("%s fixture requires either error or result (up to 256 KiB)", op)
	}
	return nil, fmt.Errorf("missing offline system response for %s", op)
}

// A standalone View v3 snapshot has no manifest. Validate URL syntax even
// there. Scripts must also name the exact host in the widget definition.
func widgetURL(raw string, widget *core.WidgetInput) (*url.URL, bool) {
	if !strings.HasPrefix(raw, "https://") || !tapurl.Valid(raw) {
		return nil, false
	}
	target, err := url.Parse(raw)
	if err != nil || target.User != nil {
		return nil, false
	}
	host := strings.ToLower(target.Hostname())
	authority := strings.ToLower(target.Host)
	if authority != host && authority != host+":443" {
		return nil, false
	}
	return target, core.ValidWidgetHost(host) && (widget == nil || slices.Contains(widget.Hosts, host))
}

func (w widgetVM) fetch(fields Node) (Node, error) {
	raw := str(fields, "url")
	target, allowed := widgetURL(raw, w.widget)
	if !allowed {
		return nil, errors.New("widget fetch requires HTTPS on a declared host")
	}
	method := str(fields, "method")
	if method == "" {
		method = "GET"
	}
	if !slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE"}, method) {
		return nil, errors.New("unsupported HTTP method")
	}
	headers, _ := fields["headers"].(Node)
	for k, v := range headers {
		text, ok := v.(string)
		if !ok || strings.IndexFunc(text, unicode.IsControl) >= 0 || !slices.Contains([]string{"accept", "content-type", "if-none-match", "if-modified-since"}, strings.ToLower(k)) {
			return nil, errors.New("unsupported widget request header")
		}
	}
	for _, item := range w.fixture.HTTP {
		m := strings.ToUpper(item.Method)
		if m == "" {
			m = "GET"
		}
		if item.URL == raw && m == method {
			status := item.Status
			if status == 0 {
				status = 200
			}
			if status < 100 || status > 599 || len(item.Body) > 256<<10 {
				return nil, errors.New("invalid mock HTTP status or body exceeds 256 KiB")
			}
			return Node{"result": Node{"status": status, "body": item.Body}}, nil
		}
	}
	return nil, fmt.Errorf("missing offline HTTP response for %s %s", method, target.Hostname())
}

// RunWidget returns a v3 surface before any tap and one per simulated action.
// No widget source or mock responses are serialized in the result.
func RunWidget(ctx context.Context, widget core.WidgetInput, fixture WidgetFixture, now time.Time) ([]model.Surface, []WidgetFrame, error) {
	if err := core.ValidateWidgetInput(&widget); err != nil {
		return nil, nil, err
	}
	if len(fixture.Actions) > 12 {
		return nil, nil, errors.New("at most 12 fixture actions")
	}
	if fixture.State == nil {
		fixture.State = Node{}
	}
	if raw, err := json.Marshal(fixture.State); err != nil || len(raw) > 64<<10 {
		return nil, nil, errors.New("fixture.state exceeds 64 KiB")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	code := skills.UI + "\n" + skills.WidgetBridge + "\n" + widget.Source + "\n;void 0"
	compiled, err := moejs.CompileScriptWith("widget.js", code, moejs.CompileOptions{Context: ctx})
	if err != nil {
		return nil, nil, err
	}
	vm := widgetVM{compiled, &widget, &fixture, now.Location()}
	frames := []WidgetFrame{{State: fixture.State}}
	var surfaces []model.Surface
	var views map[string]Node
	for i := 0; i <= len(fixture.Actions); i++ {
		if i != 0 {
			frame, err := vm.act(ctx, frames[i-1].State, fixture.Actions[i-1], views)
			if err != nil {
				return nil, nil, fmt.Errorf("actions[%d]: %w", i-1, err)
			}
			frames = append(frames, frame)
		}
		views, err = vm.render(ctx, frames[i].State)
		if err != nil {
			return nil, nil, fmt.Errorf("step %d: %w", i, err)
		}
		root := views["widgetMedium"]
		view, err := json.Marshal(Node{"version": 3, "root": root, "variants": views})
		if err != nil {
			return nil, nil, err
		}
		stamp := model.FormatMs(now.UnixMilli())
		surfaces = append(surfaces, model.Surface{ID: fmt.Sprintf("widget_%s_%02d", widget.Key, i), Key: &widget.Key, Title: widget.Title,
			Status: "active", Version: 1, Presentations: []string{"widget"}, CreatedAt: stamp, UpdatedAt: stamp, View: view})
	}
	return surfaces, frames, nil
}
