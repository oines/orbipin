package api_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/orbipin/orbipin/skills"
)

func TestDefaultSkillWidgetIsStandaloneViewV2(t *testing.T) {
	e := newTestEnv(t)
	token := e.newAgentToken("dashboard")
	code, example := e.raw("GET", "/examples/next-class-v2.json", "", nil)
	if code != 200 || !bytes.Contains([]byte(skills.Template), []byte("/examples/next-class-v2.json")) {
		t.Fatal("default widget example missing from skill or public resources")
	}
	const path = "/api/v1/surfaces"
	published := e.mustStatus(201, "POST", path, token, example)
	id := published["id"].(string)
	row := e.mustStatus(200, "GET", path+"/"+id, token, nil)
	if row["programId"] != nil || row["localWidget"] != nil || row["script"] != nil || row["data"] != nil || row["view"].(map[string]any)["version"] != float64(2) {
		t.Fatal("the default example should not require a program or a local script")
	}
	updated := e.mustStatus(200, "PUT", path+"/"+id, token, map[string]string{"title": "Schedule"})
	if updated["id"] != id || updated["cardId"] != row["cardId"] || updated["title"] != "Schedule" {
		t.Fatal("editing the v2 widget changed its identity")
	}
}

func TestWidgetEditor(t *testing.T) {
	e := newTestEnv(t)
	token := e.newAgentToken("widget editor")
	_, phone := e.pairDevice()
	testWidgetEditor(t, e, token, phone, "")
}

const scriptCounter = `function render(ctx) {
  return {version:2,root:{type:"vstack",children:[
    {type:"text",text:ctx.data.label+" "+(ctx.state.n??0)},
    {type:"button",label:"Add",actionId:"add",params:{amount:"1"}}
  ]},onTap:{actionId:"add"}}
}
function onAction(ctx) { ctx.state.n=(ctx.state.n??0)+1 }`

func testWidgetEditor(t *testing.T, e *testEnv, token, device, other string) {
	t.Helper()
	const path = "/api/v1/surfaces"
	in := map[string]any{"title": "Counter", "key": "starter", "script": scriptCounter, "data": map[string]string{"label": "Today"}}
	saved := e.mustStatus(201, "POST", path, token, in)
	id := saved["id"].(string)
	endpoint := path + "/" + id
	if saved["cardId"] != id || saved["programId"] != nil || saved["script"] != scriptCounter || firstText(saved["view"]) != "Today 0" {
		t.Fatalf("incorrect initial script surface: %v", saved)
	}
	if other != "" {
		e.mustStatus(404, "GET", endpoint, other, nil)
		e.mustStatus(404, "PUT", endpoint, other, map[string]any{"data": map[string]string{"label": "Not yours"}})
	}
	e.mustStatus(403, "GET", endpoint, device, nil)
	e.mustStatus(401, "POST", path, "", in)
	if errCode(e.mustStatus(409, "POST", path, token, in)) != "duplicate_key" {
		t.Fatal("reinstall can replace an existing script")
	}
	e.mustStatus(409, "POST", path, token, map[string]any{"key": "starter", "title": "Replaced", "view": saved["view"]})
	next := e.mustStatus(200, "PUT", endpoint, token, map[string]any{"data": map[string]string{"label": "Updated"}, "expectedVersion": saved["version"]})
	if next["id"] != id || next["cardId"] != id || firstText(next["view"]) != "Updated 0" || next["script"] != scriptCounter {
		t.Fatal("data edit did not refresh the same surface", next)
	}
	e.mustStatus(409, "PUT", endpoint, token, map[string]any{"title": "Stale", "expectedVersion": saved["version"]})
	e.mustStatus(400, "PUT", endpoint, token, map[string]any{"script": "function render(){throw Error('bad edit')}"})
	e.mustStatus(400, "PUT", endpoint, token, map[string]any{"view": saved["view"]})
	e.mustStatus(400, "PUT", endpoint, token, map[string]any{"presentations": []string{"live_activity"}})
	e.mustStatus(409, "PUT", endpoint, token, map[string]string{"key": "different"})
	current := e.mustStatus(200, "GET", endpoint, token, nil)
	if current["version"] != next["version"] || current["data"].(map[string]any)["label"] != "Updated" {
		t.Fatal("failed edit committed")
	}
	e.mustStatus(200, "PUT", endpoint, token, map[string]any{"title": "Renamed", "expectedVersion": next["version"]})
	state := e.mustStatus(200, "GET", "/api/v1/device/state", device, nil)
	seen := false
	for _, entry := range state["surfaces"].([]any) {
		sf := entry.(map[string]any)
		if sf["id"] != id {
			continue
		}
		seen = true
		if sf["title"] != "Renamed" || sf["script"] != scriptCounter || sf["data"].(map[string]any)["label"] != "Updated" || sf["state"] != nil || sf["localWidget"] != nil {
			t.Fatal("incorrect device snapshot", sf)
		}
		doc := sf["view"].(map[string]any)
		if doc["version"] != float64(2) || doc["onTap"] != nil || firstText(doc) != "Updated 0" || viewAction(sf, "add") {
			t.Fatal("actionable legacy projection", doc)
		}
	}
	if !seen {
		t.Fatal("missing device surface")
	}
	for _, revision := range []int{0, 1, 3} {
		e.mustStatus(409, "POST", "/api/v1/actions", device, map[string]any{"surfaceId": id, "actionId": "add", "widgetVersion": revision, "params": map[string]string{"private": "device-only"}})
	}
	events := e.mustStatus(200, "GET", "/api/v1/events?type=action.received&surfaceId="+id, token, nil)
	if len(events["events"].([]any)) != 0 {
		t.Fatal("local click was recorded")
	}
	e.mustStatus(204, "DELETE", "/api/v1/cards/"+id+"?scope=widget", device, nil)
	e.mustStatus(404, "GET", endpoint, token, nil)
}

