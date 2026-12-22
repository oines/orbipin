package core

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/view"
)

func TestIndependentWidgetDataAndAutomationLifecycle(t *testing.T) {
	s := testExecutionService(t)
	source := `export async function run(){
   const row=await orbipin.widget.update("words",{word:"new"});
   if(orbipin.surface.list().length || orbipin.surface.get(row.id)) throw Error("widget was exposed to automation");
   orbipin.state.set("saved",true);
 }`
	name := "lesson"
	p, err := s.CreateProgram(model.ProgramInput{Name: &name, Source: &source})
	if err != nil {
		t.Fatal(err)
	}
	in := WidgetInput{Key: "words", Title: "Words", LocalWidgetDefinition: model.LocalWidgetDefinition{
		Source: "function render(ctx){return Text(ctx.data.word)}", AutomationID: p.ID,
		Data: json.RawMessage(`{"word":"old"}`),
	}}
	sf, err := s.SaveWidget("", in)
	if err != nil {
		t.Fatal(err)
	}
	if sf.ID != sf.CardID || sf.ProgramID != nil || sf.LocalWidget == nil {
		t.Fatalf("wrong identity %#v", sf)
	}
	if _, err = s.SaveWidget("", in); err == nil {
		t.Fatal("duplicate key")
	}
	if _, err = s.UpdateSurface(sf.ID, model.SurfaceInput{Title: &name}); err == nil {
		t.Fatal("legacy overwrite")
	}
	job, err := s.ManualRun(p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.ExecuteDueJobs(t.Context(), 1); err != nil || n != 1 {
		t.Fatalf("run %d %v", n, err)
	}
	j, err := s.Store.GetJob(job)
	if err != nil || j.Status != "done" {
		t.Fatalf("bad result %#v %v", j, err)
	}
	updated, err := s.GetWidget(sf.ID)
	if err != nil || string(updated.LocalWidget.Data) != `{"word":"new"}` || updated.LocalWidget.Source != in.Source || updated.Version <= sf.Version {
		t.Fatalf("widget not updated %#v %v", updated, err)
	}
	if _, err := s.newSurfaceBatch("another").updateWidget("words", in.Data); err == nil {
		t.Fatal("another automation gained write access")
	}
	in.ExpectedVersion = sf.Version
	if _, err := s.SaveWidget(sf.ID, in); err == nil {
		t.Fatal("lost concurrent cloud update")
	}
	in.ExpectedVersion = updated.Version
	in.Data = nil
	in.Detail = true
	if updated, err = s.SaveWidget(sf.ID, in); err != nil || !updated.LocalWidget.Detail || string(updated.LocalWidget.Data) != `{"word":"new"}` {
		t.Fatalf("lost data %#v %v", updated, err)
	}
	if err = s.DeleteProgram(p.ID); err != nil {
		t.Fatal(err)
	}
	kept, err := s.GetWidget(sf.ID)
	if err != nil || kept.LocalWidget.AutomationID != "" || kept.ID != sf.ID || kept.LocalWidget.Source != in.Source {
		t.Fatalf("deleted widget %#v %v", kept, err)
	}
	if err = s.DeleteCard(kept.CardID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetWidget(sf.ID); err == nil {
		t.Fatal("deleted widget still visible")
	}
}

func TestLocalWidgetChecks(t *testing.T) {
	in := WidgetInput{Key: "words", Title: "Words", LocalWidgetDefinition: model.LocalWidgetDefinition{Source: "function render(){return Text('hello')}", Operations: []string{"device.info"}}}
	if err := ValidateWidgetInput(&in); err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"*.org", "localhost", "127.0.0.1", "http://example.org", "abc.local", "example.org:444"} {
		in.Hosts = []string{host}
		if err := ValidateWidgetInput(&in); err == nil {
			t.Fatalf("allowed host %q", host)
		}
	}
	in.Hosts = nil
	in.Operations = []string{"github.read"}
	if err := ValidateWidgetInput(&in); err == nil {
		t.Fatal("allowed invented operation")
	}
}

func TestLocalWidgetFallbackIsDisplayOnly(t *testing.T) {
	in := WidgetInput{Key: "test", Title: "Fallback", LocalWidgetDefinition: model.LocalWidgetDefinition{
		Source: "function render(){return Text('test')}", Hosts: []string{"example.org"},
	}}
	for _, raw := range []string{
		`{"version":2,"root":{"type":"image","source":{"kind":"url","url":"https://example.org/a.png"},"frame":{"width":36,"height":36}}}`,
		`{"version":2,"root":{"type":"vstack","children":[{"type":"link","label":"Link","url":"https://example.org","when":{"ref":"hidden","op":"exists"}}]}}`,
		`{"version":2,"root":{"type":"text","text":"hello"},"onTap":{"actionId":"foo"}}`,
		`{"version":2,"root":{"type":"text","text":"hello"},"onTap":{"url":"https://example.org"}}`,
		`{"version":2,"root":{"type":"button","label":"Go","onTap":{"url":"https://example.org"}}}`,
		`{"version":2,"root":{"type":"button","label":"Go","actionId":"go"}}`,
		`{"version":2,"root":{"type":"toggle","isOn":true,"label":"Go","actionId":"go"}}`,
		`{"version":2,"data":{"kind":"url"},"root":{"type":"text","text":"hello"},"variants":{"widgetLarge":{"type":"vstack","children":[{"type":"image","source":{"kind":{"$ref":"kind"},"url":"https://example.org/a.png"},"frame":{"width":36,"height":36}}]}}}`,
	} {
		in.Fallback = json.RawMessage(raw)
		if err := view.Validate(in.Fallback); err != nil {
			t.Fatalf("test fixture must remain a valid legacy view: %v (%s)", err, raw)
		}
		e, _ := ValidateWidgetInput(&in).(*apperr.Error)
		if e == nil || e.Code != "invalid_widget_fallback" {
			t.Errorf("expected offline fallback rejection, got %v for %s", e, raw)
		}
	}
	in.Fallback = json.RawMessage(`{"version":2,"root":{"type":"image","source":{"kind":"asset","name":"logo"},"frame":{"width":36,"height":36}},"variants":{"widgetSmall":{"type":"text","text":"OK"}}}`)
	if err := ValidateWidgetInput(&in); err != nil {
		t.Fatal(err)
	}
	in.Fallback = json.RawMessage(`{"version":2,"root":{"type":"link","label":"Link","url":"https://example.org"},"root":{"type":"text","text":"OK"}}`)
	if err := ValidateWidgetInput(&in); err != nil || strings.Contains(string(in.Fallback), "https:") {
		t.Fatalf("ambiguous fallback: %v %s", err, in.Fallback)
	}
}

func TestLocalWidgetPrivateOperations(t *testing.T) {
	for _, op := range []string{"health.query", "health.water", "home.accessories", "home.run", "device.storage"} {
		in := WidgetInput{Key: "test", Title: "Private", LocalWidgetDefinition: model.LocalWidgetDefinition{
			Source: "function render(){return Text('test')}", Operations: []string{op, "haptics.play", "device.network", "device.info", "device.battery"},
		}}
		if !in.RequiresOfflineWidget() || in.checkPrivateOperations() != nil {
			t.Errorf("invalid private group handling for %s", op)
		}
		if err := ValidateWidgetInput(&in); (err == nil) != model.SystemCapabilities[op].Local {
			t.Errorf("catalog availability mismatch for %s: %v", op, err)
		}
		in.Hosts = []string{"example.org"}
		if in.checkPrivateOperations() == nil || ValidateWidgetInput(&in) == nil {
			t.Fatalf("%s accepted hosts", op)
		}
		in.Hosts = nil
		for _, other := range []string{"clipboard.copy", "clipboard.paste", "files.export", "share.present", "messages.compose",
			"maps.geocode", "bluetooth.write", "shortcuts.run", "calendar.event.create", "notifications.schedule", "intelligence.generate"} {
			in.Operations = []string{other, op}
			if in.checkPrivateOperations() == nil || ValidateWidgetInput(&in) == nil {
				t.Errorf("allowed %s with %s", op, other)
			}
		}
	}
	in := WidgetInput{LocalWidgetDefinition: model.LocalWidgetDefinition{Operations: []string{"home.read", "health.query"}}}
	if in.checkPrivateOperations() == nil {
		t.Error("mixed two private domains")
	}
	in.Operations = []string{"home.read", "home.write", "device.storage"}
	if err := in.checkPrivateOperations(); err != nil {
		t.Error(err)
	}
}

func TestLocalWidgetTapTriggersOnlyLinkedAutomation(t *testing.T) {
	s := testExecutionService(t)
	source := `export function run(ctx) {
   if (ctx.event.type!=="action" || ctx.event.payload.actionId!=="rerun") throw Error("wrong action")
   orbipin.widget.update("ci",{runId:ctx.event.payload.params.runId})
 }`
	name := "build-again"
	triggers := []model.TriggerInput{{Kind: "action", Config: map[string]any{"actionId": "rerun"}}}
	automation, err := s.CreateProgram(model.ProgramInput{Name: &name, Source: &source, Triggers: &triggers})
	if err != nil {
		t.Fatal(err)
	}
	input := WidgetInput{Key: "ci", Title: "CI", LocalWidgetDefinition: model.LocalWidgetDefinition{Source: `function render(){return Button("Run").cloudAction("rerun",{runId:"42"})}`, AutomationID: automation.ID}}
	sf, err := s.SaveWidget("", input)
	if err != nil {
		t.Fatal(err)
	}
	tap := ActionRequest{SurfaceID: sf.ID, WidgetVersion: sf.Version, ActionID: "rerun", Params: map[string]string{"runId": "42"}, RequestID: "first"}
	_, jobs, ok, err := s.SubmitAction("", tap)
	if err != nil || !ok || len(jobs) != 1 {
		t.Fatalf("tap: %v %v", jobs, err)
	}
	if _, _, _, err = s.SubmitAction("", tap); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ExecuteDueJobs(t.Context(), 2); err != nil || n != 1 {
		t.Fatalf("jobs %d: %v", n, err)
	}
	next, err := s.GetWidget(sf.ID)
	if err != nil || string(next.LocalWidget.Data) != `{"runId":"42"}` {
		t.Fatalf("missing update %v %v", next, err)
	}
	tap.RequestID = "second"
	if _, _, _, err = s.SubmitAction("", tap); err == nil {
		t.Fatal("stale action")
	}
	tap.WidgetVersion = next.Version
	tap.ActionID = "unconfigured"
	if _, _, _, err = s.SubmitAction("", tap); err == nil {
		t.Fatal("unknown action")
	}
}
