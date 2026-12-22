package preview

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/orbipin/orbipin/server/internal/core"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/tapurl"
)

var widgetFamilies = []struct {
	name   string
	target Target
}{
	{"medium", Target{"widgetMedium", "Widget Medium", 360, 170, 16, 24, false, nil}},
	{"small", Target{"widgetSmall", "Widget Small", 170, 170, 15, 24, false, nil}},
	{"large", Target{"widgetLarge", "Widget Large", 360, 376, 16, 26, false, nil}},
	{"extraLarge", Target{"widgetExtraLarge", "Widget XL", 720, 344, 18, 28, false, nil}},
	{"circular", Target{"lockScreenCircular", "Lock Circular", 80, 80, 12, 40, false, nil}},
	{"rectangular", Target{"lockScreenRectangular", "Lock Rectangular", 170, 78, 8, 15, false, nil}},
	{"inline", Target{"lockScreenInline", "Lock Inline", 288, 36, 6, 18, false, nil}},
	{"menuBar", Target{"menuBar", "Menu Bar", 310, 32, 4, 7, false, nil}},
	{"detail", Target{"detail", "App Detail", 390, 760, 16, 24, false, nil}},
}

func IsWidgetView(data []byte) bool {
	var doc struct {
		Version int `json:"version"`
	}
	return json.Unmarshal(data, &doc) == nil && doc.Version == 3
}

func widgetTargets(sf model.Surface) ([]Target, error) {
	var doc struct {
		Root     Node            `json:"root"`
		Variants map[string]Node `json:"variants"`
	}
	if err := json.Unmarshal(sf.View, &doc); err != nil {
		return nil, err
	}
	if _, err := checkTree(doc.Root, false, nil); err != nil {
		return nil, err
	}
	var targets []Target
	for _, f := range widgetFamilies {
		target := f.target
		root, ok := doc.Variants[target.Key]
		if f.name != target.Key && ok {
			if _, exists := doc.Variants[f.name]; exists {
				return nil, fmt.Errorf("duplicate %s variant", f.name)
			}
		}
		if !ok {
			root, ok = doc.Variants[f.name]
		}
		if !ok {
			if f.name == "detail" {
				continue
			}
			root = doc.Root
		}
		var err error
		target.Root, err = checkTree(root, f.name == "detail", nil)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.name, err)
		}
		if f.name == "inline" {
			target.Root = inlineSummary(target.Root, sf.Title)
		}
		targets = append(targets, target)
		delete(doc.Variants, f.name)
		delete(doc.Variants, target.Key)
	}
	if len(doc.Variants) != 0 {
		return nil, errors.New("unrecognized View v3 variant")
	}
	return targets, nil
}

