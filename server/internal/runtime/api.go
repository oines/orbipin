package runtime

import (
	"context"
	"errors"
	"fmt"

	"github.com/MoeForge/moejs"
)

func buildAPI(ctx context.Context, host Host) map[string]any {
	return map[string]any{
		"fetch": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			url, err := argString(r, args, 0)
			if err != nil {
				return moejs.Undefined(), err
			}
			var opts map[string]any
			if len(args) > 1 && !args[1].IsNullish() {
				raw, err := r.ToGoStrict(args[1])
				if err != nil {
					return moejs.Undefined(), fmt.Errorf("fetch options: %w", err)
				}
				opts, _ = raw.(map[string]any)
			}
			res, err := host.Fetch(ctx, url, opts)
			return toJS(r, res, err)
		}),
		"state":   stateAPI(host),
		"surface": surfaceAPI(host),
		"widget": map[string]any{"update": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			key, err := argString(r, args, 0)
			if err != nil {
				return moejs.Undefined(), err
			}
			data, err := argMap(r, args, 1, "widget.update")
			if err != nil {
				return moejs.Undefined(), err
			}
			res, err := host.SurfaceUpdate(key, map[string]any{"widgetData": data})
			return toJS(r, res, err)
		})},
		"request": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) != 1 {
				return moejs.Undefined(), errors.New("request requires one object argument")
			}
			input, err := argMap(r, args, 0, "request")
			if err != nil {
				return moejs.Undefined(), err
			}
			if err := host.Request(input); err != nil {
				return moejs.Undefined(), err
			}
			return r.FromGo(true)
		}),
		"notify": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) != 1 {
				return moejs.Undefined(), errors.New("notify requires one object argument")
			}
			input, err := argMap(r, args, 0, "notify")
			if err != nil {
				return moejs.Undefined(), err
			}
			if err := host.Notify(input); err != nil {
				return moejs.Undefined(), err
			}
			return r.FromGo(true)
		}),
		"secret": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			name, err := argString(r, args, 0)
			if err != nil {
				return moejs.Undefined(), err
			}
			v, ok, err := host.Secret(name)
			if err != nil {
				return moejs.Undefined(), err
			}
			if !ok {
				return moejs.Null(), nil
			}
			return r.FromGo(v)
		}),
		"log": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			msg, err := argString(r, args, 0)
			if err != nil {
				return moejs.Undefined(), err
			}
			var data any
			if len(args) > 1 && !args[1].IsUndefined() {
				data, err = r.ToGoStrict(args[1])
				if err != nil {
					return moejs.Undefined(), fmt.Errorf("log data: %w", err)
				}
			}
			if err := host.Log(msg, data); err != nil {
				return moejs.Undefined(), err
			}
			return r.FromGo(true)
		}),
	}
}

func stateAPI(host StateHost) map[string]any {
	return map[string]any{
		"get": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			key, err := argString(r, args, 0)
			if err != nil {
				return moejs.Undefined(), err
			}
			v, err := host.StateGet(key)
			if err != nil {
				return moejs.Undefined(), err
			}
			if v == nil {
				return moejs.Null(), nil
			}
			return r.FromGo(v)
		}),
		"set": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			key, err := argString(r, args, 0)
			if err != nil {
				return moejs.Undefined(), err
			}
			var val any
			if len(args) > 1 && !args[1].IsUndefined() {
				val, err = r.ToGoStrict(args[1])
				if err != nil {
					return moejs.Undefined(), fmt.Errorf("state value: %w", err)
				}
			}
			if err := host.StateSet(key, val); err != nil {
				return moejs.Undefined(), err
			}
			return r.FromGo(true)
		}),
		"delete": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			key, err := argString(r, args, 0)
			if err != nil {
				return moejs.Undefined(), err
			}
			if err := host.StateDelete(key); err != nil {
				return moejs.Undefined(), err
			}
			return r.FromGo(true)
		}),
		"list": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			prefix := ""
			if len(args) > 0 && !args[0].IsNullish() {
				s, err := argString(r, args, 0)
				if err != nil {
					return moejs.Undefined(), err
				}
				prefix = s
			}
			v, err := host.StateList(prefix)
			return toJS(r, v, err)
		}),
	}
}

func surfaceAPI(host SurfaceHost) map[string]any {
	return map[string]any{
		"publish": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			input, err := argMap(r, args, 0, "surface.publish")
			if err != nil {
				return moejs.Undefined(), err
			}
			res, err := host.SurfacePublish(input)
			return toJS(r, res, err)
		}),
		"update": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			id, err := argString(r, args, 0)
			if err != nil {
				return moejs.Undefined(), err
			}
			input, err := argMap(r, args, 1, "surface.update")
			if err != nil {
				return moejs.Undefined(), err
			}
			res, err := host.SurfaceUpdate(id, input)
			return toJS(r, res, err)
		}),
		"end": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			id, err := argString(r, args, 0)
			if err != nil {
				return moejs.Undefined(), err
			}
			input := map[string]any{}
			if len(args) > 1 && !args[1].IsNullish() {
				raw, err := r.ToGoStrict(args[1])
				if err != nil {
					return moejs.Undefined(), fmt.Errorf("surface.end options: %w", err)
				}
				if m, ok := raw.(map[string]any); ok {
					input = m
				}
			}
			res, err := host.SurfaceEnd(id, input)
			return toJS(r, res, err)
		}),
		"get": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			id, err := argString(r, args, 0)
			if err != nil {
				return moejs.Undefined(), err
			}
			v, err := host.SurfaceGet(id)
			if err != nil {
				return moejs.Undefined(), err
			}
			if v == nil {
				return moejs.Null(), nil
			}
			return r.FromGo(v)
		}),
		"list": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			v, err := host.SurfaceList()
			return toJS(r, v, err)
		}),
	}
}

func toJS(r *moejs.Realm, v any, err error) (moejs.Value, error) {
	if err != nil {
		return moejs.Undefined(), err
	}
	if v == nil {
		return moejs.Null(), nil
	}
	return r.FromGo(v)
}

func argString(r *moejs.Realm, args []moejs.Value, i int) (string, error) {
	v := moejs.Arg(args, i)
	if v.IsUndefined() || v.IsNull() {
		return "", errors.New("missing string argument")
	}
	s, err := r.ToString(v)
	if err != nil {
		return "", err
	}
	return s.GoString(), nil
}

func argMap(r *moejs.Realm, args []moejs.Value, i int, fn string) (map[string]any, error) {
	v := moejs.Arg(args, i)
	if v.IsUndefined() || v.IsNull() {
		return nil, fmt.Errorf("%s requires an object argument", fn)
	}
	raw, err := r.ToGoStrict(v)
	if err != nil {
		return nil, fmt.Errorf("%s argument: %w", fn, err)
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s requires an object argument", fn)
	}
	return m, nil
}
