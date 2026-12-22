package core

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

func (h *programHost) SurfacePublish(input map[string]any) (map[string]any, error) {
	if !h.program.Permissions.Surfaces {
		return nil, errors.New("surface permission denied")
	}
	in, err := parseSurfaceInput(input)
	if err != nil {
		return nil, err
	}
	sf, err := h.surfaces.Publish(in)
	if err != nil {
		return nil, err
	}
	return surfaceToMap(sf)
}

func (h *programHost) SurfaceUpdate(id string, input map[string]any) (map[string]any, error) {
	if !h.program.Permissions.Surfaces {
		return nil, errors.New("surface permission denied")
	}
	if raw, ok := input["widgetData"]; ok {
		if len(input) != 1 || h.surfaces.owner == "" {
			return nil, errors.New("invalid widget update")
		}
		data, err := json.Marshal(raw)
		if err != nil {
			return nil, err
		}
		sf, err := h.surfaces.updateWidget(id, data)
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": sf.ID, "version": sf.Version}, nil
	}
	in, err := parseSurfaceInput(input)
	if err != nil {
		return nil, err
	}
	sf, err := h.surfaces.Update(id, in)
	if err != nil {
		return nil, err
	}
	return surfaceToMap(sf)
}

func (h *programHost) SurfaceEnd(id string, input map[string]any) (map[string]any, error) {
	if !h.program.Permissions.Surfaces {
		return nil, errors.New("surface permission denied")
	}
	var finalView json.RawMessage
	if v, ok := input["view"]; ok && v != nil {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		finalView = b
	}
	sf, err := h.surfaces.End(id, finalView)
	if err != nil {
		return nil, err
	}
	return surfaceToMap(sf)
}

func (h *programHost) SurfaceGet(id string) (any, error) {
	if !h.program.Permissions.Surfaces {
		return nil, errors.New("surface permission denied")
	}
	sf, err := h.surfaces.Get(id)
	if err != nil {
		if errors.Is(err, store.ErrSurfaceNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if sf == nil || sf.Removed || sf.ProgramID == nil || *sf.ProgramID != h.job.ProgramID {
		return nil, nil
	}
	return surfaceToMap(sf)
}

func (h *programHost) SurfaceList() ([]map[string]any, error) {
	if !h.program.Permissions.Surfaces {
		return nil, errors.New("surface permission denied")
	}
	surfaces, err := h.surfaces.List()
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(surfaces))
	for i := range surfaces {
		m, err := surfaceToMap(&surfaces[i])
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// Decode the same document accepted by HTTP, including all card metadata.
// The batch validates required fields and ownership for each operation.
func parseSurfaceInput(input map[string]any) (model.SurfaceInput, error) {
	var in model.SurfaceInput
	raw, err := json.Marshal(input)
	if err != nil {
		return in, err
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return in, fmt.Errorf("surface: %w", err)
	}
	if string(in.View) == "null" {
		in.View = nil
	}
	return in, nil
}

func surfaceToMap(sf *model.Surface) (map[string]any, error) {
	b, err := json.Marshal(sf)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}
