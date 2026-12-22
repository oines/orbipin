package preview

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/view"
)

// Node is the resolved View v2 JSON tree. Targets share read-only subtrees.
type Node = map[string]any

// Target uses the same point sizes and region names as SwiftUI PreviewFrame.
// A compact or expanded island combines multiple regions into one image.
type Target struct {
	Key, Label            string
	W, H, Padding, Radius int
	Dark                  bool // true when the frame is always black, even in light mode
	Root                  Node
}

func Targets(sf model.Surface) ([]Target, error) {
	if IsWidgetView(sf.View) {
		return widgetTargets(sf)
	}
	// Bound depth, node count and data types before walking any draft.
	prepared, err := view.Prepare(sf.View)
	if err != nil {
		return nil, err
	}
	// Decode into the same map shape as view.Prepare. A struct with map
	// fields would merge duplicate root objects instead of keeping the last.
	var doc Node
	if err := json.Unmarshal(prepared, &doc); err != nil {
		return nil, err
	}
	root := doc["root"].(Node)
	data, _ := doc["data"].(Node)
	variants, _ := doc["variants"].(Node)
	v := make(map[string]Node, len(variants))
	bindNode(root, data)
	for key, n := range variants {
		v[key] = n.(Node)
		bindNode(v[key], data)
	}
	summary := summarizeRoot(root)
	var frames []Target
	if len(sf.Presentations) == 0 || slices.Contains(sf.Presentations, "widget") {
		frames = append(frames,
			Target{"widgetSmall", "Widget Small", 170, 170, 15, 24, false, orNode(v["widgetSmall"], root)},
			Target{"widgetMedium", "Widget Medium", 360, 170, 16, 24, false, orNode(v["widgetMedium"], root)},
			Target{"widgetLarge", "Widget Large", 360, 376, 16, 26, false, orNode(v["widgetLarge"], root)},
		)
		if xl := v["widgetExtraLarge"]; xl != nil {
			frames = append(frames, Target{"widgetExtraLarge", "Widget XL", 720, 344, 18, 28, false, xl})
		}
		inline := orNode(v["lockScreenInline"], root)
		frames = append(frames,
			Target{"lockScreenCircular", "Lock Circular", 80, 80, 12, 40, false, orNode(v["lockScreenCircular"], summary.circular())},
			Target{"lockScreenRectangular", "Lock Rectangular", 170, 78, 8, 15, false, orNode(v["lockScreenRectangular"], summary.rectangular())},
			Target{"lockScreenInline", "Lock Inline", 288, 36, 6, 18, false, inlineSummary(inline, sf.Title)},
		)
	}
	if slices.Contains(sf.Presentations, "live_activity") {
		lock := orNode(v["lockScreen"], root)
		minimal := orNode(v["islandMinimal"], summary.icon)
		leading := orNode(v["islandCompactLeading"], minimal)
		trailing := v["islandCompactTrailing"]
		if trailing == nil && v["islandCompactLeading"] == nil && v["islandMinimal"] == nil {
			trailing = summary.trailing()
		}
		frames = append(frames,
			Target{"lockScreen", "Live Activity", 360, 160, 12, 24, false, lock},
			Target{"islandMinimal", "Island Minimal", 42, 42, 7, 21, true, minimal},
			Target{"islandCompactLeading", "Island Compact", 286, 40, 8, 20, true, compactIsland(leading, trailing)},
			Target{"islandExpandedBottom", "Island Expanded", 366, 160, 16, 50, true, expandedIsland(v, lock)},
		)
	}
	if menu := v["menuBar"]; menu != nil {
		frames = append(frames, Target{"menuBar", "Menu Bar", 310, 32, 4, 7, false, menu})
	}
	return frames, nil
}

func orNode(n, fallback Node) Node {
	if n != nil {
		return n
	}
	return fallback
}

