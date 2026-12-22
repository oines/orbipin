package api_test

import (
	"bytes"
	"encoding/json"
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
	if row["programId"] != nil || row["localWidget"] != nil || row["view"].(map[string]any)["version"] != float64(2) {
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

func testWidgetEditor(t *testing.T, e *testEnv, token, device, other string) {
	t.Helper()
	const path = "/api/v1/widgets"
	for _, name := range []string{"widgets", "automations", "runtime", "requests", "ui", "local-ui", "preview", "live-activities", "notifications", "api"} {
		code, data := e.raw("GET", "/references/"+name+".md", "", nil)
		if code != 200 || len(data) == 0 || bytes.Contains(data, []byte(token)) {
			t.Fatalf("missing or private %s", name)
		}
	}
	code, sdk := e.raw("GET", "/ui.js", "", nil)
	if code != 200 || string(sdk) != skills.UI {
		t.Fatal("SDK not in sync")
	}
	e.mustStatus(403, "GET", path, device, nil)
	e.mustStatus(401, "GET", path, "", nil)
	code, example := e.raw("GET", "/examples/counter.json", "", nil)
	var in map[string]any
	if code != 200 || json.Unmarshal(example, &in) != nil {
		t.Fatal("public example not usable")
	}
	e.mustStatus(400, "POST", path, token, map[string]any{"title": "abc", "source": "render", "key": "a", "operations": []string{"github.read"}})
	saved := e.mustStatus(201, "POST", path, token, in)
	id := saved["id"].(string)
	if saved["programId"] != nil || saved["view"].(map[string]any)["version"] != float64(2) || saved["cardId"] != id {
		t.Fatalf("missing standalone fallback: %#v", saved)
	}
	endpoint := path + "/" + id
	if other != "" {
		e.mustStatus(404, "GET", endpoint, other, nil)
		e.mustStatus(404, "PUT", endpoint+"/data", other, map[string]any{"data": map[string]any{}})
	}
	e.mustStatus(409, "POST", path, token, in)
	in["expectedVersion"] = saved["version"]
	delete(in, "data")
	in["title"] = "Renamed"
	edit := e.mustStatus(200, "PUT", endpoint, token, in)
	if edit["title"] != "Renamed" || edit["id"] != id || edit["localWidget"].(map[string]any)["data"].(map[string]any)["label"] != "Today" {
		t.Fatal("edit changed identity or data")
	}
	e.mustStatus(409, "PUT", endpoint, token, in)
	e.mustStatus(409, "PUT", "/api/v1/surfaces/"+id, token, map[string]any{"title": "from old editor"})
	e.mustStatus(200, "PUT", endpoint+"/data", token, map[string]any{"data": map[string]any{"label": "Updated"}})
	deviceState := e.mustStatus(200, "GET", "/api/v1/device/state", device, nil)
	seen := false
	for _, entry := range deviceState["surfaces"].([]any) {
		sf := entry.(map[string]any)
		if sf["id"] != id {
			continue
		}
		local := sf["localWidget"].(map[string]any)
		if local["source"] != in["source"] || local["state"] != nil || local["data"].(map[string]any)["label"] != "Updated" {
			t.Fatal("widget state or source mismatch")
		}
		seen = true
	}
	if !seen {
		t.Fatal("device never received widget")
	}
	e.mustStatus(200, "DELETE", endpoint, token, nil)
	e.mustStatus(404, "GET", endpoint, token, nil)
}
