package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orbipin/orbipin/server/internal/preview"
	"github.com/orbipin/orbipin/skills"
)

const counterScript = `
function render(ctx) {
  return VStack([
    Text(ctx.state.count ?? 0).font(32).bold().color({light:"#2150bc", dark:"#b9ceff"}),
    Button("Increment").action("increment",{delta:"2"}),
    ctx.family === "detail" && Text("Total").id("detail")
  ]).gap(8)
}
async function onAction(ctx) {
  const item=await ctx.system("device.info")
  const response=await ctx.fetch("https://example.org/read")
  ctx.state.count=(ctx.state.count??0)+Number(ctx.params.delta)+item.delta+Number(response.body)
}`

func widgetJSON(t *testing.T, source string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"key": "counter", "title": "Counter", "detail": true, "source": source,
		"hosts": []string{"example.org"}, "operations": []string{"device.info"}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestWidgetPreviewWithStagedActionsAndMockedEffects(t *testing.T) {
	fixture := writeFile(t, "steps.json", `{"now":"2026-01-01T08:00:00Z","state":{"count":1},
        "actions":[{"action":"increment"},{"action":"increment","family":"detail"}],
        "system":[{"type":"device.info","result":{"delta":1}}],
        "http":[{"url":"https://example.org/read","body":"4"}]}`)
	widget := widgetJSON(t, counterScript)
	args := []string{"--widget", "-", "--fixture", fixture}
	raw, _, rows := runOK(t, widget, args...)
	if len(rows) != 3 || strings.Contains(raw, "function render(") {
		t.Fatal("missing snapshots or disclosed source")
	}
	var output snapshot
	if err := json.Unmarshal([]byte(raw), &output); err != nil {
		t.Fatal(err)
	}
	if len(output.Frames) != 3 || output.Frames[2].State["count"] != float64(15) || output.Frames[1].State["count"] != float64(8) {
		t.Fatal(output.Frames)
	}
	for _, sf := range rows {
		targets, err := preview.Targets(sf)
		if err != nil || len(targets) != 9 || targets[8].Key != "detail" {
			t.Fatal("incomplete targets", err)
		}
	}
	restored, _, roundtrip := runOK(t, raw, "-")
	if len(roundtrip) != 3 || restored != raw {
		t.Fatal("lost snapshot")
	}
	out := filepath.Join(t.TempDir(), "check")
	args = append(args, "--out", out, "--appearance", "light")
	if err := run(t.Context(), args, strings.NewReader(widget), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"overview.png", "01-widgetMedium-light.png", "02-widgetSmall-light.png", "03-detail-light.png"} {
		data, err := os.ReadFile(filepath.Join(out, "images", file))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = png.DecodeConfig(bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := run(t.Context(), args, strings.NewReader(widget), io.Discard, io.Discard); err == nil {
		t.Fatal("reused preview directory")
	}
}

func TestWidgetOfflineRejectsUnsafeOrInvalidInput(t *testing.T) {
	fixture := writeFile(t, "tap.json", `{"actions":[{"action":"tap"}]}`)
	for _, tc := range []struct{ source, reason string }{
		{`function render(){return Unknown("x")}`, "Unknown"},
		{`function render(){return Button("Tap")}`, "missing actionId"},
		{`function render(){return VStack([Text("X").id("x"),Text("Y").id("x")])}`, "duplicate sibling"},
		{`function render(){return Text("X")}`, "no enabled"},
		{`function render(){return Button("Tap").action("tap").disabled()}`, "no enabled"},
		{`function render(){return Button("Tap").action("tap")}async function onAction(c){await c.system("location.get")}`, "undeclared operation"},
		{`function render(){return Button("Tap").action("tap")}async function onAction(c){await c.system("device.info")}`, "missing offline system"},
		{`function render(){return Button("Tap").action("tap")}async function onAction(c){await c.fetch("https://elsewhere.invalid/")}`, "declared host"},
		{`function render(){return Button("Tap").action("tap")}async function onAction(c){await c.fetch("https://example.org/read")}`, "missing offline HTTP"},
		{`function render(){return Button("Tap").action("tap")}function onAction(c){c.state.text="a".repeat(70000)}`, "exceeds"},
		{`function render(){return Text(eval("1+1"))}`, ""},
		{`function render(){for(;;){}}`, ""},
	} {
		err := run(t.Context(), []string{"--widget", "-", "--fixture", fixture}, strings.NewReader(widgetJSON(t, tc.source)), io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("expected %q, got %v for %s", tc.reason, err, tc.source)
		}
	}
}

func TestWidgetAutomationUpdatesOnlyBoundData(t *testing.T) {
	w := widgetJSON(t, `function render(c){return Text(c.data.label || "old")}`)
	fixture := writeFile(t, "input.json", `{"widgets":[`+w+`],"event":{"type":"webhook","payload":{"label":"updated"}}}`)
	code := `export function run(ctx){
        orbipin.widget.update("counter",{label:ctx.event.payload.label})
        if(orbipin.surface.list().length!==0) throw Error("leaked widget")
    }`
	raw, _, rows := runOK(t, code, "--fixture", fixture, "-")
	if len(rows) != 1 || !strings.Contains(raw, `"widgetUpdates":[{"key":"counter","data":{"label":"updated"}}]`) ||
		!strings.Contains(string(rows[0].View), `"text":"updated"`) || strings.Contains(raw, "function render") {
		t.Fatal(raw)
	}
	if err := run(t.Context(), []string{"-"}, strings.NewReader(code), io.Discard, io.Discard); err == nil {
		t.Fatal("updated an unbound widget")
	}
}

func TestWidgetCloudTapAndSeparateAutomationPreview(t *testing.T) {
	const code = `function render(c){return VStack([
		Button("Next").action("next"),
		Button("Rerun").cloudAction("rerun",{runId:String(c.state.run),target:"ios"}),
		Button("Other").cloudAction("rerun",{runId:"41",target:"mac"}),
		{type:"toggle",label:"Sync",value:false,actionId:"cloud:sync"}
	])}
	function onAction(c){if(c.action!=="next")throw Error("cloud taps must not run local code"); c.state.run++}`
	data, err := json.Marshal(map[string]any{"key": "builds", "title": "Builds", "source": code, "automationId": "prg_ci", "detail": true})
	if err != nil {
		t.Fatal(err)
	}
	fixture := writeFile(t, "taps.json", `{"state":{"run":41},"actions":[
		{"action":"next"},{"family":"detail","action":"cloud:rerun","params":{"runId":"42"}},
		{"action":"cloud:sync"},{"action":"next"}]}`)
	raw, _, rows := runOK(t, string(data), "--widget", "-", "--fixture", fixture)
	var s snapshot
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Frames) != 5 || len(rows) != 5 || s.Frames[1].CloudAction != nil || s.Frames[4].State["run"] != float64(43) {
		t.Fatal("preview lost local state or changed the action order", raw)
	}
	for index, action := range map[int]string{2: "cloud:rerun", 3: "cloud:sync"} {
		step := s.Frames[index]
		cloud := step.CloudAction
		if step.State["run"] != float64(42) || len(step.Calls) != 1 || step.Calls[0] != action ||
			cloud == nil || !cloud.Simulated || cloud.AutomationID != "prg_ci" || !bytes.Equal(rows[index].View, rows[1].View) {
			t.Fatalf("step %d did not preserve the local widget: %+v", index, step)
		}
	}
	if restored, _, _ := runOK(t, raw, "-"); restored != raw {
		t.Fatal("lost simulated call metadata on snapshot replay")
	}
	evt, err := json.Marshal(s.Frames[3].CloudAction.Event)
	if err != nil || string(evt) != `{"payload":{"actionId":"sync","params":{"value":"true"}},"type":"action"}` {
		t.Fatal("incorrect raw toggle action", string(evt), err)
	}
	// Reuse the exact event with the independent cloud runner. Only this
	// second command executes the automation in a mock environment.
	cloudData, err := json.Marshal(map[string]any{"event": s.Frames[2].CloudAction.Event})
	if err != nil {
		t.Fatal(err)
	}
	cloudFile := writeFile(t, "cloud.json", string(cloudData))
	manifest := writeFile(t, "manifest.json", `{"permissions":{"surfaces":true},"triggers":[{"kind":"action","config":{"actionId":"rerun"}}]}`)
	program := `export function run(ctx){
		const p=ctx.event.payload
		if(ctx.event.type!=="action" || p.actionId!=="rerun" || p.params.runId!=="42" || p.params.target!=="ios")throw Error("wrong trigger")
		orbipin.surface.publish({title:"Run",view:{version:2,root:{type:"text",text:p.params.runId}}})
	}`
	_, _, result := runOK(t, program, "--fixture", cloudFile, "--manifest", manifest, "-")
	if len(result) != 1 || !strings.Contains(string(result[0].View), `"text":"42"`) {
		t.Fatal("missing separate automation result")
	}
}

func TestWidgetRejectsInvalidCloudActions(t *testing.T) {
	for _, tc := range []struct{ binding, ops, expression, reason string }{
		{"", "", "Button('Tap').cloudAction('run')", "automationId"},
		{"prg_ci", "device.storage", "Button('Tap').cloudAction('run')", "cannot trigger cloud actions"},
		{"prg_ci", "", "Button('Tap').cloudAction('')", "name"},
		{"prg_ci", "", "Button('Tap').cloudAction('界'.repeat(27))", "80 bytes"},
		{"prg_ci", "", "Button('Tap').cloudAction('run',{arg:'x'.repeat(257)})", "256 bytes"},
		{"prg_ci", "", "Button('Tap').cloudAction('run',{['k'.repeat(65)]:'x'})", "64"},
		{"prg_ci", "", "Button('Tap').cloudAction('run',Object.fromEntries(Array.from({length:17},(_,i)=>['p'+i,'x'])))", "16 parameters"},
	} {
		w := map[string]any{"key": "test", "title": "Test", "automationId": tc.binding,
			"source": "function render(){return " + tc.expression + "}"}
		if tc.ops != "" {
			w["operations"] = []string{tc.ops}
		}
		data, err := json.Marshal(w)
		if err != nil {
			t.Fatal(err)
		}
		err = run(t.Context(), []string{"--widget", "-"}, bytes.NewReader(data), io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("expected %s for %s, got %v", tc.reason, tc.expression, err)
		}
	}
	input := `{"key":"ci","title":"CI","automationId":"prg_ci","source":"function render(){return Button('Retry').cloudAction('run',{id:'2'})}"}`
	fixture := writeFile(t, "bad.json", `{"actions":[{"action":"cloud:run","params":{"extra":"injected"}}]}`)
	if err := run(t.Context(), []string{"--widget", "-", "--fixture", fixture}, strings.NewReader(input), io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "no enabled") {
		t.Fatal("fixture supplied parameters not on button", err)
	}
}

func TestOfflineViewV3(t *testing.T) {
	source := `{"version":3,"root":{"type":"vstack","children":[{"type":"text","text":"Demo"},{"type":"heatmap","columns":3,"values":[0,1,2,3,4,0]}]},"variants":{"detail":{"type":"form","children":[{"type":"textfield","label":"Input"}]}}}`
	_, _, rows := runOK(t, source, "-")
	if len(rows) != 1 || !preview.IsWidgetView(rows[0].View) {
		t.Fatal("invalid v3 snapshot")
	}
	for _, bad := range []string{
		`{"version":3,"root":{"type":"button","label":"missing action"}}`,
		`{"version":3,"root":{"type":"text","font":9e99}}`,
		`{"version":3,"root":{"type":"vstack","children":[1]}}`,
		`{"version":3,"root":{"type":"unknown"}}`,
		`{"version":3,"root":{"type":"image","url":"http://example.org/image.png"}}`,
		`{"version":3,"root":{"type":"text","text":"inline","background":{"image":"https://private.local/icon"}}}`,
		`{"version":3,"root":{"type":"text","text":"normal"},"variants":{"detail":{"type":"link","url":"javascript:go()"}}}`,
	} {
		if err := run(t.Context(), []string{"-"}, strings.NewReader(bad), io.Discard, io.Discard); err == nil {
			t.Fatal("accepted invalid tree")
		}
	}
}

func TestWidgetExternalLinksAndImages(t *testing.T) {
	for _, node := range []string{
		`Image("https://unlisted.example.org/photo")`,
		`Image("https://example.org:8443/photo")`,
		`Image("https://[example.org]/photo")`,
		`Image("https://example.org:/photo")`,
		`Image("https://user@example.org/photo")`,
		`Image("https://example.org/photo%0a")`,
		`VStack([Text("test").background({image:"https://elsewhere.org/bg"})])`,
		`Link("Open","file:///private/")`,
		`Link("Open","orbipin://other/target")`,
	} {
		w := widgetJSON(t, `function render(ctx){return ctx.family==="detail" ? `+node+` : Text("OK")}`)
		err := run(t.Context(), []string{"--widget", "-"}, strings.NewReader(w), io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "render(detail)") {
			t.Errorf("expected detail URL rejection for %s, got %v", node, err)
		}
	}
	w := widgetJSON(t, `function render(){return VStack([Image("https://example.org:443/photo"),Link("Open","https://another.example/path"),Link("Dial","tel:+123")]).background({image:"https://EXAMPLE.org/bg"})}`)
	raw, _, _ := runOK(t, w, "--widget", "-")
	runOK(t, raw, "-")
}

func TestWidgetPrivateOperationsInPreview(t *testing.T) {
	for _, node := range []string{
		`Link("Open","https://example.org/path")`, `Link("Dial","tel:+123")`,
		`VStack([Image("https://example.org/photo")])`, `Text("test").background({image:"https://example.org/bg"})`,
		`MapView({latitude:0,longitude:0})`,
	} {
		w := widgetJSON(t, `function render(c){return c.state.tapped ? `+node+` : Button("Tap").action("tap")}function onAction(c){c.state.tapped=true}`)
		w = strings.ReplaceAll(strings.ReplaceAll(w, "device.info", "device.storage"), `"hosts":["example.org"]`, `"hosts":[]`)
		input := writeFile(t, "steps.json", `{"actions":[{"action":"tap"}]}`)
		err := run(t.Context(), []string{"--widget", "-", "--fixture", input}, strings.NewReader(w), io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "step 1") || !strings.Contains(err.Error(), "cannot render") {
			t.Errorf("expected private layout rejection after tap for %s, got %v", node, err)
		}
	}
	for _, widget := range []string{
		`{"key":"a","title":"A","source":"function render(){return Text('OK')}","operations":["device.storage"],"hosts":["example.org"]}`,
		`{"key":"a","title":"A","source":"function render(){return Text('OK')}","operations":["device.storage","share.present"]}`,
		`{"key":"a","title":"A","source":"function render(){return Text('OK')}","fallback":{"version":2,"root":{"type":"link","label":"Go","url":"https://example.org"}}}`,
	} {
		if err := run(t.Context(), []string{"--widget", "-"}, strings.NewReader(widget), io.Discard, io.Discard); err == nil {
			t.Errorf("accepted invalid widget in preview: %s", widget)
		}
	}
}

func TestWidgetReferenceExamples(t *testing.T) {
	parts := strings.Split(strings.ReplaceAll(skills.Reference("preview.md"), "\r\n", "\n"), "```json\n")
	if len(parts) < 4 {
		t.Fatal("missing preview examples")
	}
	block := func(index int) string { source, _, _ := strings.Cut(parts[index], "\n```"); return source }
	input := block(1)
	steps := writeFile(t, "steps.json", block(2))
	out, _, _ := runOK(t, input, "--widget", "-", "--fixture", steps)
	var got snapshot
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Frames) != 3 || got.Frames[2].State["n"] != float64(7) || strings.Contains(out, `"calls":`) {
		t.Fatal("counter trajectory or optional field diverged")
	}
	mock := writeFile(t, "mocks.json", block(3))
	source := `function render(){return Button("Refresh").action("refresh")}
        async function onAction(ctx){
          const dev=await ctx.system("device.info")
          const resp=await ctx.fetch("https://example.org/count")
          ctx.state.status=dev.locale+" "+resp.body
        }`
	out, _, _ = runOK(t, widgetJSON(t, source), "--widget", "-", "--fixture", mock)
	if !strings.Contains(out, "en_US 7") {
		t.Fatal("mock schema mismatch")
	}
}

func TestWidgetToggleAndFailureFixtures(t *testing.T) {
	source := `function render(c){return Toggle("Done",c.state.done??false).action("flip")}
    async function onAction(c){
        c.state.done=c.params.value==="true"
        try{await c.system("device.info")}catch(e){c.state.error=e.message}
    }`
	mock := writeFile(t, "toggle.json", `{"actions":[{"action":"flip"},{"action":"flip"}],"system":[{"type":"device.info","error":"denied"}]}`)
	raw, _, _ := runOK(t, widgetJSON(t, source), "--widget", "-", "--fixture", mock)
	var out snapshot
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Frames) != 3 || out.Frames[1].State["done"] != true || out.Frames[2].State["done"] != false || out.Frames[2].State["error"] != "denied" {
		t.Fatal(out.Frames)
	}
}
