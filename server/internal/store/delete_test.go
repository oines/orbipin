package store

import (
	"errors"
	"testing"

	"github.com/orbipin/orbipin/server/internal/model"
)

func TestDeletionDrainsDeviceUpdatesWithoutRestoringCardData(t *testing.T) {
	p := pgDirectory(t)
	a, _ := account(t, p)
	b, _ := account(t, p)
	session, err := a.RegisterDevice(model.Device{Platform: "ios"})
	mustPG(t, err)
	device := session.Device.ID
	mustPG(t, a.UpdateDevicePushToken(device, "widget", "widget-token"))
	change := widgetSurface("shared", "widget")
	id := change.Surface.ID
	for _, workspace := range []*Store{a, b} {
		mustPG(t, workspace.CommitSurfaces([]SurfaceChange{change}))
	}
	prior, err := a.NextDelivery(model.NowMs())
	mustPG(t, err)
	if prior == nil {
		t.Fatal("widget update was never queued")
	}
	mustPG(t, a.DeleteCard("shared"))
	if _, err = a.GetSurface(id); !errors.Is(err, ErrSurfaceNotFound) {
		t.Fatalf("still available: %v", err)
	}
	if _, err = b.GetSurface(id); err != nil {
		t.Fatal("deleted another account's card")
	}
	mustPG(t, a.CompleteDelivery(*prior, 0))
	last, err := a.NextDelivery(model.NowMs())
	mustPG(t, err)
	if last == nil || last.Sequence == prior.Sequence {
		t.Fatal("lost final invalidation")
	}
	route, err := a.DeliverySurface(id)
	mustPG(t, err)
	if route.Status != "retiring" || route.CardID != "" || route.Title != "" || route.ProgramID != nil {
		t.Fatal("kept card metadata")
	}
	mustPG(t, a.RecordDelivery(device, id, 1, "widget_push", "", "sent", "", 0))
	if err := a.InsertEvent(&model.Event{Type: "late", SurfaceID: &id}); !errors.Is(err, ErrEventTargetDeleted) {
		t.Fatalf("accepted late event: %v", err)
	}
	for _, table := range []string{"events", "delivery_logs"} {
		var count int
		mustPG(t, a.db.QueryRow("SELECT count(*) FROM "+table+" WHERE surface_id=?", id).Scan(&count))
		if count != 0 {
			t.Fatalf("restored %s after deletion", table)
		}
	}
	mustPG(t, a.CompleteDelivery(*last, 0))
	if _, err = a.DeliverySurface(id); !errors.Is(err, ErrSurfaceNotFound) {
		t.Fatalf("kept a retired record: %v", err)
	}
	mustPG(t, a.RecordDelivery(device, "", 1, "notification", "", "sent", "", 0))
	var receipts int
	mustPG(t, a.db.QueryRow("SELECT count(*) FROM delivery_logs WHERE kind='notification' AND device_id=?", device).Scan(&receipts))
	if receipts != 1 {
		t.Fatal("lost a notification receipt without a surface")
	}
}

func TestDeleteWidgetCardConcurrentPublishAndFinalInvalidation(t *testing.T) {
	targetFixture(t, func(t *testing.T, s *Store) {
		p, err := s.CreateProgram(CreateProgramData{Name: "ci", Enabled: true})
		mustPG(t, err)
		phone := requestTestDevice(t, s, "ios")
		mustPG(t, s.UpdateDevicePushToken(phone, "widget", "widget-token"))
		create := func(card, key string) SurfaceChange {
			surface := widgetSurface(card, "widget")
			surface.Surface.ProgramID = &p.ID
			surface.Surface.CardKey = card
			surface.Surface.Key = &key
			surface.Surface.Title = "Private"
			surface.Surface.View = []byte(`{"version":2,"root":{"type":"text","text":"private"}}`)
			return surface
		}
		old := create("ci", "progress")
		id := old.Surface.ID
		mustPG(t, s.CommitSurfaces([]SurfaceChange{old}))
		oldDelivery, err := s.NextDelivery(model.NowMs())
		mustPG(t, err)
		if oldDelivery == nil {
			t.Fatal("missing initial delivery")
		}
		if err := s.DeleteCard("ci"); !errors.Is(err, ErrProgramCard) {
			t.Fatal("legacy DELETE accepted automation card", err)
		}
		mustPG(t, s.DeleteWidgetCard("ci"))
		mustPG(t, s.CompleteDelivery(*oldDelivery, 0))
		final, err := s.NextDelivery(model.NowMs())
		mustPG(t, err)
		if final == nil || final.SurfaceID != id || final.Sequence == oldDelivery.Sequence {
			t.Fatal("lost final invalidation")
		}
		mustPG(t, s.CompleteDelivery(*final, 0))
		old.PreviousVersion = old.Surface.Version
		old.Surface.Version++
		// This write was assembled before the deletion. The valid sibling
		// must still commit and the raced output must not requeue delivery.
		sibling := create("keep", "keep")
		mustPG(t, s.CommitSurfaces([]SurfaceChange{old, create("ci", "alternate"), sibling}))
		mustPG(t, s.CommitSurfaces([]SurfaceChange{create("different-card", "progress")}))
		for _, want := range []string{sibling.Surface.ID, ""} {
			work, err := s.NextDelivery(model.NowMs())
			mustPG(t, err)
			if want == "" {
				if work != nil {
					t.Fatal("reissued removed delivery")
				}
				break
			}
			if work == nil || work.SurfaceID != want {
				t.Fatal("sibling lost", work)
			}
			mustPG(t, s.CompleteDelivery(*work, 0))
		}
		if _, err := s.GetSurface(id); !errors.Is(err, ErrSurfaceNotFound) {
			t.Fatal("deleted surface visible", err)
		}
		hidden, err := s.DeliverySurface(id)
		mustPG(t, err)
		if hidden.Status != "removed" || !hidden.Removed || hidden.Title != "" || hidden.CardTitle != "" || string(hidden.View) != `{"version":2,"root":{"type":"spacer"}}` {
			t.Fatal("deleted content retained", hidden)
		}
		if err := s.InsertEvent(&model.Event{SurfaceID: &id, Type: "late"}); !errors.Is(err, ErrEventTargetDeleted) {
			t.Fatal("late event restored content", err)
		}
		if views, err := s.ActiveSurfacesForProgram(p.ID); err != nil || len(views) != 1 || views[0].ID != sibling.Surface.ID {
			t.Fatal("wrong active surfaces", views, err)
		}
		if s.hosted {
			usage, err := s.WidgetUsage()
			mustPG(t, err)
			if usage.Used != 1 {
				t.Fatal("charged for removed widget", usage)
			}
		}
		_, err = s.DeleteProgram(p.ID)
		mustPG(t, err)
		if _, err = s.DeliverySurface(id); !errors.Is(err, ErrSurfaceNotFound) {
			t.Fatal("program deletion retained tombstone", err)
		}
		var count int
		mustPG(t, s.db.QueryRow("SELECT count(*) FROM card_preferences WHERE card_id='ci'").Scan(&count))
		if count != 0 {
			t.Fatal("program deletion retained preferences")
		}
	})
}