func TestScriptSurfaceValidation(t *testing.T) {
	e := newTestEnv(t)
	token := e.newAgentToken("author")
	const path = "/api/v1/surfaces"
	const valid = `function render(ctx){return {version:2,root:{type:"text",text:String(ctx.now)}}}`
	for _, patch := range []map[string]any{
		{"script": nil}, {"script": ""}, {"script": "   "}, {"script": "function render(){}"}, {"script": "function render(){return {version:3,root:{type:'text',text:'old'}}}"},
		{"script": strings.Repeat(" ", 32<<10) + valid},
		{"key": ""}, {"title": ""}, {"data": nil}, {"data": []any{}}, {"data": map[string]any{"label": strings.Repeat("a", 64<<10)}},
		{"presentations": []string{"live_activity"}}, {"view": map[string]any{"version": 2, "root": map[string]string{"type": "text", "text": "mixed"}}},
		{"automationId": "p1"}, {"programId": "p1"}, {"hosts": []string{"example.org"}}, {"operations": []string{"calendar.list"}}, {"state": map[string]any{}}, {"localWidget": map[string]any{}},
	} {
		input := map[string]any{"title": "Probe", "key": "probe", "script": valid}
		for k, v := range patch {
			input[k] = v
		}
		e.mustStatus(400, "POST", path, token, input)
	}
	saved := e.mustStatus(201, "POST", path, token, map[string]string{"title": "Valid", "key": "probe", "script": valid})
	if len(saved["data"].(map[string]any)) != 0 {
		t.Fatal("missing default data")
	}
	for _, p := range []string{"/api/v1/widgets", "/api/v1/widgets/" + saved["id"].(string), path + "/" + saved["id"].(string) + "/data", "/ui.js"} {
		if code, _ := e.raw("GET", p, token, nil); code != 404 {
			t.Errorf("obsolete endpoint still active: %s %d", p, code)
		}
	}
}

func TestStandaloneSurfaceConversionPreservesPreferences(t *testing.T) {
	e := newTestEnv(t)
	_, device := e.pairDevice()
	agent := e.newAgentToken("author")
	const path = "/api/v1/surfaces"
	original := e.mustStatus(201, "POST", path, agent, plainCard("widget"))
	id, card := original["id"].(string), original["cardId"].(string)
	e.mustStatus(200, "PATCH", "/api/v1/cards/"+card, device, map[string]any{"paused": true, "locations": []string{}})
	local := e.mustStatus(200, "PUT", path+"/"+id, agent, map[string]any{"script": scriptCounter, "data": map[string]string{"label": "Lessons"}})
	e.restart()
	loaded := e.mustStatus(200, "GET", path+"/"+id, agent, nil)
	if loaded["script"] != scriptCounter || firstText(loaded["view"]) != "Lessons 0" {
		t.Fatal(loaded)
	}
	static := e.mustStatus(200, "PUT", path+"/"+id, agent, map[string]any{"script": "", "view": original["view"]})
	if static["script"] != nil || static["data"] != nil {
		t.Fatal("static conversion retained script or data")
	}
	for _, row := range []map[string]any{local, loaded, static} {
		if row["id"] != id || row["cardId"] != card || row["paused"] != true || len(row["locations"].([]any)) != 0 {
			t.Fatal("lost surface identity or preferences", row)
		}
	}
}
