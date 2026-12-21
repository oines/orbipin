package view

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/tapurl"
)

const (
	ViewVersion          = 2
	MaxViewBytes         = 32 * 1024
	MaxLiveActivityBytes = 4096
	MaxNodes             = 256
	MaxDepth             = 12
	MaxChildren          = 24
	MaxDataKeys          = 32
	MaxDataString        = 512
	MaxDataArray         = 60
	MaxConditionDepth    = 4
	MaxConditionGroup    = 8
	MaxConditionLeaves   = 16
	MaxFramePoints       = 400
)

type SizeError struct {
	Bytes int
	Limit int
	Kind  string
}

func (e *SizeError) Error() string {
	return fmt.Sprintf("%s is %d bytes, exceeds %d byte limit", e.Kind, e.Bytes, e.Limit)
}

var variantNames = map[string]bool{
	"widgetSmall": true, "widgetMedium": true, "widgetLarge": true, "widgetExtraLarge": true,
	"lockScreen": true, "lockScreenCircular": true, "lockScreenRectangular": true, "lockScreenInline": true,
	"islandMinimal": true, "islandCompactLeading": true, "islandCompactTrailing": true,
	"islandExpandedLeading": true, "islandExpandedTrailing": true, "islandExpandedCenter": true, "islandExpandedBottom": true,
	"menuBar": true,
}

var liveActivityVariantNames = []string{
	"lockScreen",
	"islandMinimal", "islandCompactLeading", "islandCompactTrailing",
	"islandExpandedLeading", "islandExpandedTrailing", "islandExpandedCenter", "islandExpandedBottom",
}

var colors = map[string]bool{
	"text": true, "muted": true, "brand": true, "accent": true, "success": true, "warning": true, "danger": true,
}
var textStyles = map[string]bool{
	"largeTitle": true, "title": true, "headline": true, "subheadline": true, "body": true,
	"callout": true, "footnote": true, "caption": true, "code": true,
}
var weights = map[string]bool{"regular": true, "medium": true, "semibold": true, "bold": true}
var designs = map[string]bool{"default": true, "rounded": true, "serif": true, "monospaced": true}
var aligns = map[string]bool{"leading": true, "center": true, "trailing": true}
var hStackAligns = map[string]bool{"top": true, "center": true, "bottom": true}
var zStackAligns = map[string]bool{
	"topLeading": true, "top": true, "topTrailing": true,
	"leading": true, "center": true, "trailing": true,
	"bottomLeading": true, "bottom": true, "bottomTrailing": true,
}
var tones = map[string]bool{"neutral": true, "brand": true, "success": true, "warning": true, "danger": true}
var symbolSizes = map[string]bool{"small": true, "medium": true, "large": true}
var buttonStyles = map[string]bool{"primary": true, "secondary": true, "plain": true}
var gaugeStyles = map[string]bool{"circular": true, "linear": true}
var sparklineStyles = map[string]bool{"line": true, "bar": true}
var timerDirections = map[string]bool{"down": true, "up": true}
var dateFormats = map[string]bool{"time": true, "date": true, "relative": true, "offset": true}
var imageKinds = map[string]bool{"url": true, "asset": true}
var imageFits = map[string]bool{"fit": true, "fill": true}
var imageRadii = map[string]bool{"none": true, "small": true, "medium": true, "large": true, "full": true}
var shapeKinds = map[string]bool{"rectangle": true, "roundedRectangle": true, "circle": true, "capsule": true}
var shapeRadii = map[string]bool{"small": true, "medium": true, "large": true}
var spacings = map[int]bool{0: true, 4: true, 8: true, 12: true, 16: true, 20: true, 24: true}
var conditionOps = map[string]bool{
	"truthy": true, "exists": true, "eq": true, "ne": true,
	"gt": true, "gte": true, "lt": true, "lte": true,
}
var imageURLSchemes = map[string]bool{
	"https": true, "http": true, "orbipin": true, "mailto": true, "tel": true,
}

var dataKeyRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,31}$`)
var assetNameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)

// Prepare checks the View document against the View protocol (version 2).
func Prepare(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("view is required")
	}
	if len(raw) > MaxViewBytes {
		return nil, fmt.Errorf("view is %d bytes, exceeds %d byte limit", len(raw), MaxViewBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("view must be a JSON object: %v", err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("view must be one JSON object")
	}
	changed, err := normalizeTaps(doc)
	if err != nil {
		return nil, err
	}
	if err := validateDocument(doc); err != nil {
		return nil, err
	}
	if !changed {
		return raw, nil
	}
	out, err := json.Marshal(doc)
	if len(out) > MaxViewBytes {
		return nil, fmt.Errorf("normalized view exceeds %d bytes", MaxViewBytes)
	}
	return out, err
}

func validateDocument(doc map[string]any) error {
	for k := range doc {
		if k != "version" && k != "data" && k != "root" && k != "variants" && k != "onTap" {
			return fmt.Errorf("unknown view field %q", k)
		}
	}
	if v, ok := doc["version"]; !ok || !isNumberEq(v, ViewVersion) {
		return fmt.Errorf("view.version must be %d", ViewVersion)
	}
	data := map[string]any{}
	if d, ok := doc["data"]; ok && d != nil {
		dm, ok := d.(map[string]any)
		if !ok {
			return fmt.Errorf("view.data must be an object")
		}
		if err := validateData(dm); err != nil {
			return err
		}
		data = dm
	}
	if tap, found := doc["onTap"]; found {
		fields, ok := tap.(map[string]any)
		if !ok {
			return fmt.Errorf("view.onTap must be an object")
		}
		if err := validateTap(fields, data); err != nil {
			return fmt.Errorf("view.onTap: %w", err)
		}
	}
	root, ok := doc["root"]
	if !ok {
		return fmt.Errorf("view.root is required")
	}
	nodes := 0
	if err := validateNode(root, data, 0, true, &nodes); err != nil {
		return err
	}
	if variants, ok := doc["variants"]; ok && variants != nil {
		vm, ok := variants.(map[string]any)
		if !ok {
			return fmt.Errorf("view.variants must be an object")
		}
		for name, node := range vm {
			if !variantNames[name] {
				return fmt.Errorf("unknown view variant %q", name)
			}
			if err := validateNode(node, data, 0, true, &nodes); err != nil {
				return fmt.Errorf("variants.%s: %v", name, err)
			}
		}
	}
	return nil
}

func validateData(data map[string]any) error {
	if len(data) > MaxDataKeys {
		return fmt.Errorf("view.data exceeds %d keys", MaxDataKeys)
	}
	for key, val := range data {
		if !dataKeyRe.MatchString(key) {
			return fmt.Errorf("view.data key %q is invalid", key)
		}
		switch v := val.(type) {
		case string:
			if len([]rune(v)) > MaxDataString {
				return fmt.Errorf("view.data.%s exceeds %d chars", key, MaxDataString)
			}
		case bool:
		case json.Number:
			if _, ok := finiteNumber(v, -1e9, 1e9); !ok {
				return fmt.Errorf("view.data.%s must be a finite number", key)
			}
		case []any:
			if len(v) > MaxDataArray {
				return fmt.Errorf("view.data.%s exceeds %d numbers", key, MaxDataArray)
			}
			for i, item := range v {
				num, ok := item.(json.Number)
				if !ok {
					return fmt.Errorf("view.data.%s[%d] must be a number", key, i)
				}
				if _, ok := finiteNumber(num, -1e9, 1e9); !ok {
					return fmt.Errorf("view.data.%s[%d] must be a finite number", key, i)
				}
			}
		default:
			return fmt.Errorf("view.data.%s must be a string, number, boolean or number array", key)
		}
	}
	return nil
}

func validateNode(n any, data map[string]any, depth int, isRoot bool, nodes *int) error {
	if depth > MaxDepth {
		return fmt.Errorf("view nesting exceeds depth %d", MaxDepth)
	}
	*nodes++
	if *nodes > MaxNodes {
		return fmt.Errorf("view contains more than %d nodes", MaxNodes)
	}
	m, ok := n.(map[string]any)
	if !ok {
		return fmt.Errorf("node must be an object")
	}
	t, ok := m["type"].(string)
	if !ok {
		return fmt.Errorf("node.type is required")
	}
	allowed, known := allowedKeySets[t]
	if !known {
		return fmt.Errorf("unsupported node type %q", t)
	}
	if err := checkAllowed(m, allowed, t); err != nil {
		return err
	}
	if when, ok := m["when"]; ok {
		if isRoot {
			return fmt.Errorf("%s.when is not allowed on a root node", t)
		}
		leaves := 0
		if err := validateCondition(when, data, 1, &leaves); err != nil {
			return fmt.Errorf("%s.when: %v", t, err)
		}
	}
	if f, ok := m["frame"]; ok {
		if err := validateFrame(f, t); err != nil {
			return err
		}
	} else if t == "image" || t == "shape" {
		return fmt.Errorf("%s.frame is required with width and height", t)
	}
	if p, ok := m["padding"]; ok {
		if err := checkSpacing(fmt.Sprintf("%s.padding", t), p); err != nil {
			return err
		}
	}

	// Resolve $ref placeholders for value/style fields before type validation.
	resolved := make(map[string]any, len(m))
	for k, v := range m {
		if k == "type" || k == "children" || k == "when" || k == "frame" || k == "padding" {
			resolved[k] = v
			continue
		}
		rv, err := resolveValue(v, data)
		if err != nil {
			return fmt.Errorf("%s.%s: %v", t, k, err)
		}
		resolved[k] = rv
	}

	switch t {
	case "spacer":
		if v, ok := m["minLength"]; ok {
			iv, ok := intInRange(v, 0, 200)
			if !ok {
				return fmt.Errorf("spacer.minLength must be an integer 0..200")
			}
			_ = iv
		}
	case "divider":
	case "hstack":
		if err := checkGap("hstack.gap", m["gap"]); err != nil {
			return err
		}
		if v, ok := m["align"]; ok {
			if err := checkEnum("hstack.align", v, hStackAligns); err != nil {
				return err
			}
		}
		if err := validateChildren(m, data, depth, nodes); err != nil {
			return err
		}
	case "vstack":
		if err := checkGap("vstack.gap", m["gap"]); err != nil {
			return err
		}
		if v, ok := m["align"]; ok {
			if err := checkEnum("vstack.align", v, aligns); err != nil {
				return err
			}
		}
		if err := validateChildren(m, data, depth, nodes); err != nil {
			return err
		}
	case "zstack":
		if v, ok := m["align"]; ok {
			if err := checkEnum("zstack.align", v, zStackAligns); err != nil {
				return err
			}
		}
		if err := validateChildren(m, data, depth, nodes); err != nil {
			return err
		}
	case "grid":
		if err := checkGap("grid.gap", m["gap"]); err != nil {
			return err
		}
		if v, ok := m["align"]; ok {
			if err := checkEnum("grid.align", v, aligns); err != nil {
				return err
			}
		}
		if v, ok := m["columns"]; ok {
			if _, ok := intInRange(v, 1, 4); !ok {
				return fmt.Errorf("grid.columns must be an integer 1..4")
			}
		}
		if err := validateChildren(m, data, depth, nodes); err != nil {
			return err
		}
	case "text":
		if err := checkString("text.text", resolved["text"], 1, 240, true); err != nil {
			return err
		}
		if err := checkOptionalEnum("text.style", resolved["style"], textStyles); err != nil {
			return err
		}
		if err := checkOptionalEnum("text.weight", resolved["weight"], weights); err != nil {
			return err
		}
		if err := checkOptionalEnum("text.design", resolved["design"], designs); err != nil {
			return err
		}
		if err := checkOptionalEnum("text.color", resolved["color"], colors); err != nil {
			return err
		}
		if err := checkOptionalEnum("text.align", m["align"], aligns); err != nil {
			return err
		}
		if v, ok := m["maxLines"]; ok {
			if _, ok := intInRange(v, 1, 4); !ok {
				return fmt.Errorf("text.maxLines must be an integer 1..4")
			}
		}
	case "symbol":
		if err := checkString("symbol.name", resolved["name"], 1, 80, true); err != nil {
			return err
		}
		if err := checkOptionalEnum("symbol.size", resolved["size"], symbolSizes); err != nil {
			return err
		}
		if err := checkOptionalEnum("symbol.weight", resolved["weight"], weights); err != nil {
			return err
		}
		if err := checkOptionalEnum("symbol.color", resolved["color"], colors); err != nil {
			return err
		}
	case "image":
		if err := validateImageSource(resolved["source"]); err != nil {
			return err
		}
		if err := checkOptionalEnum("image.fit", m["fit"], imageFits); err != nil {
			return err
		}
		if err := checkOptionalEnum("image.cornerRadius", m["cornerRadius"], imageRadii); err != nil {
			return err
		}
		if v, ok := resolved["alt"]; ok {
			if err := checkString("image.alt", v, 1, 80, false); err != nil {
				return err
			}
		}
	case "shape":
		if err := checkOptionalEnum("shape.kind", m["kind"], shapeKinds); err != nil {
			return err
		}
		if err := checkOptionalEnum("shape.color", resolved["color"], colors); err != nil {
			return err
		}
		if err := checkOptionalEnum("shape.cornerRadius", m["cornerRadius"], shapeRadii); err != nil {
			return err
		}
		if v, ok := resolved["opacity"]; ok {
			f, ok := numberInRange(v, 0.05, 1)
			if !ok {
				return fmt.Errorf("shape.opacity must be between 0.05 and 1")
			}
			_ = f
		}
	case "timer":
		if err := checkTimestamp("timer.target", resolved["target"]); err != nil {
			return err
		}
		if err := checkOptionalEnum("timer.direction", resolved["direction"], timerDirections); err != nil {
			return err
		}
		if err := checkTypography("timer", resolved); err != nil {
			return err
		}
	case "date":
		if err := checkTimestamp("date.date", resolved["date"]); err != nil {
			return err
		}
		if err := checkOptionalEnum("date.format", resolved["format"], dateFormats); err != nil {
			return err
		}
		if err := checkTypography("date", resolved); err != nil {
			return err
		}
	case "progress":
		if err := checkUnit("progress.value", resolved["value"]); err != nil {
			return err
		}
		if err := checkOptionalEnum("progress.color", resolved["color"], colors); err != nil {
			return err
		}
	case "gauge":
		if err := checkUnit("gauge.value", resolved["value"]); err != nil {
			return err
		}
		if err := checkOptionalEnum("gauge.style", resolved["style"], gaugeStyles); err != nil {
			return err
		}
		if err := checkOptionalEnum("gauge.color", resolved["color"], colors); err != nil {
			return err
		}
	case "sparkline":
		if err := checkNumbers("sparkline.values", resolved["values"], 1, MaxDataArray); err != nil {
			return err
		}
		if err := checkOptionalEnum("sparkline.style", resolved["style"], sparklineStyles); err != nil {
			return err
		}
		if err := checkOptionalEnum("sparkline.color", resolved["color"], colors); err != nil {
			return err
		}
	case "badge":
		if err := checkString("badge.text", resolved["text"], 1, 40, true); err != nil {
			return err
		}
		if err := checkOptionalEnum("badge.tone", resolved["tone"], tones); err != nil {
			return err
		}
	case "button":
		if err := checkString("button.label", resolved["label"], 1, 40, true); err != nil {
			return err
		}
		if err := checkActionId("button.actionId", resolved["actionId"]); err != nil {
			return err
		}
		if err := checkOptionalEnum("button.style", resolved["style"], buttonStyles); err != nil {
			return err
		}
		if v, ok := resolved["symbol"]; ok {
			if err := checkString("button.symbol", v, 1, 80, false); err != nil {
				return err
			}
		}
		if v, ok := resolved["disabled"]; ok {
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("button.disabled must be a boolean")
			}
		}
		if err := checkParams(resolved["params"]); err != nil {
			return err
		}
	case "toggle":
		if err := checkString("toggle.label", resolved["label"], 1, 40, true); err != nil {
			return err
		}
		if _, ok := resolved["isOn"].(bool); !ok {
			return fmt.Errorf("toggle.isOn must be a boolean")
		}
		if err := checkActionId("toggle.actionId", resolved["actionId"]); err != nil {
			return err
		}
		if err := checkParams(resolved["params"]); err != nil {
			return err
		}
		if v, ok := resolved["symbol"]; ok {
			if err := checkString("toggle.symbol", v, 1, 80, false); err != nil {
				return err
			}
		}
	case "link":
		if err := checkString("link.label", resolved["label"], 1, 40, true); err != nil {
			return err
		}
		if err := checkOptionalEnum("link.style", resolved["style"], buttonStyles); err != nil {
			return err
		}
		if err := checkTapURL("link.url", resolved["url"]); err != nil {
			return err
		}
		if v, ok := resolved["symbol"]; ok {
			if err := checkString("link.symbol", v, 1, 80, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateChildren(m map[string]any, data map[string]any, depth int, nodes *int) error {
	children, ok := m["children"].([]any)
	if !ok {
		return fmt.Errorf("%s.children must be an array", m["type"])
	}
	if len(children) > MaxChildren {
		return fmt.Errorf("%s.children exceeds %d items", m["type"], MaxChildren)
	}
	for i, c := range children {
		if err := validateNode(c, data, depth+1, false, nodes); err != nil {
			return fmt.Errorf("children[%d]: %v", i, err)
		}
	}
	return nil
}

func checkTypography(prefix string, m map[string]any) error {
	if err := checkOptionalEnum(prefix+".style", m["style"], textStyles); err != nil {
		return err
	}
	if err := checkOptionalEnum(prefix+".weight", m["weight"], weights); err != nil {
		return err
	}
	if err := checkOptionalEnum(prefix+".design", m["design"], designs); err != nil {
		return err
	}
	if err := checkOptionalEnum(prefix+".color", m["color"], colors); err != nil {
		return err
	}
	return nil
}

var allowedKeySets = map[string]map[string]bool{
	"hstack":    {"type": true, "gap": true, "align": true, "children": true, "frame": true, "padding": true, "when": true},
	"vstack":    {"type": true, "gap": true, "align": true, "children": true, "frame": true, "padding": true, "when": true},
	"zstack":    {"type": true, "align": true, "children": true, "frame": true, "padding": true, "when": true},
	"grid":      {"type": true, "columns": true, "gap": true, "align": true, "children": true, "frame": true, "padding": true, "when": true},
	"spacer":    {"type": true, "minLength": true, "frame": true, "padding": true, "when": true},
	"divider":   {"type": true, "frame": true, "padding": true, "when": true},
	"text":      {"type": true, "text": true, "style": true, "weight": true, "design": true, "color": true, "align": true, "maxLines": true, "frame": true, "padding": true, "when": true},
	"symbol":    {"type": true, "name": true, "size": true, "weight": true, "color": true, "frame": true, "padding": true, "when": true},
	"image":     {"type": true, "source": true, "fit": true, "cornerRadius": true, "alt": true, "frame": true, "padding": true, "when": true},
	"shape":     {"type": true, "kind": true, "color": true, "opacity": true, "cornerRadius": true, "frame": true, "padding": true, "when": true},
	"timer":     {"type": true, "target": true, "direction": true, "style": true, "weight": true, "design": true, "color": true, "frame": true, "padding": true, "when": true},
	"date":      {"type": true, "date": true, "format": true, "style": true, "weight": true, "design": true, "color": true, "frame": true, "padding": true, "when": true},
	"progress":  {"type": true, "value": true, "color": true, "frame": true, "padding": true, "when": true},
	"gauge":     {"type": true, "value": true, "style": true, "color": true, "frame": true, "padding": true, "when": true},
	"sparkline": {"type": true, "values": true, "style": true, "color": true, "frame": true, "padding": true, "when": true},
	"badge":     {"type": true, "text": true, "tone": true, "frame": true, "padding": true, "when": true},
	"button":    {"type": true, "label": true, "actionId": true, "params": true, "style": true, "symbol": true, "disabled": true, "frame": true, "padding": true, "when": true},
	"toggle":    {"type": true, "label": true, "isOn": true, "actionId": true, "params": true, "symbol": true, "frame": true, "padding": true, "when": true},
	"link":      {"type": true, "label": true, "url": true, "symbol": true, "style": true, "frame": true, "padding": true, "when": true},
}

func checkAllowed(m map[string]any, allowed map[string]bool, nodeType string) error {
	for k := range m {
		if !allowed[k] {
			return fmt.Errorf("%s has unsupported field %q", nodeType, k)
		}
	}
	return nil
}

func resolveValue(v any, data map[string]any) (any, error) {
	switch x := v.(type) {
	case map[string]any:
		if ref, ok := x["$ref"]; ok && len(x) == 1 {
			key, ok := ref.(string)
			if !ok || !dataKeyRe.MatchString(key) {
				return nil, fmt.Errorf("$ref must be a valid data key")
			}
			val, found := data[key]
			if !found {
				return nil, fmt.Errorf("$ref %q not found in view.data", key)
			}
			return val, nil
		}
		out := make(map[string]any, len(x))
		for k, vv := range x {
			rv, err := resolveValue(vv, data)
			if err != nil {
				return nil, err
			}
			out[k] = rv
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, vv := range x {
			rv, err := resolveValue(vv, data)
			if err != nil {
				return nil, err
			}
			out[i] = rv
		}
		return out, nil
	default:
		return v, nil
	}
}

func validateCondition(v any, data map[string]any, depth int, leaves *int) error {
	if depth > MaxConditionDepth {
		return fmt.Errorf("condition nesting exceeds depth %d", MaxConditionDepth)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("condition must be an object")
	}
	if all, ok := m["all"]; ok {
		if len(m) != 1 {
			return fmt.Errorf("all cannot be combined with other fields")
		}
		return validateConditionGroup(all, data, depth, leaves)
	}
	if any, ok := m["any"]; ok {
		if len(m) != 1 {
			return fmt.Errorf("any cannot be combined with other fields")
		}
		return validateConditionGroup(any, data, depth, leaves)
	}
	if not, ok := m["not"]; ok {
		if len(m) != 1 {
			return fmt.Errorf("not cannot be combined with other fields")
		}
		return validateCondition(not, data, depth+1, leaves)
	}
	for k := range m {
		if k != "ref" && k != "op" && k != "value" {
			return fmt.Errorf("unsupported condition field %q", k)
		}
	}
	ref, ok := m["ref"].(string)
	if !ok || !dataKeyRe.MatchString(ref) {
		return fmt.Errorf("condition.ref must be a data key")
	}
	op := "truthy"
	if rawOp, ok := m["op"]; ok {
		s, ok := rawOp.(string)
		if !ok || !conditionOps[s] {
			return fmt.Errorf("condition.op has unsupported value")
		}
		op = s
	}
	value, hasValue := m["value"]
	*leaves++
	if *leaves > MaxConditionLeaves {
		return fmt.Errorf("condition exceeds %d leaves", MaxConditionLeaves)
	}
	dataVal, dataHas := data[ref]
	switch op {
	case "truthy", "exists":
		if hasValue {
			return fmt.Errorf("condition.value is not allowed for %s", op)
		}
	case "eq", "ne":
		if !hasValue {
			return fmt.Errorf("condition.value is required for %s", op)
		}
		switch value.(type) {
		case string, bool, json.Number:
		default:
			return fmt.Errorf("condition.value must be a string, number or boolean")
		}
		if dataHas && primitiveKind(dataVal) != primitiveKind(value) {
			return fmt.Errorf("condition compares %q with a different type", ref)
		}
	case "gt", "gte", "lt", "lte":
		if !hasValue {
			return fmt.Errorf("condition.value is required for %s", op)
		}
		num, ok := value.(json.Number)
		if !ok {
			return fmt.Errorf("condition.value must be a number for %s", op)
		}
		if _, ok := finiteNumber(num, -1e18, 1e18); !ok {
			return fmt.Errorf("condition.value must be a finite number")
		}
		if dataHas {
			if _, ok := dataVal.(json.Number); !ok {
				return fmt.Errorf("condition %s requires %q to be a number", op, ref)
			}
		}
	}
	return nil
}

func validateConditionGroup(v any, data map[string]any, depth int, leaves *int) error {
	arr, ok := v.([]any)
	if !ok {
		return fmt.Errorf("condition group must be an array")
	}
	if len(arr) < 1 || len(arr) > MaxConditionGroup {
		return fmt.Errorf("condition group must contain 1..%d items", MaxConditionGroup)
	}
	for i, item := range arr {
		if err := validateCondition(item, data, depth+1, leaves); err != nil {
			return fmt.Errorf("condition[%d]: %v", i, err)
		}
	}
	return nil
}

func primitiveKind(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case bool:
		return "bool"
	case json.Number:
		return "number"
	default:
		return "other"
	}
}

func validateFrame(v any, nodeType string) error {
	m, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("%s.frame must be an object", nodeType)
	}
	for k := range m {
		switch k {
		case "width", "height", "minWidth", "maxWidth", "minHeight", "maxHeight":
		default:
			return fmt.Errorf("%s.frame has unsupported field %q", nodeType, k)
		}
	}
	widthFill, hasWidth, err := dimension(fmt.Sprintf("%s.frame.width", nodeType), m["width"])
	if err != nil {
		return err
	}
	heightFill, hasHeight, err := dimension(fmt.Sprintf("%s.frame.height", nodeType), m["height"])
	if err != nil {
		return err
	}
	if hasWidth && widthFill {
		if err := checkFrameRange(fmt.Sprintf("%s.frame", nodeType), m, "minWidth", "maxWidth"); err != nil {
			return err
		}
	} else if hasWidth {
		if _, ok := m["minWidth"]; ok {
			return fmt.Errorf("%s.frame width cannot combine with minWidth/maxWidth", nodeType)
		}
		if _, ok := m["maxWidth"]; ok {
			return fmt.Errorf("%s.frame width cannot combine with minWidth/maxWidth", nodeType)
		}
	} else if err := checkFrameRange(fmt.Sprintf("%s.frame", nodeType), m, "minWidth", "maxWidth"); err != nil {
		return err
	}
	if hasHeight && heightFill {
		if err := checkFrameRange(fmt.Sprintf("%s.frame", nodeType), m, "minHeight", "maxHeight"); err != nil {
			return err
		}
	} else if hasHeight {
		if _, ok := m["minHeight"]; ok {
			return fmt.Errorf("%s.frame height cannot combine with minHeight/maxHeight", nodeType)
		}
		if _, ok := m["maxHeight"]; ok {
			return fmt.Errorf("%s.frame height cannot combine with minHeight/maxHeight", nodeType)
		}
	} else if err := checkFrameRange(fmt.Sprintf("%s.frame", nodeType), m, "minHeight", "maxHeight"); err != nil {
		return err
	}
	if (nodeType == "image" || nodeType == "shape") && (!hasWidth || !hasHeight) {
		return fmt.Errorf("%s.frame requires width and height", nodeType)
	}
	return nil
}

func dimension(field string, raw any) (isFill bool, present bool, err error) {
	if raw == nil {
		return false, false, nil
	}
	if s, ok := raw.(string); ok {
		if s != "fill" {
			return false, true, fmt.Errorf("%s must be a number or \"fill\"", field)
		}
		return true, true, nil
	}
	if _, ok := intInRange(raw, 8, MaxFramePoints); !ok {
		return false, true, fmt.Errorf("%s must be an integer 8..%d or \"fill\"", field, MaxFramePoints)
	}
	return false, true, nil
}

func checkFrameRange(prefix string, m map[string]any, minKey, maxKey string) error {
	var minVal, maxVal int64
	hasMin, hasMax := false, false
	if raw, ok := m[minKey]; ok {
		iv, ok := intInRange(raw, 0, MaxFramePoints)
		if !ok {
			return fmt.Errorf("%s.%s must be an integer 0..%d", prefix, minKey, MaxFramePoints)
		}
		minVal, hasMin = iv, true
	}
	if raw, ok := m[maxKey]; ok {
		iv, ok := intInRange(raw, 0, MaxFramePoints)
		if !ok {
			return fmt.Errorf("%s.%s must be an integer 0..%d", prefix, maxKey, MaxFramePoints)
		}
		maxVal, hasMax = iv, true
	}
	if hasMin && hasMax && maxVal < minVal {
		return fmt.Errorf("%s.%s must be >= %s", prefix, maxKey, minKey)
	}
	return nil
}

func validateImageSource(v any) error {
	m, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("image.source must be an object")
	}
	kind, ok := m["kind"].(string)
	if !ok || !imageKinds[kind] {
		return fmt.Errorf("image.source.kind must be url or asset")
	}
	switch kind {
	case "url":
		for k := range m {
			if k != "kind" && k != "url" {
				return fmt.Errorf("image.source has unsupported field %q for url", k)
			}
		}
		return checkImageURL("image.source.url", m["url"])
	case "asset":
		for k := range m {
			if k != "kind" && k != "name" {
				return fmt.Errorf("image.source has unsupported field %q for asset", k)
			}
		}
		name, ok := m["name"].(string)
		if !ok || !assetNameRe.MatchString(name) {
			return fmt.Errorf("image.source.name is invalid")
		}
	}
	return nil
}

func checkTapURL(field string, v any) error {
	raw, ok := v.(string)
	if !ok || !tapurl.Valid(raw) {
		return fmt.Errorf("%s must be a valid absolute URL up to 4096 bytes", field)
	}
	return nil
}

func checkImageURL(field string, v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("%s must be a string", field)
	}
	if len(s) < 1 || len(s) > 1024 {
		return fmt.Errorf("%s length must be 1..1024", field)
	}
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			return fmt.Errorf("%s contains invalid characters", field)
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" {
		return fmt.Errorf("%s must be a valid URL", field)
	}
	if !imageURLSchemes[strings.ToLower(u.Scheme)] {
		return fmt.Errorf("%s has unsupported URL scheme", field)
	}
	if (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && u.Host == "" {
		return fmt.Errorf("%s must include a host", field)
	}
	return nil
}

func checkTimestamp(field string, v any) error {
	s, err := requireString(field, v)
	if err != nil {
		return err
	}
	if len(s) > 64 {
		return fmt.Errorf("%s is too long", field)
	}
	if _, err := time.Parse(time.RFC3339, s); err != nil {
		if _, err2 := time.Parse(time.RFC3339Nano, s); err2 != nil {
			return fmt.Errorf("%s must be RFC 3339", field)
		}
	}
	return nil
}

func requireString(field string, v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", field)
	}
	return s, nil
}

func checkString(field string, v any, min, max int, required bool) error {
	if v == nil {
		if required {
			return fmt.Errorf("%s is required", field)
		}
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("%s must be a string", field)
	}
	if len([]rune(s)) < min || len([]rune(s)) > max {
		return fmt.Errorf("%s length must be %d..%d", field, min, max)
	}
	return nil
}

func checkOptionalEnum(field string, v any, set map[string]bool) error {
	if v == nil {
		return nil
	}
	return checkEnum(field, v, set)
}

func checkEnum(field string, v any, set map[string]bool) error {
	s, ok := v.(string)
	if !ok || !set[s] {
		return fmt.Errorf("%s has unsupported value", field)
	}
	return nil
}

func checkActionId(field string, v any) error {
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" || len(s) > 80 {
		return fmt.Errorf("%s must be a non-empty string up to 80 chars", field)
	}
	return nil
}

func checkParams(v any) error {
	if v == nil {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("params must be an object of strings")
	}
	if len(m) > 16 {
		return fmt.Errorf("params exceeds 16 items")
	}
	for k, val := range m {
		if len(k) > 64 {
			return fmt.Errorf("params key is too long")
		}
		s, ok := val.(string)
		if !ok {
			return fmt.Errorf("params.%s must be a string", k)
		}
		if len(s) > 256 {
			return fmt.Errorf("params.%s is too long", k)
		}
	}
	return nil
}

func checkGap(field string, v any) error {
	if v == nil {
		return nil
	}
	return checkSpacing(field, v)
}

func checkSpacing(field string, v any) error {
	if _, ok := intInRange(v, 0, 24); !ok || !spacings[int(numberAsInt64(v))] {
		return fmt.Errorf("%s must be one of 0,4,8,12,16,20,24", field)
	}
	return nil
}

func checkUnit(field string, v any) error {
	if _, ok := numberInRange(v, 0, 1); !ok {
		return fmt.Errorf("%s must be between 0 and 1", field)
	}
	return nil
}

func checkNumbers(field string, v any, min, max int) error {
	arr, ok := v.([]any)
	if !ok {
		return fmt.Errorf("%s must be an array of numbers", field)
	}
	if len(arr) < min || len(arr) > max {
		return fmt.Errorf("%s must contain %d..%d numbers", field, min, max)
	}
	for i, item := range arr {
		num, ok := item.(json.Number)
		if !ok {
			return fmt.Errorf("%s[%d] must be a number", field, i)
		}
		if _, ok := finiteNumber(num, -1e9, 1e9); !ok {
			return fmt.Errorf("%s[%d] must be a finite number", field, i)
		}
	}
	return nil
}

func intInRange(v any, min, max int64) (int64, bool) {
	num, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := num.Int64()
	if err != nil || i < min || i > max {
		return 0, false
	}
	return i, true
}

func numberAsInt64(v any) int64 {
	if num, ok := v.(json.Number); ok {
		if i, err := num.Int64(); err == nil {
			return i
		}
	}
	return -1
}

func numberInRange(v any, min, max float64) (float64, bool) {
	num, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	return finiteNumber(num, min, max)
}

func finiteNumber(num json.Number, min, max float64) (float64, bool) {
	f, err := num.Float64()
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < min || f > max {
		return 0, false
	}
	return f, true
}

func isNumberEq(v any, want int64) bool {
	num, ok := v.(json.Number)
	if !ok {
		return false
	}
	i, err := num.Int64()
	return err == nil && i == want
}

// LiveActivityView keeps only the parts of a View document that a Live Activity
// uses (root, data, tap target and lock screen / Dynamic Island variants), so widget-only
// variants do not count against the ActivityKit 4 KB limit.
func LiveActivityView(raw json.RawMessage) (json.RawMessage, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	for _, key := range []string{"version", "data", "root", "onTap"} {
		if v, ok := doc[key]; ok {
			out[key] = v
		}
	}
	if v, ok := doc["variants"]; ok {
		var vm map[string]json.RawMessage
		if err := json.Unmarshal(v, &vm); err == nil {
			kept := map[string]json.RawMessage{}
			for _, name := range liveActivityVariantNames {
				if node, ok := vm[name]; ok {
					kept[name] = node
				}
			}
			if len(kept) > 0 {
				b, err := json.Marshal(kept)
				if err == nil {
					out["variants"] = b
				}
			}
		}
	}
	return json.Marshal(out)
}

// CheckLiveActivitySize verifies static and dynamic data fit the 4 KB ActivityKit limit.
func CheckLiveActivitySize(surfaceID, title string, viewRaw json.RawMessage, version int, updatedAt string) error {
	liveView, err := LiveActivityView(viewRaw)
	if err != nil {
		return err
	}
	// The complete start notification is the largest envelope. It includes
	// both the ActivityKit data and APNs metadata, including the alert body.
	state := apns.LiveActivityContentState{
		SurfaceID: surfaceID, Version: version, Title: title, View: liveView, UpdatedAt: updatedAt,
	}
	start, err := apns.LiveActivityPayload("start", apns.LiveActivityAttributes{SurfaceID: surfaceID}, state)
	if err != nil {
		return err
	}
	if len(start) > MaxLiveActivityBytes {
		return &SizeError{Bytes: len(start), Limit: MaxLiveActivityBytes, Kind: "live activity start payload"}
	}
	return nil
}