// The validated document has only scalar or numeric-array data. Never parse
// strings as JSON, follow links, or treat data as another layer of bindings.
func bindValue(value any, data Node) any {
	switch x := value.(type) {
	case Node:
		if ref, ok := x["$ref"].(string); ok && len(x) == 1 {
			return data[ref]
		}
		for k, v := range x {
			x[k] = bindValue(v, data)
		}
	case []any:
		for i, v := range x {
			x[i] = bindValue(v, data)
		}
	}
	return value
}

func bindNode(node, data Node) {
	for k, value := range node {
		if k != "children" {
			node[k] = bindValue(value, data)
			continue
		}
		children := value.([]any)
		visible := children[:0]
		for _, child := range children {
			n := child.(Node)
			if when, ok := n["when"].(Node); ok && !matches(when, data) {
				continue
			}
			delete(n, "when")
			bindNode(n, data)
			visible = append(visible, n)
		}
		clear(children[len(visible):])
		node[k] = visible
	}
}

// Match ViewResolver semantics. In particular, comparing an absent value
// with "ne" is false, while a present false or zero still passes "exists".
func matches(c, data Node) bool {
	if group, ok := c["all"].([]any); ok {
		for _, item := range group {
			if !matches(item.(Node), data) {
				return false
			}
		}
		return true
	}
	if group, ok := c["any"].([]any); ok {
		for _, item := range group {
			if matches(item.(Node), data) {
				return true
			}
		}
		return false
	}
	if not, ok := c["not"].(Node); ok {
		return !matches(not, data)
	}
	key, _ := c["ref"].(string)
	v := data[key]
	if v == nil {
		return false
	}
	switch c["op"] {
	case "exists":
		return true
	case nil, "truthy":
		switch value := v.(type) {
		case bool:
			return value
		case string:
			return value != ""
		case float64:
			return value != 0
		case []any:
			return len(value) > 0
		}
	case "eq", "ne":
		// view.Validate requires matching scalar types here.
		return (v == c["value"]) == (c["op"] == "eq")
	case "gt", "gte", "lt", "lte":
		a, b := v.(float64), c["value"].(float64)
		switch c["op"] {
		case "gt":
			return a > b
		case "gte":
			return a >= b
		case "lt":
			return a < b
		default:
			return a <= b
		}
	}
	return false
}

// Swift's CompactLayout reduces a root to its first symbol, two short
// labels and one metric. A countdown takes precedence over other metrics.
type rootSummary struct {
	icon, metric Node
	texts        []Node
}

func walkNodes(n Node, visit func(Node)) {
	visit(n)
	children, _ := n["children"].([]any)
	for _, child := range children {
		walkNodes(child.(Node), visit)
	}
}

func summarizeRoot(root Node) rootSummary {
	var s rootSummary
	walkNodes(root, func(n Node) {
		switch n["type"] {
		case "symbol":
			if s.icon == nil {
				s.icon = Node{"type": "symbol", "name": n["name"], "size": "small"}
			}
		case "text":
			if len(s.texts) < 2 {
				t := maps.Clone(n)
				t["style"] = []string{"headline", "caption"}[len(s.texts)]
				t["maxLines"] = float64(1)
				delete(t, "frame")
				delete(t, "padding")
				s.texts = append(s.texts, t)
			}
		case "timer", "progress", "gauge", "badge", "date":
			if s.metric == nil || n["type"] == "timer" {
				s.metric = maps.Clone(n)
				delete(s.metric, "frame")
				delete(s.metric, "padding")
				if n["type"] == "timer" {
					s.metric["style"] = "subheadline"
				}
			}
		}
	})
	s.icon = orNode(s.icon, Node{"type": "symbol", "name": "rectangle.stack.fill", "size": "small"})
	return s
}

func (s rootSummary) circular() Node {
	if s.metric["type"] == "gauge" || s.metric["type"] == "progress" {
		gauge := maps.Clone(s.metric)
		gauge["type"], gauge["style"] = "gauge", "circular"
		return gauge
	}
	return s.icon
}

func (s rootSummary) rectangular() Node {
	heading := Node{"type": "text", "text": "", "style": "headline", "maxLines": float64(1)}
	if len(s.texts) != 0 {
		heading = s.texts[0]
	}
	second := s.metric
	if second == nil && len(s.texts) > 1 {
		second = s.texts[1]
	}
	return regionStack("vstack", 6, heading, second)
}

