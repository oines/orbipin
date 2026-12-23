package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/orbipin/orbipin/server/internal/sandbox"
	"github.com/orbipin/orbipin/server/internal/surfacejs"
)

// RenderSurface returns one initial document. Hosted engines never fall back
// to local execution, even if the supervisor is unavailable.
func (e *Engine) RenderSurface(ctx context.Context, source string, data json.RawMessage, now int64) (json.RawMessage, error) {
	if e.remote == nil {
		return surfacejs.RenderContext(ctx, source, data, nil, now)
	}
	var result json.RawMessage
	task := &renderTask{Script: source, Data: data, Now: now}
	err := e.remote.execute(ctx, execution{Render: task}, nil, &result)
	return result, err
}

// RunOnce is the guest entrypoint. It never reads a second script, even on
// errors. Process exit discards the module, JS runtime and all input data.
func RunOnce(in io.Reader, out io.Writer) error {
	w := &sandbox.Wire{In: in, Out: out}
	if err := w.Write(sandbox.Ready, nil); err != nil {
		return err
	}
	kind, data, err := w.Read()
	var spec execution
	if err != nil || kind != sandbox.Execute || json.Unmarshal(data, &spec) != nil {
		return sandbox.ErrProtocol
	}
	timeout := DefaultTimeoutMs * time.Millisecond
	if spec.DeadlineMS != 0 {
		timeout = min(timeout, time.Until(time.UnixMilli(spec.DeadlineMS)))
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var message []byte
	if task := spec.Render; task != nil {
		var rendered json.RawMessage
		rendered, err = surfacejs.RenderContext(ctx, task.Script, task.Data, nil, task.Now)
		if err == nil {
			return w.Write(sandbox.Rendered, rendered)
		}
	} else {
		err = New().Run(ctx, spec.RunSpec, guest{w})
	}
	if err != nil {
		message = []byte(err.Error())
		message = message[:min(len(message), 2048)]
		if len(message) == 0 {
			message = []byte("script error")
		}
	}
	return w.Write(sandbox.Finish, message)
}

type guest struct{ wire *sandbox.Wire }

func invoke[T any](g guest, c call) (T, error) {
	var result T
	req, err := json.Marshal(c)
	if err != nil {
		return result, err
	}
	if err = g.wire.Write(sandbox.Call, req); err != nil {
		return result, err
	}
	kind, data, err := g.wire.Read()
	var r reply
	if err != nil || kind != sandbox.Reply || json.Unmarshal(data, &r) != nil {
		return result, sandbox.ErrProtocol
	}
	if r.Error != "" {
		return result, errors.New(r.Error)
	}
	err = json.Unmarshal(r.Value, &result)
	return result, err
}

func (g guest) StateGet(key string) (any, error) {
	return invoke[any](g, call{Op: "state.get", Key: key})
}

func (g guest) StateSet(key string, value any) error {
	_, err := invoke[any](g, call{Op: "state.set", Key: key, Value: value})
	return err
}

func (g guest) StateDelete(key string) error {
	_, err := invoke[any](g, call{Op: "state.delete", Key: key})
	return err
}

func (g guest) StateList(prefix string) (map[string]any, error) {
	return invoke[map[string]any](g, call{Op: "state.list", Key: prefix})
}

func (g guest) SurfacePublish(input map[string]any) (map[string]any, error) {
	return invoke[map[string]any](g, call{Op: "surface.publish", Fields: input})
}

func (g guest) SurfaceUpdate(id string, input map[string]any) (map[string]any, error) {
	return invoke[map[string]any](g, call{Op: "surface.update", Key: id, Fields: input})
}

func (g guest) SurfaceEnd(id string, input map[string]any) (map[string]any, error) {
	return invoke[map[string]any](g, call{Op: "surface.end", Key: id, Fields: input})
}

func (g guest) SurfaceGet(id string) (any, error) {
	return invoke[any](g, call{Op: "surface.get", Key: id})
}

func (g guest) SurfaceList() ([]map[string]any, error) {
	return invoke[[]map[string]any](g, call{Op: "surface.list"})
}

func (g guest) Fetch(_ context.Context, url string, opts map[string]any) (map[string]any, error) {
	return invoke[map[string]any](g, call{Op: "fetch", Key: url, Fields: opts})
}

func (g guest) Log(message string, data any) error {
	_, err := invoke[any](g, call{Op: "log", Key: message, Value: data})
	return err
}

func (g guest) Request(input map[string]any) error {
	_, err := invoke[any](g, call{Op: "request", Fields: input})
	return err
}

func (g guest) Notify(input map[string]any) error {
	_, err := invoke[any](g, call{Op: "notify", Fields: input})
	return err
}

// Never send a raw secret request over the wire, even for a granted credential.
func (guest) Secret(string) (string, bool, error) {
	return "", false, errors.New("direct credential reads are disabled")
}
