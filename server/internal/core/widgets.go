package core

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
	"github.com/orbipin/orbipin/server/internal/view"
)

type WidgetInput struct {
	model.LocalWidgetDefinition
	Title           string          `json:"title"`
	Key             string          `json:"key"`
	Symbol          string          `json:"symbol"`
	Fallback        json.RawMessage `json:"fallback"`
	ExpectedVersion int             `json:"expectedVersion"`
}

var widgetKey = regexp.MustCompile("^[a-zA-Z0-9_-][a-zA-Z0-9._-]{0,79}$")
var widgetHost = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func ValidWidgetHost(host string) bool {
	return len(host) <= 253 && widgetHost.MatchString(host) &&
		!strings.HasSuffix(host, ".local") && !strings.HasSuffix(host, ".localhost") && !strings.HasSuffix(host, ".internal")
}

// RequiresOfflineWidget also gates rendered links and maps in the preview.
// The server never runs the device's JS to inspect a dynamic render result.
func (in *WidgetInput) RequiresOfflineWidget() bool {
	for _, op := range in.Operations {
		if op == "device.storage" || strings.HasPrefix(op, "health.") || strings.HasPrefix(op, "home.") {
			return true
		}
	}
	return false
}

func (in *WidgetInput) checkPrivateOperations() error {
	if !in.RequiresOfflineWidget() {
		return nil
	}
	if len(in.Hosts) != 0 {
		return apperr.BadRequest("private_widget", "health, home and device.storage widgets cannot declare hosts")
	}
	var domain string
	for _, op := range in.Operations {
		switch op {
		case "device.info", "device.battery", "device.network", "device.storage", "haptics.play":
			continue
		}
		group, _, _ := strings.Cut(op, ".")
		if (group != "home" && group != "health") || (domain != "" && domain != group) {
			return apperr.BadRequest("private_widget", "health, home and device.storage widgets can combine only one of health or home with device status and haptics")
		}
		domain = group
	}
	return nil
}

// Legacy clients can render this before the device approves a widget.
// Validate every branch, including hidden children and unused variants.
func prepareWidgetFallback(raw json.RawMessage) (json.RawMessage, error) {
	prepared, err := view.Prepare(raw)
	if err != nil {
		return nil, apperr.BadRequest("invalid_view", "%v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(prepared, &doc); err != nil {
		return nil, apperr.BadRequest("invalid_view", "%v", err)
	}
	var static func(any) bool
	static = func(value any) bool {
		node, _ := value.(map[string]any)
		switch node["type"] {
		case "hstack", "vstack", "zstack", "grid":
			children, _ := node["children"].([]any)
			for _, child := range children {
				if !static(child) {
					return false
				}
			}
			return true
		case "spacer", "divider", "text", "symbol", "shape", "timer", "date", "progress", "gauge", "sparkline", "badge":
			return true
		case "image":
			source, _ := node["source"].(map[string]any)
			return source["kind"] == "asset"
		default:
			return false
		}
	}
	if doc["onTap"] != nil || !static(doc["root"]) {
		return nil, apperr.BadRequest("invalid_widget_fallback", "fallback must be display-only, without remote images, links or actions")
	}
	variants, _ := doc["variants"].(map[string]any)
	for name, node := range variants {
		if !static(node) {
			return nil, apperr.BadRequest("invalid_widget_fallback", "fallback variant %s must be display-only, without remote images, links or actions", name)
		}
	}
	// Send the same object checked above across decoders, even for duplicate JSON keys.
	return json.Marshal(doc)
}

func checkWidgetData(raw json.RawMessage) error {
	var obj map[string]any
	if len(raw) > 64<<10 || json.Unmarshal(raw, &obj) != nil || obj == nil {
		return apperr.BadRequest("invalid_widget_data", "data must be a JSON object of at most 64 KiB")
	}
	var check func(any, int) bool
	check = func(v any, depth int) bool {
		if depth > 24 {
			return false
		}
		switch x := v.(type) {
		case map[string]any:
			for _, item := range x {
				if !check(item, depth+1) {
					return false
				}
			}
		case []any:
			for _, item := range x {
				if !check(item, depth+1) {
					return false
				}
			}
		}
		return true
	}
	if !check(obj, 0) {
		return apperr.BadRequest("invalid_widget_data", "nesting exceeds 24")
	}
	return nil
}

func (s *Service) GetWidget(id string) (*model.Surface, error) {
	sf, err := s.Store.PresentedSurface(id)
	if errors.Is(err, store.ErrSurfaceNotFound) || err == nil && (sf.LocalWidget == nil || sf.Status != "active" || sf.Removed) {
		return nil, apperr.NotFound("widget_not_found", "widget not found")
	}
	return sf, err
}

// ValidateWidgetInput normalizes the same flat document for the offline
// checker and for writes. The caller checks ownership of the automation.
func ValidateWidgetInput(in *WidgetInput) error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || len([]rune(in.Title)) > 120 {
		return apperr.BadRequest("invalid_title", "title must be 1..120 characters")
	}
	if len(strings.TrimSpace(in.Symbol)) > 80 {
		return apperr.BadRequest("invalid_card", "cardSymbol too long")
	}
	if !widgetKey.MatchString(in.Key) || len(in.Source) > 32768 || !strings.Contains(in.Source, "render") || strings.ContainsRune(in.Source, 0) {
		return apperr.BadRequest("invalid_widget", "supply a stable key and a script up to 32 KiB defining render(ctx)")
	}
	if len(in.Hosts) > 12 || len(in.Operations) > 80 {
		return apperr.BadRequest("invalid_widget", "too many hosts or operations")
	}
	for i, h := range in.Hosts {
		h = strings.ToLower(h)
		if !ValidWidgetHost(h) || slices.Contains(in.Hosts[:i], h) {
			return apperr.BadRequest("invalid_host", "expected unique public HTTPS hostnames")
		}
		in.Hosts[i] = h
	}
	for i, op := range in.Operations {
		if !model.SystemCapabilities[op].Local || slices.Contains(in.Operations[:i], op) {
			return apperr.BadRequest("invalid_operation", "unsupported or duplicate local operation %q", op)
		}
	}
	if err := in.checkPrivateOperations(); err != nil {
		return err
	}
	if len(in.Data) == 0 {
		in.Data = json.RawMessage("{}")
	}
	if err := checkWidgetData(in.Data); err != nil {
		return err
	}
	if in.Hosts == nil {
		in.Hosts = []string{}
	}
	if in.Operations == nil {
		in.Operations = []string{}
	}
	if len(in.Fallback) == 0 {
		in.Fallback = mustJSON(map[string]any{"version": 2, "root": map[string]any{"type": "text", "text": in.Title}})
	}
	prepared, err := prepareWidgetFallback(in.Fallback)
	if err != nil {
		return err
	}
	in.Fallback = prepared
	return nil
}