// Normalize a bounded, typed subset to the same boxes used by the offline
// painter. Never treat a script's output as trusted layout input.
func checkTree(root Node, detail bool, widget *core.WidgetInput) (Node, error) {
	count, points := 0, 0
	offline := widget != nil && widget.RequiresOfflineWidget()
	maxNodes, maxBytes := 768, 128<<10
	if detail {
		maxNodes, maxBytes = 1536, 256<<10
	}
	raw, err := json.Marshal(root)
	if err != nil || len(raw) > maxBytes {
		return nil, fmt.Errorf("tree exceeds %d bytes", maxBytes)
	}
	var visit func(Node, int) (Node, error)
	visit = func(n Node, depth int) (Node, error) {
		count++
		if count > maxNodes || depth > 20 {
			return nil, errors.New("view exceeds node or depth limit")
		}
		kind := str(n, "type")
		background, _ := n["background"].(Node)
		_, hasImage := background["image"]
		if offline && (kind == "image" || kind == "link" || kind == "map" || hasImage) {
			return nil, errors.New("health, home and device.storage widgets cannot render links, images or maps")
		}
		if kind == "link" && !tapurl.Valid(str(n, "url")) {
			return nil, errors.New("invalid widget link URL")
		}
		if kind == "image" {
			if _, ok := widgetURL(str(n, "url"), widget); !ok {
				return nil, errors.New("image requires an HTTPS URL on a declared host")
			}
		}
		if hasImage {
			if _, ok := widgetURL(str(background, "image"), widget); !ok {
				return nil, errors.New("background.image requires an HTTPS URL on a declared host")
			}
		}
		out := Node{"type": kind, "align": str(n, "alignment")}
		for _, key := range []string{"text", "label", "style", "color", "background", "name", "weight", "disabled", "value", "symbol", "actionId", "opacity"} {
			if value, ok := n[key]; ok {
				out[key] = value
			}
		}
		for _, name := range []string{"gap", "width", "height", "minWidth", "minHeight", "maxWidth", "maxHeight", "columns", "font", "lineLimit", "padding", "cornerRadius"} {
			if v, ok := n[name].(float64); ok && (v < 0 || v > 4096) {
				return nil, fmt.Errorf("%s.%s outside layout limits", kind, name)
			}
		}
		frame := Node{}
		for _, key := range []string{"width", "height", "minWidth", "minHeight", "maxWidth", "maxHeight"} {
			if v, ok := n[key].(float64); ok {
				frame[key] = v
			}
		}
		if n["maxHeight"] == "fill" && frame["height"] == nil {
			frame["height"] = "fill"
		}
		if (n["fill"] == true || n["maxWidth"] == "fill") && frame["width"] == nil {
			frame["width"] = "fill"
		}
		out["frame"] = frame
		out["maxLines"] = float64(max(1, min(100, number(n, "lineLimit", 4))))
		out["gap"] = float64(min(96, number(n, "gap", 6)))
		out["padding"] = float64(number(n, "padding", 0))
		if v, ok := n["font"].(float64); ok {
			out["font"] = min(120.0, max(6.0, v))
		}
		if v, ok := n["cornerRadius"].(float64); ok {
			out["cornerRadius"] = v
		}
		if action, exists := n["actionId"]; exists {
			if id, ok := action.(string); !ok || strings.TrimSpace(id) == "" || len([]rune(id)) > 100 {
				return nil, errors.New("invalid widget actionId")
			}
		} else if kind == "button" || kind == "toggle" {
			return nil, fmt.Errorf("%s is missing actionId", kind)
		}
		var arguments map[string]string
		if raw, exists := n["params"]; exists {
			params, ok := raw.(Node)
			encoded, _ := json.Marshal(raw)
			if !ok || len(encoded) > 2048 {
				return nil, errors.New("expected small string params")
			}
			arguments = make(map[string]string, len(params))
			for key, v := range params {
				value, ok := v.(string)
				if !ok {
					return nil, errors.New("widget params must be strings")
				}
				arguments[key] = value
			}
		}
		if action := str(n, "actionId"); strings.HasPrefix(action, cloudPrefix) {
			if err := checkCloudAction(widget, action, arguments); err != nil {
				return nil, err
			}
		}
		var children []any
		if raw, exists := n["children"]; exists {
			kids, ok := raw.([]any)
			if !ok {
				return nil, errors.New("invalid children")
			}
			seen := map[string]bool{}
			for _, kid := range kids {
				child, ok := kid.(Node)
				if !ok {
					return nil, errors.New("expected a child object")
				}
				if id := child["id"]; id != nil {
					key := fmt.Sprint(id)
					if seen[key] {
						return nil, errors.New("duplicate sibling ID")
					}
					seen[key] = true
				}
				mapped, err := visit(child, depth+1)
				if err != nil {
					return nil, err
				}
				children = append(children, mapped)
			}
		}
		// Hidden chart data and commands still count against the layout budget.
		for _, key := range []string{"values", "commands"} {
			if raw, exists := n[key]; exists {
				items, ok := raw.([]any)
				points += len(items)
				if !ok || points > 2048 {
					return nil, errors.New("expected arrays within the combined chart budget of 2048 points and drawing commands")
				}
				if key == "commands" && len(items) > 512 {
					return nil, errors.New("expected up to 512 drawing commands per canvas or path")
				}
			}
		}
		if n["skeleton"] == true {
			kind = "skeleton"
		}
		switch kind {
		case "vstack", "hstack", "zstack", "grid", "wrap", "group", "scrollview", "list", "section", "form":
			switch kind {
			case "grid":
				out["columns"] = float64(max(1, min(64, number(n, "columns", 2))))
			case "vstack", "hstack", "zstack":
			case "wrap":
				out["type"] = "hstack"
				out["approximation"] = "Wrap is approximated as one row"
			default:
				out["type"] = "vstack"
			}
			if name := str(n, "title"); name != "" {
				children = append([]any{Node{"type": "text", "style": "headline", "weight": "semibold", "text": name}}, children...)
			}
			out["children"] = children
		case "text", "badge", "symbol", "link", "spacer", "divider", "progress", "gauge":
		case "image":
			if frame["width"] == nil {
				frame["width"] = float64(48)
			}
			if frame["height"] == nil {
				frame["height"] = float64(48)
			}
		case "richtext", "markdown", "alert", "toast":
			out["type"] = "text"
			out["approximation"] = "Rich text and overlays use plain text"
		case "button":
			if len(children) > 0 {
				out["type"] = "hstack"
				out["children"] = children
				out["approximation"] = "Custom button chrome is approximated"
			}
		case "toggle":
			out["isOn"] = n["value"] == true
		case "datetext":
			out["type"] = "date"
			out["format"] = str(n, "style")
			out["date"] = n["value"]
		case "timer":
			out["target"] = n["value"]
		case "ring":
			out["type"] = "gauge"
		case "line", "bar", "area", "pie", "heatmap":
			values, ok := n["values"].([]any)
			if !ok {
				return nil, fmt.Errorf("missing %s values", kind)
			}
			for _, raw := range values {
				if value, ok := raw.(float64); !ok || math.Abs(value) > 1e100 {
					return nil, errors.New("expected finite chart values")
				}
			}
			out["type"] = "sparkline"
			out["values"] = values
			out["plot"] = kind
			if frame["height"] == nil {
				frame["height"] = float64(72)
			}
			if kind == "heatmap" {
				out["columns"] = float64(max(1, min(128, number(n, "columns", 14))))
				out["gap"] = float64(number(n, "gap", 2))
			}
		case "canvas", "path":
			commands, ok := n["commands"].([]any)
			if !ok {
				return nil, fmt.Errorf("missing %s commands", kind)
			}
			for i, item := range commands {
				cmd, _ := item.(Node)
				switch str(cmd, "op") {
				case "move", "line", "curve", "rect", "ellipse", "close", "fill", "stroke":
				default:
					return nil, fmt.Errorf("%s.commands[%d] requires a supported drawing op", kind, i)
				}
				for _, field := range []string{"x", "y", "x1", "y1", "x2", "y2", "width", "height"} {
					if raw, exists := cmd[field]; exists {
						if value, ok := raw.(float64); !ok || math.IsInf(value, 0) || math.IsNaN(value) {
							return nil, fmt.Errorf("%s.commands[%d].%s must be a finite number", kind, i, field)
						}
					}
				}
			}
			out["commands"] = commands
		case "shape", "skeleton", "loading", "map":
			// Keep the widget paint rules distinct from View v2 shapes.
			out["type"] = "widgetShape"
			out["kind"] = str(n, "name")
			if _, ok := frame["width"]; !ok {
				frame["width"] = "fill"
			}
			if _, ok := frame["height"]; !ok {
				frame["height"] = float64(32)
			}
			if kind != "shape" {
				out["kind"] = "roundedRectangle"
				out["color"] = "muted"
				out["opacity"] = 0.2
				out["approximation"] = kind + " uses a static placeholder"
			}
		case "menu", "stepper", "textfield", "texteditor", "securefield", "numberfield", "picker", "datepicker", "slider", "colorpicker", "segmentedcontrol", "calendar", "imagepicker":
			out["type"] = "button"
			if kind == "securefield" {
				out["label"] = str(n, "label") + " ••••"
			} else if n["value"] != nil {
				out["label"] = str(n, "label") + "  " + fmt.Sprint(n["value"])
			}
			out["approximation"] = "Native input and menu controls use static labels"
		default:
			return nil, fmt.Errorf("unknown node type %q", kind)
		}
		if n["clip"] == "capsule" || n["cornerRadius"] == "full" || n["clip"] == "circle" {
			out["cornerRadius"] = float64(2048)
		}
		if kind == "text" && n["label"] != nil {
			out["text"] = str(n, "label")
		}
		if n["rotation"] != nil || n["offset"] != nil || n["scale"] != nil || n["shadow"] != nil || n["border"] != nil {
			out["approximation"] = "Transforms, borders and shadows are not shown"
		}
		if _, ok := n["padding"].(Node); ok {
			out["approximation"] = "Edge-specific padding is not shown"
		}
		return out, nil
	}
	return visit(root, 0)
}
