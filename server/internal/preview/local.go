package preview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/orbipin/orbipin/server/internal/core"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/surfacejs"
)

type LocalFixture struct {
	Now     string          `json:"now"`
	State   json.RawMessage `json:"state"`
	Actions []LocalTap      `json:"actions"`
}
type LocalTap struct {
	Variant string            `json:"variant,omitempty"`
	Action  string            `json:"action"`
	Params  map[string]string `json:"params,omitempty"`
}
type LocalStep struct {
	Variant string          `json:"variant,omitempty"`
	Action  string          `json:"action,omitempty"`
	State   json.RawMessage `json:"state"`
}

// RunLocal produces ordinary v2 snapshots. Do not export the script or the
// original configuration: the snapshot can be rendered again without code.
func RunLocal(ctx context.Context, raw []byte, fixture LocalFixture, now time.Time) ([]model.Surface, []LocalStep, error) {
	var in model.SurfaceInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, nil, err
	}
	if in.Script == nil || in.Key == nil || strings.TrimSpace(*in.Key) == "" || in.Title == nil || len(in.View) != 0 ||
		len(in.Presentations) > 0 && !slices.Equal(in.Presentations, []string{"widget"}) {
		return nil, nil, errors.New("a local Surface requires key, title and script, with widget presentation only")
	}
	if len(fixture.Actions) > 12 {
		return nil, nil, errors.New("at most 12 fixture actions")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	source, data := *in.Script, in.Data
	in.Data = nil
	in.Script = nil
	input := surfacejs.Input{Data: data, State: fixture.State, Now: now.UnixMilli()}
	var surfaces []model.Surface
	var steps []LocalStep
	for i := 0; i <= len(fixture.Actions); i++ {
		var step LocalStep
		if i > 0 {
			tap := fixture.Actions[i-1]
			if tap.Variant == "" {
				tap.Variant = "widgetMedium"
			}
			params, err := tapParams(in.View, tap)
			if err != nil {
				return nil, nil, fmt.Errorf("actions[%d]: %w", i-1, err)
			}
			input.Action, input.Params = tap.Action, params
			step.Variant, step.Action = tap.Variant, tap.Action
		}
		out, err := surfacejs.Evaluate(ctx, source, input)
		if err != nil {
			return nil, nil, fmt.Errorf("step %d: %w", i, err)
		}
		input.State, step.State = out.State, out.State
		in.View = out.View
		draft, err := json.Marshal(in)
		if err != nil {
			return nil, nil, err
		}
		sf, err := core.PreviewSurface(draft, now.UnixMilli())
		if err != nil {
			return nil, nil, err
		}
		steps = append(steps, step)
		surfaces = append(surfaces, sf)
	}
	return surfaces, steps, nil
}

// Select an enabled control from the resolved tree. A fixture can disambiguate
// two matching controls but cannot forge arguments or tap a hidden branch.
func tapParams(doc json.RawMessage, tap LocalTap) (map[string]string, error) {
	var tree Node
	if err := json.Unmarshal(doc, &tree); err != nil {
		return nil, err
	}
	data, _ := tree["data"].(Node)
	variants, _ := tree["variants"].(Node)
	root, _ := variants[tap.Variant].(Node)
	switch tap.Variant {
	case "widgetSmall", "widgetMedium", "widgetLarge", "widgetExtraLarge":
		if root == nil {
			root = tree["root"].(Node)
		}
	case "lockScreenCircular", "lockScreenRectangular":
	default:
		return nil, fmt.Errorf("unsupported interactive variant %q", tap.Variant)
	}
	var match map[string]string
	ambiguous := false
	visit := func(n Node) {
		if n["disabled"] == true || n["actionId"] != tap.Action || tap.Action == "" {
			return
		}
		params := map[string]string{}
		fields, _ := n["params"].(Node)
		for k, v := range fields {
			params[k], _ = v.(string)
		}
		if n["type"] == "toggle" {
			params["value"] = fmt.Sprint(n["isOn"] != true)
		}
		for k, expected := range tap.Params {
			if actual, ok := params[k]; !ok || actual != expected {
				return
			}
		}
		if match != nil && !maps.Equal(match, params) {
			ambiguous = true
		}
		match = params
	}
	if root != nil {
		bindNode(root, data)
		walkNodes(root, visit)
	}
	if action, ok := tree["onTap"].(Node); ok {
		visit(bindValue(action, data).(Node))
	}
	if ambiguous {
		return nil, fmt.Errorf("ambiguous action %q, supply matching params", tap.Action)
	}
	if match == nil {
		return nil, fmt.Errorf("no enabled action %q in %s", tap.Action, tap.Variant)
	}
	return match, nil
}
