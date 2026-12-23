package core

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/runtime"
)

func TestScriptsNeverBecomeAutomationOutputs(t *testing.T) {
	s := testExecutionService(t)
	name, source := "host", `export function run(){}`
	p, err := s.CreateProgram(model.ProgramInput{Name: &name, Source: &source})
	if err != nil {
		t.Fatal(err)
	}
	title, key, script := "Test", "example", `function render(){return {version:2,root:{type:"text",text:"ok"}}}`
	scriptInput := model.SurfaceInput{Title: &title, Key: &key, Script: &script}
	if _, err := s.PublishSurface(&p.ID, scriptInput); err == nil {
		t.Fatal("program published a script")
	}
	plain := model.SurfaceInput{Title: &title, Key: &key, View: json.RawMessage(`{"version":2,"root":{"type":"text","text":"OK"}}`)}
	output, err := s.PublishSurface(&p.ID, plain)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSurface(output.ID, scriptInput); err == nil {
		t.Fatal("editor replaced program output with a script")
	}
	local, err := s.PublishSurface(nil, scriptInput)
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the automation API too. A program cannot discover the
	// independent surface, mutate its inputs, or install another script.
	test := `export function run(ctx) {
 if (orbipin.widget !== undefined || orbipin.surface.setData !== undefined) throw Error("unexpected writer")
 if (orbipin.surface.get(ctx.event.payload.id) !== null) throw Error("independent surface visible")
 const doc={version:2,root:{type:"text",text:"OK"}}
 const calls = [
  () => orbipin.surface.publish({title:"Invalid",key:"bad",script:"function render(){}",view:doc}),
  () => orbipin.surface.update(ctx.event.payload.id,{data:{a:2}}),
  () => orbipin.surface.update(ctx.event.payload.output,{script:"function render(){}"}),
  () => orbipin.surface.update("example",{widgetData:{value:3}})
 ]
 for (const call of calls) {
   let failed=false
   try {call()} catch(e) {failed=true}
   if(!failed)throw Error("invalid write succeeded")
 }
}`
	if _, err := s.UpdateProgram(p.ID, model.ProgramInput{Source: &test}); err != nil {
		t.Fatal(err)
	}
	id, err := s.ManualRun(p.ID, map[string]any{"id": local.ID, "output": output.ID})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.ExecuteDueJobs(t.Context(), 1); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if j, err := s.Store.GetJob(id); err != nil || j.Status != "done" {
		t.Fatalf("automation check failed: %+v %v", j, err)
	}
	if err := s.DeleteProgram(p.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Store.PresentedSurface(local.ID); err != nil || got.Script != script || got.Version != local.Version {
		t.Fatalf("program affected independent script: %+v %v", got, err)
	}
}

func TestScriptRenderingFailureAndStaleAuthorCannotOverwrite(t *testing.T) {
	s := testExecutionService(t)
	title, key, script := "Test", "one", `function render(c){return {version:2,root:{type:"text",text:String(c.data.text.length)}}}`
	// A valid input can exceed 64 KiB if escaped as HTML for storage.
	data := json.RawMessage(`{"text":"` + strings.Repeat("&", 20000) + `"}`)
	in := model.SurfaceInput{Key: &key, Title: &title, Script: &script, Data: data}
	sf, err := s.PublishSurface(nil, in)
	if err != nil {
		t.Fatal(err)
	}
	if string(sf.Data) != string(data) {
		t.Fatal("data changed during storage")
	}
	s.Runtime = runtime.NewIsolated(t.TempDir() + "/unavailable")
	if _, err := s.UpdateSurface(sf.ID, model.SurfaceInput{Script: &script}); err == nil {
		t.Fatal("fell back to in-process evaluation")
	}
	if _, err := s.UpdateSurface(sf.ID, model.SurfaceInput{Title: &title}); err != nil {
		t.Fatal("metadata edit should not need a renderer", err)
	}
	got, err := s.Store.PresentedSurface(sf.ID)
	if err != nil || got.Version != sf.Version+1 || string(got.Data) != string(data) {
		t.Fatal("failed render changed record", err)
	}
}

func TestCardCannotGainAGroupingKeyAfterPublication(t *testing.T) {
	s := testExecutionService(t)
	key, title := "note", "Note"
	in := model.SurfaceInput{Title: &title, Key: &key, View: json.RawMessage(`{"version":2,"root":{"type":"text","text":"Note"}}`)}
	first, err := s.PublishSurface(nil, in)
	if err != nil {
		t.Fatal(err)
	}
	paused := true
	if err := s.PatchCard(first.CardID, model.CardPatch{Paused: &paused, Locations: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	in.CardKey = &key
	if _, err := s.PublishSurface(nil, in); err == nil {
		t.Fatal("republish silently changed card identity")
	}
	if _, err := s.UpdateSurface(first.ID, in); err == nil {
		t.Fatal("edit silently changed card identity")
	}
	latest, err := s.Store.PresentedSurface(first.ID)
	if err != nil || latest.CardID != first.CardID || !latest.Paused || len(latest.Locations) != 0 {
		t.Fatal("preferences lost", err)
	}
}
