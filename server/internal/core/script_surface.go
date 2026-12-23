package core

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/runtime"
	"github.com/orbipin/orbipin/server/internal/sandbox"
	"github.com/orbipin/orbipin/server/internal/surfacejs"
	"github.com/orbipin/orbipin/server/internal/view"
)

// Only a management write can install a script. It runs with empty device
// state before the short, version-checked write transaction starts.
func (s *Service) scriptRenderer(ctx context.Context) func(string, json.RawMessage, int64) (json.RawMessage, error) {
	return func(source string, data json.RawMessage, now int64) (json.RawMessage, error) {
		if s.Runtime == nil {
			return nil, apperr.New(503, "render_unavailable", "surface renderer unavailable")
		}
		raw, err := s.Runtime.RenderSurface(ctx, source, data, now)
		if err != nil {
			if runtime.SandboxFailed(err) || errors.Is(err, sandbox.ErrWorkerExit) || ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
				return nil, apperr.New(503, "render_unavailable", "surface renderer unavailable")
			}
			return nil, apperr.BadRequest("invalid_script", "%v", err)
		}
		// Never trust a worker's validation or send an actionable snapshot
		// to a client that only understands static v2 surfaces.
		projected, err := view.ReadOnlySnapshot(raw)
		if err != nil {
			return nil, apperr.BadRequest("invalid_view", "%v", err)
		}
		return projected, nil
	}
}

func (b *surfaceBatch) setContent(sf *model.Surface, in model.SurfaceInput, now int64) error {
	if (b.owner != "" || sf.ProgramID != nil) && (in.Script != nil || len(in.Data) != 0) {
		return apperr.BadRequest("invalid_surface", "programs publish v2 views only")
	}
	if in.Script != nil {
		if *in.Script == "" {
			if sf.Script == "" || len(in.View) == 0 {
				return apperr.BadRequest("invalid_script", "clearing a script requires a replacement view")
			}
			sf.Data = nil
		}
		sf.Script = *in.Script
	}
	if sf.Script == "" {
		if len(in.Data) != 0 {
			return apperr.BadRequest("invalid_surface", "top-level data requires a script")
		}
		if len(in.View) != 0 {
			sf.View = in.View
		}
		return nil
	}
	if sf.Key == nil || len(in.View) != 0 || !slices.Equal(sf.Presentations, []string{"widget"}) {
		return apperr.BadRequest("invalid_surface", "scripts require a key and a widget presentation without a supplied view")
	}
	if len(sf.Script) > surfacejs.MaxScriptBytes || strings.ContainsRune(sf.Script, 0) || strings.TrimSpace(sf.Script) == "" {
		return apperr.BadRequest("invalid_script", "script must be nonempty and at most 32 KiB")
	}
	if len(in.Data) != 0 {
		sf.Data = in.Data
	} else if len(sf.Data) == 0 {
		sf.Data = json.RawMessage("{}")
	}
	var data map[string]json.RawMessage
	if len(sf.Data) > surfacejs.MaxObjectBytes || json.Unmarshal(sf.Data, &data) != nil || data == nil {
		return apperr.BadRequest("invalid_data", "data must be a JSON object of at most 64 KiB")
	}
	if in.Script == nil && len(in.Data) == 0 {
		return nil // a metadata-only edit can reuse the validated projection
	}
	if b.render == nil {
		return apperr.BadRequest("invalid_surface", "this operation cannot install a script")
	}
	projected, err := b.render(sf.Script, sf.Data, now)
	if err != nil {
		return err
	}
	sf.View = projected
	return nil
}
