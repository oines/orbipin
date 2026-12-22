package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/preview"
	"github.com/orbipin/orbipin/skills"
)

func writeFile(t *testing.T, name, value string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func runOK(t *testing.T, input string, args ...string) (string, string, []model.Surface) {
	t.Helper()
	var out, logs bytes.Buffer
	if err := run(t.Context(), args, strings.NewReader(input), &out, &logs); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Surfaces []model.Surface `json:"surfaces"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Surfaces == nil {
		t.Fatalf("unexpected output %s", out.String())
	}
	return out.String(), logs.String(), got.Surfaces
}

func TestJSONAndSnapshot(t *testing.T) {
	const doc = `{"version":2,"root":{"type":"text","text":"Hello"}}`
	for _, source := range []string{doc, `{"title":"Test","view":` + doc + `}`, `{"surfaces":[{"title":"Test","view":` + doc + `}]}`} {
		raw, _, rows := runOK(t, source, "-")
		if len(rows) != 1 || rows[0].ID == "" || rows[0].Version != 1 || rows[0].Status != "active" {
			t.Fatal(raw)
		}
		copy, _, _ := runOK(t, raw, "-")
		if copy != raw {
			t.Fatal("snapshot changed")
		}
	}
}

func TestScriptWithFixture(t *testing.T) {
	f := writeFile(t, "fixture.json", `{"now":"2026-01-01T00:00:00Z","state":{"n":5},"event":{"type":"action","payload":{"actionId":"inc","params":{"step":"2"}}},"http":[{"url":"https://example.invalid/read","body":"mock"}]}`)
	program := `export function run(ctx){
  const count=orbipin.state.get("n")+Number(ctx.event.payload.params.step);
  const response=orbipin.fetch("https://example.invalid/read");
  orbipin.log("test log",{count});
  orbipin.surface.publish({title:ctx.trigger.kind,presentations:["widget","live_activity"],view:{version:2,root:{type:"text",text:response.body+count}}});
 }`
	raw, logs, rows := runOK(t, program, "--fixture", f, "-")
	if len(rows) != 1 || rows[0].Title != "action" || rows[0].CreatedAt != "2026-01-01T00:00:00Z" || !strings.Contains(raw, "mock7") || strings.Contains(raw, "test log") || !strings.Contains(logs, "test log") {
		t.Fatal(raw, logs)
	}
}

func TestOfflinePermissionsAndLimits(t *testing.T) {
	var hits atomic.Int32
	svr := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer svr.Close()
	manifest := writeFile(t, "manifest.json", `{"permissions":{"http":["127.0.0.1"],"state":false,"secrets":["API_KEY"]}}`)
	t.Setenv("API_KEY", "ambient")
	for _, tc := range []struct{ in, match string }{
		{`{"version":2,"root":{"type":"bad"}}`, "type"},
		{`{"version":2}{}`, "invalid"},
		{`export function run(ctx){orbipin.state.set("a",1)}`, "state permission"},
		{`export function run(ctx){orbipin.secret("API_KEY")}`, "credential"},
		{`export function run(ctx){orbipin.fetch("` + svr.URL + `")}`, "offline HTTP response"},
		{`export function run(ctx){for (let i=0;i<18;i++) orbipin.log("many")}`, "limit"},
		{`export function run(ctx){orbipin.surface.publish({title:"a",view:{version:2,root:{type:"text",text:"staged"}}});throw Error("stop")}`, "stop"},
	} {
		var out, logs bytes.Buffer
		args := []string{"--manifest", manifest, "-"}
		if tc.in[0] == '{' {
			args = []string{"-"}
		}
		err := run(t.Context(), args, strings.NewReader(tc.in), &out, &logs)
		if err == nil || !strings.Contains(err.Error(), tc.match) || out.Len() != 0 {
			t.Errorf("%s: %v", tc.in, err)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("real network call")
	}
}

func TestProgramDescriptionsInManifest(t *testing.T) {
	const source = `export function run(){orbipin.surface.publish({title:"Count",view:{version:2,root:{type:"text",text:"0"}}})}`
	spec := map[string]any{
		"name": "counter", "displayName": "计数器", "symbol": "number",
		"behaviors": []string{"在设备间同步计数。"}, "actions": map[string]string{"add": "计数加一"},
		"triggers":   []any{map[string]any{"kind": "action", "config": map[string]string{"actionId": "add"}}},
		"sourceFile": "unused.js",
	}
	manifest := func(data any) string {
		t.Helper()
		b, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		return writeFile(t, "manifest.json", string(b))
	}
	raw, _, rows := runOK(t, source, "--manifest", manifest(spec), "-")
	if len(rows) != 1 || rows[0].Title != "Count" || strings.Contains(raw, "计数加一") {
		t.Fatal("program description changed the card output")
	}
	for field, value := range map[string]any{
		"displayName": strings.Repeat("字", 61), "symbol": "not a symbol",
		"behaviors": []string{"two\nlines"}, "actions": map[string]string{"add": ""},
		"source": source,
	} {
		var out, logs bytes.Buffer
		err := run(t.Context(), []string{"--manifest", manifest(map[string]any{field: value}), "-"}, strings.NewReader(source), &out, &logs)
		if err == nil || out.Len() != 0 {
			t.Errorf("accepted invalid manifest field %q", field)
		}
	}
}

func skillJSONExample(t *testing.T, heading string) string {
	t.Helper()
	// Windows checkouts may embed the Markdown with CRLF line endings.
	document := strings.ReplaceAll(skills.Reference("live-activities.md")+skills.Reference("automations.md")+skills.Reference("runtime.md")+skills.Reference("ui.md"), "\r\n", "\n")
	_, tail, _ := strings.Cut(document, heading)
	_, body, _ := strings.Cut(tail, "```json\n")
	data, _, ok := strings.Cut(body, "\n```")
	if !ok {
		t.Fatalf("missing example for %s", heading)
	}
	return data
}

func TestSkillOfflinePreview(t *testing.T) {
	widget, err := skills.Resource("examples/next-class-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _, standalone := runOK(t, string(widget), "-")
	if len(standalone) != 1 || standalone[0].LocalWidget != nil {
		t.Fatal("expected a standalone View v2 example")
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(skillJSONExample(t, "### Example program")), &input); err != nil {
		t.Fatal(err)
	}
	source := input["source"].(string)
	delete(input, "source")
	b, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	manifest := writeFile(t, "manifest.json", string(b))
	fixture := writeFile(t, "fixture.json", skillJSONExample(t, "### Local preview"))
	_, _, rows := runOK(t, source, "--manifest", manifest, "--fixture", fixture, "-")
	if len(rows) != 1 || !bytes.Contains(rows[0].View, []byte(`"text":"8"`)) {
		t.Fatalf("expected to count a book, got %+v", rows)
	}
	runOK(t, skillJSONExample(t, "## View document"), "-")
}

func TestSkillLongServiceName(t *testing.T) {
	// Exercise the documented HTTP mock through JS and the actual PNG renderer.
	// The input is valid even when the compact layout has to truncate it.
	const program = `export function run() {
		const response = orbipin.fetch("https://example.com/status");
		const name = JSON.parse(response.body).name;
		const label = {type:"text", text:name, maxLines:1};
		orbipin.surface.publish({
			title:"Uptime", presentations:["widget","live_activity"],
			view:{version:2, root:label, variants:{
				islandCompactLeading:label,
				islandCompactTrailing:{type:"text", text:"OK"}
			}}
		});
	}`
	spec := writeFile(t, "manifest.json", `{"name":"uptime","permissions":{"surfaces":true,"http":["example.com"]}}`)
	long := writeFile(t, "long.json", skillJSONExample(t, "#### Test changing values"))
	dir := filepath.Join(t.TempDir(), "draft-long")
	args := []string{"--manifest", spec, "--fixture", long, "--out", dir, "-"}
	var logs bytes.Buffer
	if err := run(t.Context(), args, strings.NewReader(program), io.Discard, &logs); err != nil {
		t.Fatalf("preview: %v (%s)", err, logs.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, "images", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Frames []struct {
			Target   string
			Warnings []string
		}
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"widgetSmall", "islandCompactLeading"} {
		found := false
		for _, frame := range report.Frames {
			if frame.Target == target && slices.Contains(frame.Warnings, "Text may truncate at this size") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing %s truncation warning: %+v", target, report.Frames)
		}
	}
}

func TestDeadlinesAndHelp(t *testing.T) {
	for _, script := range []string{"while(true){} export function run(ctx){}", "export function run(ctx){while(true){}}"} {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
		err := run(ctx, []string{"-"}, strings.NewReader(script), &bytes.Buffer{}, &bytes.Buffer{})
		cancel()
		if err == nil || !strings.Contains(err.Error(), "deadline") {
			t.Fatalf("want timeout, got %v", err)
		}
	}
	if err := run(t.Context(), []string{"--help"}, nil, &bytes.Buffer{}, &bytes.Buffer{}); !errors.Is(err, flag.ErrHelp) {
		t.Fatal(err)
	}
}

func TestRenderPrivateDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new preview")
	clock := writeFile(t, "clock.json", `{"now":"2026-12-20T10:00:00.125+08:00"}`)
	script := `export function run(ctx) {
		orbipin.surface.publish({title:"private title", presentations:["live_activity"],
		  view:{version:2,root:{type:"timer",target:"2026-12-20T10:10:00+08:00"}}});
	}`
	args := []string{"--fixture", clock, "--out", dir, "--appearance", "dark", "-"}
	var out, logs bytes.Buffer
	if err := run(t.Context(), args, strings.NewReader(script), &out, &logs); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(dir, "surfaces.json")
	overview := filepath.Join(dir, "images", "overview.png")
	if out.String() != snapshot+"\n"+overview+"\n" {
		t.Fatalf("expected only paths, got %q", out.String())
	}
	if runtime.GOOS != "windows" {
		for name, mode := range map[string]os.FileMode{dir: 0700, snapshot: 0600} {
			info, err := os.Stat(name)
			if err != nil || info.Mode().Perm() != mode {
				t.Fatalf("not private: %s", name)
			}
		}
	}
	data, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	copy, _, surfaces := runOK(t, string(data), "-")
	if copy != string(data) || len(surfaces) != 1 || surfaces[0].CreatedAt != "2026-12-20T02:00:00.125Z" {
		t.Fatal("snapshot did not preserve the fixture timestamp or round-trip")
	}
	encoded, err := os.ReadFile(overview)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.DecodeConfig(bytes.NewReader(encoded)); err != nil {
		t.Fatalf("invalid preview PNG: %v", err)
	}
	out.Reset()
	err = run(t.Context(), args, strings.NewReader(script), &out, &logs)
	if !errors.Is(err, os.ErrExist) || out.Len() != 0 {
		t.Fatalf("existing directory: %v", err)
	}
	if after, err := os.ReadFile(snapshot); err != nil || !bytes.Equal(after, data) {
		t.Fatal("snapshot overwritten")
	}
}

func TestPreviewOptions(t *testing.T) {
	var out, logs bytes.Buffer
	if err := run(t.Context(), []string{"--font-license"}, nil, &out, &logs); err != nil || out.Len() == 0 || out.String() != preview.FontLicense {
		t.Fatalf("font license: %v", err)
	}
	dir := filepath.Join(t.TempDir(), "draft")
	for _, tc := range []struct {
		args  []string
		match string
	}{
		{[]string{"--appearance", "auto", "--out", dir, "-"}, "--appearance"},
		{[]string{"--out=", "-"}, "new directory"},
		{[]string{"--out", dir, "-"}, "no surfaces"},
	} {
		out.Reset()
		err := run(t.Context(), tc.args, strings.NewReader(`{"surfaces":[]}`), &out, &logs)
		if err == nil || !strings.Contains(err.Error(), tc.match) || out.Len() != 0 {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("unexpected output directory")
		}
	}
	_, msg, surfaces := runOK(t, `{"surfaces":[]}`, "-")
	if len(surfaces) != 0 || !strings.Contains(msg, "no surfaces") {
		t.Fatal("missing empty snapshot warning")
	}
}

func TestNotificationPreviewAndSnapshot(t *testing.T) {
	const program = `export function run(){orbipin.notify({key:"m1-early",title:"设计基础",body:"还有 5 分钟开始"})}`
	manifest := writeFile(t, "manifest.json", `{"permissions":{"notifications":true,"surfaces":false}}`)
	raw, logs, rows := runOK(t, program, "--manifest", manifest, "-")
	if len(rows) != 0 || logs != "" || !strings.Contains(raw, `"notifications":[{"key":"m1-early"`) {
		t.Fatalf("unexpected notification preview: %s %q", raw, logs)
	}
	dir := filepath.Join(t.TempDir(), "notification")
	var out, stderr bytes.Buffer
	if err := run(t.Context(), []string{"--out", dir, "-"}, strings.NewReader(raw), &out, &stderr); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "surfaces.json")); err != nil || string(data) != raw {
		t.Fatal("notification snapshot changed")
	}
	for _, mode := range []string{"light", "dark"} {
		if _, err := os.Stat(filepath.Join(dir, "images", "01-notification-"+mode+".png")); err != nil {
			t.Fatal(err)
		}
	}
	for _, invalid := range []string{program, `{"notifications":[{}]}`, `{"notifications":[{},{}]}`, `{"notifications":[{"key":"k","title":"t","body":"b","extra":42}]}`} {
		out.Reset()
		if err := run(t.Context(), []string{"-"}, strings.NewReader(invalid), &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("unexpected notification without permission or valid snapshot")
		}
	}
}

