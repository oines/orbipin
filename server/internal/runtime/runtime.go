package runtime

import (
	"context"
	"fmt"
	"sync"

	"github.com/MoeForge/moejs"
	"github.com/orbipin/orbipin/skills"
)

var widgetUI = sync.OnceValues(func() (*moejs.Script, error) { return moejs.CompileScript("ui.js", skills.UI) })

const (
	DefaultMemoryLimit = 32 << 20
	DefaultTimeoutMs   = 8000
	maxCachedVersions  = 128
)

type StateHost interface {
	StateGet(key string) (any, error)
	StateSet(key string, value any) error
	StateDelete(key string) error
	StateList(prefix string) (map[string]any, error)
}

type SurfaceHost interface {
	SurfacePublish(input map[string]any) (map[string]any, error)
	SurfaceUpdate(id string, input map[string]any) (map[string]any, error)
	SurfaceEnd(id string, input map[string]any) (map[string]any, error)
	SurfaceGet(id string) (any, error)
	SurfaceList() ([]map[string]any, error)
}

// Host is the capability surface exposed to a running program.
type Host interface {
	StateHost
	SurfaceHost
	Fetch(ctx context.Context, url string, opts map[string]any) (map[string]any, error)
	Secret(name string) (string, bool, error)
	Log(message string, data any) error
	Notify(input map[string]any) error
	Request(input map[string]any) error
}

type RunSpec struct {
	ProgramID string
	VersionID string
	Source    string
	Hook      string
	Input     map[string]any
}

type Engine struct {
	remote      *isolated
	mu          sync.RWMutex
	modules     map[string]*moejs.Module
	MemoryLimit int64
	TimeoutMs   int
}

// New creates the local interpreter for the one-shot worker and tests.
// The hosted API must construct its engine with NewIsolated.
func New() *Engine {
	return &Engine{
		modules:     map[string]*moejs.Module{},
		MemoryLimit: DefaultMemoryLimit,
		TimeoutMs:   DefaultTimeoutMs,
	}
}

func (e *Engine) compile(ctx context.Context, versionID, source string) (*moejs.Module, error) {
	e.mu.RLock()
	mod, ok := e.modules[versionID]
	e.mu.RUnlock()
	if ok {
		return mod, nil
	}
	compiled, err := moejs.CompileWith("program-"+versionID+".mjs", source, moejs.CompileOptions{Context: ctx})
	if err != nil {
		return nil, fmt.Errorf("compile program: %w", err)
	}
	e.mu.Lock()
	if existing, ok := e.modules[versionID]; ok {
		e.mu.Unlock()
		return existing, nil
	}
	// Bound memory in long-lived installations even if old program versions
	// are never run again. Evict one entry without mutating active runtimes.
	if len(e.modules) >= maxCachedVersions {
		for key := range e.modules {
			delete(e.modules, key)
			break
		}
	}
	e.modules[versionID] = compiled
	e.mu.Unlock()
	return compiled, nil
}

// Invalidate removes one immutable version from the compiled module cache.
func (e *Engine) Invalidate(versionID string) {
	e.mu.Lock()
	delete(e.modules, versionID)
	e.mu.Unlock()
}

// Run executes a program's exported hook synchronously with the provided host.
func (e *Engine) Run(ctx context.Context, spec RunSpec, host Host) error {
	if e.remote != nil {
		return e.remote.run(ctx, spec, host)
	}
	if spec.Hook == "" {
		spec.Hook = "run"
	}
	mod, err := e.compile(ctx, spec.VersionID, spec.Source)
	if err != nil {
		return err
	}
	hook, err := mod.Hook(spec.Hook)
	if err != nil {
		return fmt.Errorf("program must export function %s(ctx): %w", spec.Hook, err)
	}
	rt := moejs.NewRuntime(moejs.Options{
		MemoryLimit:        e.MemoryLimit,
		DisableDynamicCode: true,
	})
	if err := rt.SetGlobal("orbipin", buildAPI(ctx, host)); err != nil {
		return err
	}
	defer rt.ReleaseCallData()
	defer rt.ClearInterrupt()
	// Module initialization executes user code and shares the hook's deadline.
	return rt.RunContext(ctx, func(rt *moejs.Runtime) error {
		ui, err := widgetUI()
		if err != nil {
			return err
		}
		if _, err = rt.RunScript(ui); err != nil {
			return fmt.Errorf("initialize UI: %w", err)
		}
		if err := rt.Load(mod); err != nil {
			return err
		}
		arg, err := rt.FromGo(spec.Input)
		if err != nil {
			return err
		}
		result, err := rt.Call(hook, arg)
		if err != nil {
			return err
		}
		if state, _, promise := moejs.PromiseResult(result); promise && state != moejs.PromiseFulfilled {
			return fmt.Errorf("automation promise did not complete successfully")
		}
		return nil
	})
}