func (s rootSummary) trailing() Node {
	var text any
	switch s.metric["type"] {
	case "timer":
		return s.metric
	case "progress", "gauge":
		text = fmt.Sprintf("%.0f%%", 100*s.metric["value"].(float64))
	case "badge":
		text = s.metric["text"]
	default:
		if len(s.texts) == 0 {
			return nil
		}
		text = s.texts[0]["text"]
	}
	return Node{"type": "text", "style": "caption", "text": text, "maxLines": float64(1), "weight": "semibold"}
}

// Inline widgets show one item. Only a text label can also carry an icon.
func inlineSummary(root Node, title string) Node {
	var icon, block Node
	walkNodes(root, func(n Node) {
		if icon == nil {
			name := n["symbol"]
			if n["type"] == "symbol" {
				name = n["name"]
			}
			if name != nil {
				icon = Node{"type": "symbol", "name": name}
			}
		}
		if block != nil {
			return
		}
		switch n["type"] {
		case "text", "badge":
			block = Node{"type": "text", "text": n["text"], "maxLines": float64(1)}
		case "button", "link", "toggle":
			block = Node{"type": "text", "text": n["label"], "maxLines": float64(1)}
		case "timer", "date":
			block = n
		}
	})
	block = orNode(block, Node{"type": "text", "text": title, "maxLines": float64(1)})
	if icon == nil || block["type"] != "text" {
		return block
	}
	return regionStack("hstack", 4, icon, block)
}

func regionStack(kind string, gap float64, nodes ...Node) Node {
	items := make([]any, 0, len(nodes))
	for _, n := range nodes {
		if n != nil {
			items = append(items, n)
		}
	}
	return Node{"type": kind, "gap": gap, "children": items}
}

func compactIsland(leading, trailing Node) Node {
	// PreviewFrame reserves a 104pt central cutout between two 83pt slots.
	space := Node{"type": "spacer"}
	left := regionStack("hstack", 0, leading, space)
	right := regionStack("hstack", 0, space, trailing)
	left["frame"] = Node{"width": float64(83)}
	right["frame"] = Node{"width": float64(83)}
	return regionStack("hstack", 0, left, Node{"type": "spacer", "minLength": float64(104)}, right)
}

// Mirrors OrbiActivityLayout. Height is a ceiling for the two system-sized
// presentations; fixed-size widgets keep the exact canvas from Targets.
func (t Target) horizontalInset() int {
	switch t.Key {
	case "islandExpandedBottom":
		return 32
	case "lockScreen":
		return 16
	default:
		return t.Padding
	}
}

func expandedIsland(v map[string]Node, lock Node) Node {
	leading, trailing := v["islandExpandedLeading"], v["islandExpandedTrailing"]
	center, bottom := v["islandExpandedCenter"], v["islandExpandedBottom"]
	if leading == nil && trailing == nil && center == nil && bottom == nil {
		bottom = lock
	}

	// The side regions share a row with the camera. The center begins
	// below that cutout, without paying a second full row of vertical space.
	const centerWidth = 134.0
	var sides Node
	if leading != nil || trailing != nil {
		spacer := Node{"type": "spacer"}
		left := regionStack("hstack", 0, leading, spacer)
		right := regionStack("hstack", 0, spacer, trailing)
		left["frame"] = Node{"width": 84.0}
		right["frame"] = Node{"width": 84.0}
		sides = regionStack("hstack", 0, left, Node{"type": "spacer", "minLength": centerWidth}, right)
	}
	camera := Node{"type": "vstack", "frame": Node{"height": 22.0}}
	column := regionStack("vstack", 0, camera, center)
	column["frame"] = Node{"width": centerWidth}
	column["align"] = "center"
	head := regionStack("zstack", 0, sides, column)
	head["align"] = "top"
	out := regionStack("vstack", 4, head, bottom)
	out["align"] = "center"
	return out
}
