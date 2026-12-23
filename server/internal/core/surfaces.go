package core

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
	"github.com/orbipin/orbipin/server/internal/view"
)

func normalizePresentations(in []string) ([]string, error) {
	if len(in) == 0 {
		return []string{"widget"}, nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, p := range in {
		if p != "widget" && p != "live_activity" {
			return nil, apperr.BadRequest("invalid_presentations", "unsupported presentation %q", p)
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out, nil
}

func prepareSurfaceView(sf *model.Surface) error {
	prepared, err := view.Prepare(sf.View)
	if err != nil {
		return apperr.BadRequest("invalid_view", "%v", err)
	}
	sf.View = prepared
	if slices.Contains(sf.Presentations, "live_activity") {
		if err := view.CheckLiveActivitySize(sf.ID, sf.Title, sf.View, sf.Version, sf.UpdatedAt); err != nil {
			var se *view.SizeError
			if errors.As(err, &se) {
				return apperr.BadRequest("view_too_large_for_live_activity", "live activity data is %d bytes, exceeds %d byte limit", se.Bytes, se.Limit)
			}
			return apperr.BadRequest("invalid_view", "%v", err)
		}
	}
	return nil
}

func parseExpiresAt(v *string, now int64) (*int64, error) {
	if v == nil || strings.TrimSpace(*v) == "" {
		return nil, nil
	}
	ms, err := model.ParseTime(*v)
	if err != nil {
		return nil, apperr.BadRequest("invalid_expires_at", "expiresAt must be an RFC 3339 timestamp")
	}
	if ms <= now {
		return nil, apperr.BadRequest("invalid_expires_at", "expiresAt must be in the future")
	}
	return &ms, nil
}

// A batch is private to one invocation. It gives JS read-your-writes semantics
// without holding SQLite open across user code or HTTP. Empty owner is reserved
// for the trusted management API, never a JS runtime.
type surfaceReader interface {
	GetSurfaceForWriter(string, string) (*model.Surface, error)
	FindSurface(*string, string) (*model.Surface, error)
	ActiveSurfacesForProgram(string) ([]model.Surface, error)
}

type surfaceBatch struct {
	render  func(string, json.RawMessage, int64) (json.RawMessage, error)
	data    surfaceReader
	owner   string
	now     func() int64
	staged  map[string]int
	changes []store.SurfaceChange
}

func (s *Service) newSurfaceBatch(owner string) *surfaceBatch {
	return &surfaceBatch{data: s.Store, owner: owner, now: s.now, staged: make(map[string]int)}
}

func (b *surfaceBatch) Changes() []store.SurfaceChange { return b.changes }
func (b *surfaceBatch) Get(id string) (*model.Surface, error) {
	if i, ok := b.staged[id]; ok {
		sf := b.changes[i].Surface
		return &sf, nil
	}
	sf, err := b.data.GetSurfaceForWriter(id, b.owner)
	if err != nil {
		return nil, err
	}
	if b.owner != "" && (sf.ProgramID == nil || *sf.ProgramID != b.owner) {
		return nil, store.ErrSurfaceNotFound
	}
	return sf, nil
}

func (b *surfaceBatch) List() ([]model.Surface, error) {
	items, err := b.data.ActiveSurfacesForProgram(b.owner)
	if err != nil {
		return nil, err
	}
	out := make([]model.Surface, 0, len(items))
	for _, s := range items {
		if _, ok := b.staged[s.ID]; !ok {
			out = append(out, s)
		}
	}
	for _, c := range b.changes {
		if c.Surface.Status == "active" {
			out = append(out, c.Surface)
		}
	}
	return out, nil
}

func (b *surfaceBatch) stage(sf model.Surface) (*model.Surface, error) {
	if err := prepareSurfaceView(&sf); err != nil {
		return nil, err
	}
	if i, ok := b.staged[sf.ID]; ok {
		b.changes[i].Surface = sf
	} else {
		b.staged[sf.ID] = len(b.changes)
		b.changes = append(b.changes, store.SurfaceChange{Surface: sf, PreviousVersion: sf.Version - 1})
	}
	return &sf, nil
}

func (b *surfaceBatch) Publish(in model.SurfaceInput) (*model.Surface, error) {
	if in.Title == nil || (len(in.View) == 0 && in.Script == nil) {
		return nil, apperr.BadRequest("invalid_surface", "title and either view or script are required")
	}
	var pid *string
	if b.owner != "" {
		pid = &b.owner
	}
	var existing *model.Surface
	var key *string
	if in.Key != nil && strings.TrimSpace(*in.Key) != "" {
		k := strings.TrimSpace(*in.Key)
		if len(k) > 80 {
			return nil, apperr.BadRequest("invalid_key", "key must be at most 80 bytes")
		}
		key = &k
		for _, c := range b.changes {
			if c.Surface.Key != nil && *c.Surface.Key == k {
				sf := c.Surface
				existing = &sf
				break
			}
		}
		if existing == nil {
			sf, err := b.data.FindSurface(pid, k)
			if err != nil {
				return nil, err
			}
			existing = sf
		}
	}
	// Reinstalling a starter must never replace an edited script or an
	// existing static surface. Plain v2 publishes retain their key upsert.
	if existing != nil && (in.Script != nil || existing.Script != "" || existing.LegacyWidget) {
		return nil, apperr.Conflict("duplicate_key", "key already in use; edit the existing surface by ID")
	}
	if existing == nil {
		existing = &model.Surface{ID: store.NewID("srf"), ProgramID: pid, Key: key, CreatedAt: model.FormatMs(b.now())}
	}
	return b.write(*existing, in, true)
}

func (b *surfaceBatch) Update(id string, in model.SurfaceInput) (*model.Surface, error) {
	sf, err := b.Get(id)
	if err != nil {
		return nil, err
	}
	if sf.Status == "ended" {
		return nil, apperr.Conflict("surface_ended", "surface has ended")
	}
	return b.write(*sf, in, false)
}

func (b *surfaceBatch) write(sf model.Surface, in model.SurfaceInput, publish bool) (*model.Surface, error) {
	if sf.Removed {
		return &sf, nil
	}
	now := b.now()
	if sf.LegacyWidget {
		return nil, apperr.Conflict("legacy_widget", "this retired widget is read-only")
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion != sf.Version {
		return nil, apperr.Conflict("surface_changed", "refresh the surface before editing")
	}
	if !publish && in.Key != nil && (sf.Key == nil || strings.TrimSpace(*in.Key) != *sf.Key) {
		return nil, apperr.Conflict("invalid_key", "key cannot change for an existing surface")
	}
	if in.Title != nil {
		sf.Title = strings.TrimSpace(*in.Title)
	}
	if sf.Title == "" || len([]rune(sf.Title)) > 120 {
		return nil, apperr.BadRequest("invalid_title", "title must be 1..120 characters")
	}
	if in.CardTitle != nil {
		sf.CardTitle = strings.TrimSpace(*in.CardTitle)
	}
	if in.CardSymbol != nil {
		sf.CardSymbol = strings.TrimSpace(*in.CardSymbol)
	}
	if len([]rune(sf.CardTitle)) > 80 || len(sf.CardSymbol) > 80 {
		return nil, apperr.BadRequest("invalid_card", "cardTitle or cardSymbol too long")
	}
	if in.CardKey != nil {
		key := strings.TrimSpace(*in.CardKey)
		if key == "" || len(key) > 80 {
			return nil, apperr.BadRequest("invalid_card", "cardKey must be 1..80 bytes")
		}
		if sf.Version > 0 && key != sf.CardKey {
			return nil, apperr.Conflict("card_conflict", "cardKey cannot change for an existing surface")
		}
		sf.CardKey = key
		owner := ""
		if sf.ProgramID != nil {
			owner = *sf.ProgramID
		}
		h := sha256.Sum256([]byte(owner + "\x00" + key))
		sf.CardID = fmt.Sprintf("card_%x", h[:16])
	}
	if sf.CardID == "" {
		sf.CardID = sf.ID
	}
	wasLive := slices.Contains(sf.Presentations, "live_activity")
	if publish || len(in.Presentations) > 0 {
		pres, err := normalizePresentations(in.Presentations)
		if err != nil {
			return nil, err
		}
		sf.Presentations = pres
	}
	if sf.Status != "active" || (!wasLive && slices.Contains(sf.Presentations, "live_activity")) {
		sf.Cycle++
	}
	sf.Status = "active"
	sf.EndedAt = ""
	if publish || in.ExpiresAt != nil {
		expires, err := parseExpiresAt(in.ExpiresAt, now)
		if err != nil {
			return nil, err
		}
		sf.ExpiresAt = ""
		if expires != nil {
			sf.ExpiresAt = model.FormatMs(*expires)
		}
	}
	if err := b.setContent(&sf, in, now); err != nil {
		return nil, err
	}
	sf.Version++
	sf.UpdatedAt = model.FormatMs(now)
	return b.stage(sf)
}

func (b *surfaceBatch) End(id string, view json.RawMessage) (*model.Surface, error) {
	sf, err := b.Get(id)
	if err != nil {
		return nil, err
	}
	if sf.LegacyWidget {
		return nil, apperr.Conflict("legacy_widget", "this retired widget is read-only")
	}
	if sf.Script != "" && len(view) != 0 {
		return nil, apperr.BadRequest("invalid_surface", "script surfaces cannot supply a final view")
	}
	if sf.Status == "ended" || sf.Removed {
		return sf, nil
	}
	if len(view) > 0 {
		sf.View = view
	}
	sf.Status = "ended"
	sf.Version++
	sf.UpdatedAt = model.FormatMs(b.now())
	sf.EndedAt = sf.UpdatedAt
	return b.stage(*sf)
}

func (s *Service) finishSurface(b *surfaceBatch, sf *model.Surface, err error) (*model.Surface, error) {
	if errors.Is(err, store.ErrSurfaceNotFound) {
		return nil, apperr.NotFound("surface_not_found", "surface not found")
	}
	if err != nil {
		return nil, err
	}
	if err := s.Store.CommitSurfaces(b.changes); err != nil {
		if errors.Is(err, store.ErrSurfaceLimit) {
			return nil, apperr.Conflict("surface_limit", "%s", err.Error())
		}
		if errors.Is(err, store.ErrSurfaceConflict) {
			return nil, apperr.Conflict("surface_changed", "the surface changed during the update")
		}
		return nil, err
	}
	s.afterSurfaces(b.changes, "")
	return s.Store.PresentedSurface(sf.ID)
}

func (s *Service) PublishSurface(pid *string, in model.SurfaceInput) (*model.Surface, error) {
	return s.PublishSurfaceContext(context.Background(), pid, in)
}

func (s *Service) PublishSurfaceContext(ctx context.Context, pid *string, in model.SurfaceInput) (*model.Surface, error) {
	owner := ""
	if pid != nil {
		owner = *pid
	}
	b := s.newSurfaceBatch(owner)
	b.render = s.scriptRenderer(ctx)
	sf, err := b.Publish(in)
	return s.finishSurface(b, sf, err)
}

func (s *Service) UpdateSurface(id string, in model.SurfaceInput) (*model.Surface, error) {
	return s.UpdateSurfaceContext(context.Background(), id, in)
}

func (s *Service) UpdateSurfaceContext(ctx context.Context, id string, in model.SurfaceInput) (*model.Surface, error) {
	b := s.newSurfaceBatch("")
	b.render = s.scriptRenderer(ctx)
	sf, err := b.Update(id, in)
	return s.finishSurface(b, sf, err)
}

func (s *Service) EndSurface(id string, view json.RawMessage) (*model.Surface, error) {
	b := s.newSurfaceBatch("")
	sf, err := b.End(id, view)
	return s.finishSurface(b, sf, err)
}

func (s *Service) afterSurfaces(changes []store.SurfaceChange, jobID string) {
	if len(changes) == 0 {
		return
	}
	for _, ch := range changes {
		sf := ch.Surface
		if sf.Removed {
			continue
		}
		kind := "surface.updated"
		if ch.PreviousVersion == 0 {
			kind = "surface.published"
		}
		if sf.Status == "ended" {
			kind = "surface.ended"
		}
		s.recordSurface(kind, &sf, jobID)
	}
	s.wakeDelivery()
}

func (s *Service) recordSurface(kind string, sf *model.Surface, jobID string) {
	data := map[string]any{"version": sf.Version, "cycle": sf.Cycle, "presentations": sf.Presentations}
	if jobID != "" {
		data["jobId"] = jobID
	}
	s.recordEvent(model.Event{Type: kind, Level: "info", ProgramID: sf.ProgramID, SurfaceID: &sf.ID, Message: sf.Title, Data: mustJSON(data)})
	current, err := s.Store.PresentedSurface(sf.ID)
	if err != nil || current.Removed {
		return
	}
	s.broadcastSurface(current, current.Status == "ended")
}

func (s *Service) expireSurfaces(now int64) error {
	items, err := s.Store.ExpireSurfaces(now)
	if err != nil {
		return err
	}
	for i := range items {
		s.recordSurface("surface.expired", &items[i], "")
	}
	if len(items) > 0 {
		s.wakeDelivery()
	}
	return nil
}
