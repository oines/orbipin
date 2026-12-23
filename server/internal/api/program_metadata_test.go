package api_test

import (
	"reflect"
	"strings"
	"testing"
)

func TestProgramMetadataLifecycle(t *testing.T) {
	e := newTestEnv(t)
	agent := e.newAgentToken("programs")
	const path = "/api/v1/programs"
	descriptions := map[string]any{
		"displayName": "计数器", "symbol": "number.circle",
		"behaviors": []any{"每次点按增加一次"},
		"actions":   map[string]any{"inc": "加一"},
	}
	input := map[string]any{"name": "counter-demo", "source": counterSource}
	check := func(got map[string]any) {
		t.Helper()
		for k, v := range descriptions {
			if !reflect.DeepEqual(got[k], v) {
				t.Errorf("incorrect %s", k)
			}
		}
		if _, ok := got["versions"]; ok {
			t.Fatal("program history returned")
		}
	}
	for k, v := range descriptions {
		input[k] = v
	}
	created := e.mustStatus(201, "POST", path, agent, input)
	check(created)
	url := path + "/" + created["id"].(string)
	e.mustStatus(200, "PATCH", url, agent, map[string]any{"enabled": false})
	e.restart()
	listing := e.mustStatus(200, "GET", path, testAdminToken, nil)["programs"].([]any)
	if len(listing) != 1 {
		t.Fatalf("expected 1 program, got %d", len(listing))
	}
	summary := listing[0].(map[string]any)
	check(summary)
	if _, ok := summary["source"]; ok || summary["enabled"] != false {
		t.Fatal("wrong disabled program summary")
	}
	current := e.mustStatus(200, "GET", url, agent, nil)
	check(current)
	if current["source"] != counterSource {
		t.Fatal("missing current source")
	}
	descriptions["behaviors"] = []any{"显示当前计数"}
	changed := e.mustStatus(200, "PUT", url, agent, map[string]any{"behaviors": descriptions["behaviors"], "expectedUpdatedAt": current["updatedAt"]})
	check(changed)
	if changed["latestVersion"] != current["latestVersion"] || changed["updatedAt"] == current["updatedAt"] {
		t.Fatal("wrong metadata edit boundary")
	}
	e.mustStatus(409, "PUT", url, agent, map[string]any{"displayName": "冲突", "expectedUpdatedAt": current["updatedAt"]})
	// Existing Agents can replace a script without having to copy or guess
	// descriptions. Old explanations must not survive a source change.
	replaced := e.mustStatus(200, "PUT", url, agent, map[string]any{"source": counterSource + "\n// changed"})
	delete(descriptions, "behaviors")
	delete(descriptions, "actions")
	check(replaced)
	if replaced["actions"] != nil || replaced["behaviors"] != nil {
		t.Fatal("stale behavior descriptions")
	}
	descriptions["behaviors"] = []any{"点按后更新"}
	restored := e.mustStatus(200, "PUT", url, agent, map[string]any{"source": counterSource, "behaviors": descriptions["behaviors"]})
	check(restored)
	cleared := e.mustStatus(200, "PUT", url, agent, map[string]any{"displayName": "", "symbol": "", "behaviors": []any{}, "actions": map[string]string{}})
	for _, key := range []string{"displayName", "symbol", "behaviors", "actions", "versions"} {
		if _, ok := cleared[key]; ok {
			t.Fatalf("unexpected %s", key)
		}
	}
}
func TestProgramMetadataValidation(t *testing.T) {
	e := newTestEnv(t)
	token := e.newAgentToken("review")
	const path = "/api/v1/programs"
	p := e.mustStatus(201, "POST", path, token, map[string]string{"name": "regular", "source": counterSource})
	url := path + "/" + p["id"].(string)
	for field, bad := range map[string]any{"displayName": "one\ntwo", "symbol": "https://example.test", "behaviors": []string{" "}, "actions": map[string]string{"invalid": strings.Repeat("a", 121)}} {
		err := e.mustStatus(400, "PUT", url, token, map[string]any{field: bad})
		if errCode(err) != "invalid_metadata" {
			t.Errorf("unexpected validation for %s", field)
		}
		e.mustStatus(400, "POST", path, token, map[string]any{"name": "draft", "source": counterSource, field: bad})
	}
	if e.mustStatus(200, "GET", url, token, nil)["updatedAt"] != p["updatedAt"] {
		t.Fatal("invalid metadata changed the program")
	}
}

func TestProgramPatchRejectsMixedOrUnsupportedFields(t *testing.T) {
	e := newTestEnv(t)
	token := e.newAgentToken("agent")
	p := e.mustStatus(201, "POST", "/api/v1/programs", token, map[string]string{"name": "first", "source": counterSource})
	path := "/api/v1/programs/" + p["id"].(string)
	for _, bad := range []string{`{"enabled":false,"source":"wrong"}`, `{"enabled":false,"permissions":{}}`, `{"name":"other","triggers":[]}`, `{"name":"other","displayName":null}`, `{"name":"other","enabled":null}`, `{"enabled":"true"}`, `{"enabled":false,"other":1}`, `{}`} {
		if code := errCode(e.mustStatus(400, "PATCH", path, token, bad)); code != "invalid_patch" {
			t.Fatalf("patch %s returned %s", bad, code)
		}
	}
	valid := e.mustStatus(200, "PATCH", path, token, map[string]any{"enabled": false, "name": "other", "expectedUpdatedAt": p["updatedAt"]})
	if valid["name"] != "other" || valid["enabled"] != false {
		t.Fatal(valid)
	}
	e.mustStatus(409, "PATCH", path, token, map[string]any{"enabled": true, "expectedUpdatedAt": p["updatedAt"]})
}
