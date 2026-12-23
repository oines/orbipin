package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"

	"github.com/orbipin/orbipin/server/internal/sandbox"
)

// NewIsolated never falls back to evaluating scripts inside the API process,
// even when the socket is misconfigured or the supervisor becomes unavailable.
func NewIsolated(socket string) *Engine {
	return &Engine{
		remote: &isolated{dial: func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}},
		MemoryLimit: DefaultMemoryLimit, TimeoutMs: DefaultTimeoutMs,
	}
}

type isolated struct {
	dial func(context.Context) (net.Conn, error)
}

var errUnavailable = errors.New("script sandbox unavailable")

// SandboxFailed distinguishes errors from the supervisor or wire protocol
// from user-supplied script errors. Never classify by error text.
func SandboxFailed(err error) bool {
	return errors.Is(err, errUnavailable) || errors.Is(err, sandbox.ErrProtocol)
}

// Ready waits for a prewarmed, unused worker without consuming it.
func (e *Engine) Ready(ctx context.Context) error {
	if e.remote == nil {
		return errUnavailable
	}
	return e.remote.connect(ctx, nil)
}

func (i *isolated) connect(ctx context.Context, run func(context.Context, *sandbox.Wire) error) error {
	ctx, cancel := context.WithTimeout(ctx, DefaultTimeoutMs*time.Millisecond)
	defer cancel()
	conn, err := i.dial(ctx)
	if err != nil {
		return errUnavailable
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	w := &sandbox.Wire{In: conn, Out: conn}
	if err := w.ReadReady(); err != nil {
		return errUnavailable
	}
	if run == nil {
		return ctx.Err()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	err = run(ctx, w)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// The API and its Unix peer share a clock. Include time waiting for the
// prewarmed slot in the execution budget so a late job cannot monopolize it.
type execution struct {
	RunSpec
	DeadlineMS int64
	Render     *renderTask `json:",omitempty"`
}

// The surface interpreter has no automation host, program grants, device
// state or action bridge. Data is transported verbatim, even for escaped JSON.
type renderTask struct {
	Script string
	Data   []byte
	Now    int64
}

type call struct {
	Op     string
	Key    string         `json:",omitempty"`
	Fields map[string]any `json:",omitempty"`
	Value  any            `json:",omitempty"`
}

type reply struct {
	Value json.RawMessage `json:",omitempty"`
	Error string          `json:",omitempty"`
}

func (i *isolated) run(ctx context.Context, spec RunSpec, host Host) error {
	return i.execute(ctx, execution{RunSpec: spec}, host, nil)
}

func (i *isolated) execute(ctx context.Context, spec execution, host Host, rendered *json.RawMessage) error {
	return i.connect(ctx, func(ctx context.Context, w *sandbox.Wire) error {
		deadline, _ := ctx.Deadline()
		spec.DeadlineMS = deadline.UnixMilli()
		body, err := json.Marshal(spec)
		if err != nil {
			return err
		}
		if err := w.Write(sandbox.Execute, body); err != nil {
			if errors.Is(err, sandbox.ErrQuota) {
				return err
			}
			return errUnavailable
		}
		b := budget{fetch: 4, log: 16, publish: 16, list: 4, notify: 1, request: 1}
		for n := 0; n <= sandbox.MaxCalls; n++ {
			kind, data, err := w.Read()
			if err != nil {
				return errUnavailable
			}
			if kind == sandbox.WorkerExit && len(data) == 0 {
				return sandbox.ErrWorkerExit
			}
			if kind == sandbox.Rendered {
				if rendered == nil || n != 0 || len(data) == 0 || len(data) > sandbox.MaxRenderBytes {
					return sandbox.ErrProtocol
				}
				*rendered = data
				return nil
			}
			if kind == sandbox.Finish {
				if len(data) == 0 {
					if rendered != nil {
						return sandbox.ErrProtocol
					}
					return nil
				}
				return errors.New(string(data[:min(len(data), 2048)]))
			}
			var c call
			if kind != sandbox.Call || host == nil || json.Unmarshal(data, &c) != nil {
				return sandbox.ErrProtocol
			}
			if n == sandbox.MaxCalls || !b.allow(c.Op) {
				return sandbox.ErrQuota
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			value, err := c.dispatch(ctx, host)
			var r reply
			if err != nil {
				r.Error = err.Error()
			} else if r.Value, err = json.Marshal(value); err != nil {
				return sandbox.ErrProtocol
			}
			response, err := json.Marshal(r)
			if err != nil {
				return sandbox.ErrProtocol
			}
			if err = w.Write(sandbox.Reply, response); err != nil {
				if errors.Is(err, sandbox.ErrQuota) {
					return err
				}
				return errUnavailable
			}
		}
		return sandbox.ErrQuota
	})
}

type budget struct{ fetch, log, publish, list, notify, request int }

func (b *budget) allow(op string) bool {
	var remaining *int
	switch op {
	case "fetch":
		remaining = &b.fetch
	case "log":
		remaining = &b.log
	case "request":
		remaining = &b.request
	case "notify":
		remaining = &b.notify
	case "surface.publish", "surface.end", "surface.update":
		remaining = &b.publish
	case "surface.list", "state.list":
		remaining = &b.list
	default:
		return true
	}
	(*remaining)--
	return *remaining >= 0
}

// Every request uses the already authorized host for this invocation. The
// guest cannot choose a principal, program or version, or read credential data.
func (c call) dispatch(ctx context.Context, h Host) (any, error) {
	switch c.Op {
	case "state.get":
		return h.StateGet(c.Key)
	case "state.set":
		return nil, h.StateSet(c.Key, c.Value)
	case "state.delete":
		return nil, h.StateDelete(c.Key)
	case "state.list":
		return h.StateList(c.Key)
	case "surface.publish":
		return h.SurfacePublish(c.Fields)
	case "surface.update":
		return h.SurfaceUpdate(c.Key, c.Fields)
	case "surface.end":
		return h.SurfaceEnd(c.Key, c.Fields)
	case "surface.get":
		return h.SurfaceGet(c.Key)
	case "surface.list":
		return h.SurfaceList()
	case "fetch":
		return h.Fetch(ctx, c.Key, c.Fields)
	case "log":
		return nil, h.Log(c.Key, c.Value)
	case "request", "notify":
		if c.Key != "" || c.Value != nil || c.Fields == nil {
			return nil, sandbox.ErrProtocol
		}
		if c.Op == "request" {
			return nil, h.Request(c.Fields)
		}
		return nil, h.Notify(c.Fields)
	default:
		return nil, sandbox.ErrProtocol
	}
}
