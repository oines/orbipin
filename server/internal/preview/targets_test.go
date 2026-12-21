package preview

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/orbipin/orbipin/server/internal/model"
)

func targetSet(t *testing.T, raw string, presentations ...string) map[string]Target {
	t.Helper()
	sf := model.Surface{View: json.RawMessage(raw), Title: "Fallback", Presentations: presentations}
	frames, err := Targets(sf)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Target{}
	for _, f := range frames {
		if f.Key == "" || f.Root == nil || got[f.Key].Key != "" {
			t.Fatalf("invalid or duplicate target %+v", f)
		}
		if f.Dark != strings.HasPrefix(f.Key, "island") {
			t.Fatalf("unexpected appearance for %s", f.Key)
		}
		got[f.Key] = f
	}
	return got
}

func TestTargetBindingsAndConditions(t *testing.T) {
	frames := targetSet(t, `{
		"version":2,"data":{"name":"专注","count":2,"done":false,"series":[0.2,0.8],"tint":"brand"},
		"root":{"type":"vstack","children":[
			{"type":"text","text":"hidden","when":{"ref":"done"}},
			{"type":"text","text":"missing","when":{"ref":"absent","op":"ne","value":0}},
			{"type":"hstack","when":{"all":[{"ref":"done","op":"exists"},{"not":{"ref":"done"}},
				{"any":[{"ref":"count","op":"gt","value":10},{"ref":"count","op":"gte","value":2}]}]},
			 "children":[
				{"type":"button","label":{"$ref":"name"},"actionId":"continue","disabled":{"$ref":"done"},
				 "params":{"label":{"$ref":"name"}},"when":{"ref":"name","op":"eq","value":"专注"}},
				{"type":"text","text":"hide me","when":{"ref":"count","op":"lt","value":2}}
			]},
			{"type":"sparkline","values":{"$ref":"series"},"color":{"$ref":"tint"},"when":{"ref":"series"}}
		]},
		"variants":{"widgetSmall":{"type":"badge","text":{"$ref":"name"},"tone":{"$ref":"tint"}}}
	}`)
	if len(frames) != 6 || frames["widgetSmall"].Root["tone"] != "brand" {
		t.Fatalf("unexpected frames: %+v", frames)
	}
	root := frames["widgetMedium"].Root
	children := root["children"].([]any)
	if len(children) != 2 {
		t.Fatalf("unexpected visible rows: %v", children)
	}
	controls := children[0].(Node)["children"].([]any)
	button := controls[0].(Node)
	if len(controls) != 1 || button["params"].(Node)["label"] != "专注" || button["disabled"] != false {
		t.Fatalf("bad bound controls: %v", controls)
	}
	if values := children[1].(Node)["values"].([]any); len(values) != 2 || values[1] != 0.8 {
		t.Fatalf("bad values: %v", values)
	}
	out, _ := json.Marshal(frames)
	if bytes.Contains(out, []byte(`"$ref"`)) || bytes.Contains(out, []byte(`"when"`)) {
		t.Fatal("unresolved document")
	}
}

func TestTargetIslandAndLockFallbacks(t *testing.T) {
	frames := targetSet(t, `{"version":2,"root":{"type":"hstack","children":[
		{"type":"symbol","name":"bolt.fill"},{"type":"text","text":"Power"},
		{"type":"progress","value":0.42,"color":"accent"}]},
		"variants":{"lockScreen":{"type":"text","text":"Lock"},
		            "menuBar":{"type":"text","text":"Menu"},
		            "widgetExtraLarge":{"type":"text","text":"XL"}}}`, "widget", "live_activity")
	if len(frames) != 12 || frames["widgetExtraLarge"].W != 720 || frames["menuBar"].Root["text"] != "Menu" {
		t.Fatal("missing opt-in target")
	}
	circular := frames["lockScreenCircular"].Root
	if circular["type"] != "gauge" || circular["color"] != "accent" || circular["value"] != 0.42 {
		t.Fatalf("bad circular gauge: %v", circular)
	}
	inline := frames["lockScreenInline"].Root["children"].([]any)
	if inline[0].(Node)["name"] != "bolt.fill" || inline[1].(Node)["text"] != "Power" {
		t.Fatalf("bad inline summary: %v", inline)
	}
	compact := frames["islandCompactLeading"].Root["children"].([]any)
	if compact[1].(Node)["minLength"] != float64(104) || compact[2].(Node)["children"].([]any)[1].(Node)["text"] != "42%" {
		t.Fatalf("bad compact island: %v", compact)
	}
	expanded := frames["islandExpandedBottom"].Root["children"].([]any)
	if len(expanded) != 2 || expanded[1].(Node)["text"] != "Lock" {
		t.Fatal("absent expanded regions must use the lock screen")
	}
}

func TestTargetExplicitRegions(t *testing.T) {
	frames := targetSet(t, `{"version":2,"root":{"type":"text","text":"Root"},"variants":{
		  "islandMinimal":{"type":"symbol","name":"flag"},
		  "islandExpandedTrailing":{"type":"badge","text":"12"},
		  "islandExpandedCenter":{"type":"text","text":"Center"}}}`, "live_activity")
	if len(frames) != 4 || frames["lockScreen"].Root["text"] != "Root" {
		t.Fatal("unexpected presentation fallback")
	}
	row := frames["islandCompactLeading"].Root["children"].([]any)
	if row[0].(Node)["children"].([]any)[0].(Node)["name"] != "flag" || len(row[2].(Node)["children"].([]any)) != 1 {
		t.Fatal("explicit minimal should supply only the leading slot")
	}
	expanded := frames["islandExpandedBottom"].Root["children"].([]any)
	band := expanded[0].(Node)["children"].([]any)
	column := band[1].(Node)["children"].([]any)
	if len(expanded) != 1 || column[1].(Node)["text"] != "Center" {
		t.Fatal("explicit regions must suppress root fallback")
	}
}

func TestTargetRejectsInvalidBindingsAndStructure(t *testing.T) {
	for _, raw := range []string{
		`{"version":2,"root":{"type":"text","text":{"$ref":"missing"}}}`,
		`{"version":2,"root":{"type":"hstack","children":[null]}}`,
		`{"version":2,"root":{"type":"hstack","children":[]},"extra":1}`,
		strings.Repeat(" ", 32768) + `{}`,
	} {
		if _, err := Targets(model.Surface{View: json.RawMessage(raw)}); err == nil {
			t.Fatal("invalid draft accepted")
		}
	}
	// Repeated keys must have the same last-value behavior as view.Validate.
	targetSet(t, `{"version":2,"root":{"children":"ignored"},"root":{"type":"spacer"}}`)
}
