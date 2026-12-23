// Package surfacejs evaluates local Surface scripts in the offline checker
// and in the isolated one-shot runner. A script receives JSON, no host API.
package surfacejs

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/syntax"
	"github.com/orbipin/orbipin/server/internal/view"
)

const (
	MaxScriptBytes = 32 << 10
	MaxObjectBytes = 64 << 10
)

func Render(source string, data, state json.RawMessage, now int64) (json.RawMessage, error) {
	return RenderContext(context.Background(), source, data, state, now)
}

func RenderContext(ctx context.Context, source string, data, state json.RawMessage, now int64) (json.RawMessage, error) {
	out, err := Evaluate(ctx, source, Input{Data: data, State: state, Now: now})
	return out.View, err
}

// Prepare checks rendered output independently of the script itself. Even an
// unused variant must not cause a local-only card to prefetch a URL.
func Prepare(raw json.RawMessage) (json.RawMessage, error) {
	prepared, err := view.Prepare(raw)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	var doc struct {
		Root     node
		Variants map[string]node
	}
	if err = json.Unmarshal(prepared, &doc); err != nil {
		return nil, err
	}
	if !doc.Root.offline() {
		return nil, errors.New("render: local images must use bundled assets")
	}
	for _, n := range doc.Variants {
		if !n.offline() {
			return nil, errors.New("render: local images must use bundled assets")
		}
	}
	return prepared, nil
}

type node struct {
	Type     string
	Source   struct{ Kind string }
	Children []node
}

func (n node) offline() bool {
	if n.Type == "image" && n.Source.Kind != "asset" {
		return false
	}
	for _, child := range n.Children {
		if !child.offline() {
			return false
		}
	}
	return true
}

//go:embed invoke.js
var bridge string

type Input struct {
	Data   json.RawMessage   `json:"data"`
	State  json.RawMessage   `json:"state"`
	Now    int64             `json:"now"`
	Action string            `json:"action,omitempty"`
	Params map[string]string `json:"params"`
}

type Result struct {
	State json.RawMessage `json:"state"`
	View  json.RawMessage `json:"view"`
}

func object(name string, raw json.RawMessage) (json.RawMessage, error) {
	if raw == nil {
		return json.RawMessage("{}"), nil
	}
	if len(raw) > MaxObjectBytes {
		return nil, fmt.Errorf("%s exceeds 64 KiB", name)
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' || !json.Valid(raw) {
		return nil, fmt.Errorf("%s must be a JSON object", name)
	}
	return raw, nil
}

// Evaluate runs one complete tap (if present) and render in a fresh VM.
// Only a validated pair of state and document may leave the computation.
func Evaluate(ctx context.Context, source string, in Input) (Result, error) {
	if len(source) > MaxScriptBytes || !utf8.ValidString(source) || strings.ContainsRune(source, 0) {
		return Result{}, errors.New("expected UTF-8 script up to 32 KiB")
	}
	var err error
	if in.Data, err = object("data", in.Data); err != nil {
		return Result{}, err
	}
	if in.State, err = object("state", in.State); err != nil {
		return Result{}, err
	}
	if in.Params == nil {
		in.Params = map[string]string{}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	source = `"use strict";
` + source
	tree, err := syntax.ParseScript("surface.js", source, syntax.Options{Stop: ctx.Err})
	if err != nil {
		return Result{}, fmt.Errorf("script: %w", err)
	}
	// Match QuickJS's bytecode restrictions, including helpers nested in functions.
	syntax.Inspect(tree, func(n syntax.Node) bool {
		switch v := n.(type) {
		case *syntax.Function:
			if v.IsAsync {
				err = errors.New("async functions are not supported")
			}
		case *syntax.ImportCall:
			err = errors.New("imports are not supported")
		}
		return err == nil
	})
	if err != nil {
		return Result{}, err
	}
	opts := moejs.CompileOptions{Context: ctx}
	script, err := moejs.CompileScriptWith("surface.js", source+hooks, opts)
	if err != nil {
		return Result{}, fmt.Errorf("script: %w", err)
	}
	entry, err := moejs.CompileScriptWith("invoke.js", bridge, opts)
	if err != nil {
		return Result{}, err
	}
	// Decode to inert data first. No script or fixture values become bridge source.
	raw, err := json.Marshal(in)
	if err != nil {
		return Result{}, err
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return Result{}, err
	}
	rt := moejs.NewRuntime(moejs.Options{
		// invoke.js prunes this VM's globals before any user code runs.
		// With shared frozen intrinsics, the extra globals cannot be removed.
		MutableIntrinsics:  true,
		DisableDynamicCode: true,
		MemoryLimit:        8 << 20,
		TimeZone:           time.UTC,
	})
	defer rt.ReleaseCallData()
	defer rt.ClearInterrupt()
	var out Result
	err = rt.RunContext(ctx, func(rt *moejs.Runtime) error {
		fn, err := rt.RunScript(entry)
		if err != nil {
			return err
		}
		arg, err := rt.FromGo(payload)
		if err != nil {
			return err
		}
		impl, err := rt.RunScript(script)
		if err != nil {
			return fmt.Errorf("script: %w", err)
		}
		value, err := rt.CallFunction(fn, moejs.Undefined(), arg, impl)
		if err != nil {
			return fmt.Errorf("surface: %w", err)
		}
		if !value.IsString() {
			return errors.New("expected a synchronous JSON result")
		}
		return json.Unmarshal([]byte(value.AsString().GoString()), &out)
	})
	if err != nil {
		return Result{}, err
	}
	if out.State, err = object("state", out.State); err != nil {
		return Result{}, err
	}
	if out.View, err = Prepare(out.View); err != nil {
		return Result{}, err
	}
	return out, nil
}

const hooks = `
;({render: typeof render === 'function' ? render : null,
   onAction: typeof onAction === 'function' ? onAction : null})`