func (s *Service) SaveWidget(id string, in WidgetInput) (*model.Surface, error) {
	b := s.newSurfaceBatch("")
	var old *model.Surface
	if id != "" {
		var err error
		old, err = s.GetWidget(id)
		if err != nil {
			return nil, err
		}
		if old.Version != in.ExpectedVersion {
			return nil, apperr.Conflict("widget_changed", "refresh the widget and supply its current expectedVersion")
		}
		if in.Key == "" {
			in.Key = *old.Key
		}
		if in.Key != *old.Key {
			return nil, apperr.Conflict("invalid_key", "key cannot change")
		}
		if len(in.Data) == 0 {
			in.Data = old.LocalWidget.Data
		}
	}
	if err := ValidateWidgetInput(&in); err != nil {
		return nil, err
	}
	if in.AutomationID != "" {
		if _, err := s.Store.GetProgramDetail(in.AutomationID); err != nil {
			if errors.Is(err, store.ErrProgramNotFound) {
				return nil, apperr.NotFound("automation_not_found", "automation not found")
			}
			return nil, err
		}
	}
	input := model.SurfaceInput{Key: &in.Key, Title: &in.Title, CardSymbol: &in.Symbol, View: in.Fallback}
	var sf *model.Surface
	var err error
	if old == nil {
		sf, err = b.Publish(input)
		if err == nil && sf.Version != 1 {
			return nil, apperr.Conflict("duplicate_key", "key already in use")
		}
	} else {
		old.LocalWidget = nil
		sf, err = b.write(*old, input, false)
	}
	if err != nil {
		return nil, err
	}
	sf.LocalWidget = &in.LocalWidgetDefinition
	b.changes[0].Surface = *sf
	return s.finishSurface(b, sf, nil)
}

// The automation has a write-only handle to one field. It never owns the
// underlying widget and cannot discover its script, permissions or local state.
func (b *surfaceBatch) updateWidget(key string, data json.RawMessage) (*model.Surface, error) {
	if err := checkWidgetData(data); err != nil {
		return nil, err
	}
	sf, err := b.data.FindSurface(nil, key)
	if err != nil {
		return nil, err
	}
	if sf == nil || sf.LocalWidget == nil || sf.Status != "active" || (b.owner != "" && sf.LocalWidget.AutomationID != b.owner) {
		return nil, store.ErrSurfaceNotFound
	}
	if i, ok := b.staged[sf.ID]; ok {
		copy := b.changes[i].Surface
		sf = &copy
	}
	def := *sf.LocalWidget
	def.Data = data
	sf.LocalWidget = &def
	sf.Version++
	sf.UpdatedAt = model.FormatMs(b.now())
	return b.stage(*sf)
}

func (s *Service) SetWidgetData(id string, data json.RawMessage) (*model.Surface, error) {
	sf, err := s.GetWidget(id)
	if err != nil {
		return nil, err
	}
	b := s.newSurfaceBatch("")
	updated, err := b.updateWidget(*sf.Key, data)
	if err == nil && updated.ID != id {
		return nil, apperr.Conflict("widget_changed", "widget replaced")
	}
	return s.finishSurface(b, updated, err)
}