func TestPreviewTapDestinations(t *testing.T) {
	manifest := writeFile(t, "manifest.json", `{"permissions":{"notifications":true,"surfaces":true}}`)
	const program = `export function run(){
		orbipin.notify({key:"submitted",title:"Ready",body:"Open on device",onTap:{url:"http://nas.local:8000/项目?id=1&n=2"}});
		orbipin.surface.publish({title:"Card",view:{version:2,onTap:{url:"custom://"},root:{type:"link",label:"Open",url:"myapp://go",style:"secondary"}}});
	}`
	out, logs, rows := runOK(t, program, "--manifest", manifest, "-")
	if logs != "" || len(rows) != 1 || !strings.Contains(out, `"onTap":{"url":"http://nas.local:8000/项目?id=1&n=2"}`) || !strings.Contains(string(rows[0].View), "custom://") {
		t.Fatal("preview lost tap targets or logged a private destination")
	}
	if copy, logs, _ := runOK(t, out, "-"); logs != "" || copy != out {
		t.Fatal("tap destination changed in snapshot")
	}
	for _, target := range []string{"javascript:sensitive", "http://example.org/%00sensitive", "data:sensitive"} {
		payload := strings.Replace(out, "http://nas.local:8000/项目?id=1&n=2", target, 1)
		var stdout, stderr bytes.Buffer
		err := run(t.Context(), []string{"-"}, strings.NewReader(payload), &stdout, &stderr)
		if err == nil || strings.Contains(err.Error()+stderr.String(), "sensitive") || stdout.Len() != 0 {
			t.Fatal("accepted or leaked invalid notification target")
		}
	}
}

func TestNotificationActionPreview(t *testing.T) {
	const src = `export function run(){orbipin.notify({key:"check",title:"Title",body:"Body",onTap:{actionId:"confirm",params:{value:"1"}}})}`
	trigger := `{"kind":"action","config":{"actionId":"confirm"}}`
	manifest := func(triggers string) string {
		return writeFile(t, "manifest.json", `{"permissions":{"notifications":true,"surfaces":false},"triggers":[`+triggers+`]}`)
	}
	raw, logs, _ := runOK(t, src, "--manifest", manifest(trigger), "-")
	if logs != "" || !strings.Contains(raw, `"onTap":{"actionId":"confirm","params":{"value":"1"}}`) {
		t.Fatal("missing action preview")
	}
	if copy, _, _ := runOK(t, raw, "-"); copy != raw {
		t.Fatal("action lost on replay")
	}
	for _, spec := range []string{"", trigger + "," + trigger} {
		var out, logs bytes.Buffer
		if err := run(t.Context(), []string{"--manifest", manifest(spec), "-"}, strings.NewReader(src), &out, &logs); err == nil || out.Len() > 0 {
			t.Fatal("accepted missing or duplicate trigger")
		}
	}
}
