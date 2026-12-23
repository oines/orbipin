package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/orbipin/orbipin/server/internal/model"
)

func TestLegacyScriptIsAnOpaqueReadOnlyRecord(t *testing.T) {
	targetFixture(t, func(t *testing.T, s *Store) {
		legacy := widgetSurface("legacy", "widget")
		legacy.Surface.View = []byte(`{"version":2,"root":{"type":"text","text":"Fallback"}}`)
		id := legacy.Surface.ID
		mustPG(t, s.CommitSurfaces([]SurfaceChange{legacy}))
		const saved = `{"source":"function render(ctx){return Text('old')}","operations":["device.info"],"data":{"private":"original"},"automationId":"old"}`
		_, err := s.db.Exec("UPDATE surfaces SET local_widget=? WHERE id=?", saved, id)
		mustPG(t, err)
		sf, err := s.PresentedSurface(id)
		mustPG(t, err)
		if !sf.LegacyWidget || sf.Script != "" || sf.Data != nil || string(sf.View) != string(legacy.Surface.View) {
			t.Fatal("legacy fallback lost", sf)
		}
		wire, err := json.Marshal(sf)
		mustPG(t, err)
		for _, key := range []string{"localWidget", "LegacyWidget", "script", "source", "original", "automationId"} {
			if strings.Contains(string(wire), key) {
				t.Fatalf("legacy wire exposed %s", key)
			}
		}
		sf.Version++
		if err := s.CommitSurfaces([]SurfaceChange{{Surface: *sf, PreviousVersion: sf.Version - 1}}); !errors.Is(err, ErrSurfaceConflict) {
			t.Fatal("overwrote legacy row", err)
		}
		paused := true
		mustPG(t, s.SetCardPreferences(sf.CardID, model.CardPatch{Paused: &paused}))
		var got string
		mustPG(t, s.db.QueryRow("SELECT local_widget FROM surfaces WHERE id=?", id).Scan(&got))
		if got != saved {
			t.Fatal("legacy script altered")
		}
		mustPG(t, s.DeleteWidgetCard(sf.CardID))
	})
}
