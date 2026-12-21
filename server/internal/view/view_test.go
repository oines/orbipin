package view

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/orbipin/orbipin/server/internal/apns"
)

func loadSampleView(t *testing.T) json.RawMessage {
	t.Helper()
	b, err := os.ReadFile("../../../protocol/examples/sample-surface.json")
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}
	var m struct {
		View json.RawMessage `json:"view"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("parse sample: %v", err)
	}
	return m.View
}

func TestSampleViewIsValid(t *testing.T) {
	if err := Validate(loadSampleView(t)); err != nil {
		t.Fatalf("sample view invalid: %v", err)
	}
}

func TestViewRejectsUnknownTypeFieldsAndVersion(t *testing.T) {
	cases := []string{
		`{"version":2,"root":{"type":"text","text":"ok","bogus":1}}`,
		`{"version":2,"root":{"type":"script","code":"alert(1)"}}`,
		`{"version":1,"root":{"type":"text","text":"old version"}}`,
		`{"version":2,"root":{"type":"text","text":"x"},"extra":true}`,
		`{"version":2,"root":{"type":"button","label":"X","actionId":"go","params":{"a":1}}}`,
		`{"version":2,"root":{"type":"vstack","children":[{"type":"text","text":"x"}]},"variants":{"unknown":{}}}`,
		`{"version":2,"root":{"type":"stack","direction":"vertical","children":[]}}`,
	}
	for i, raw := range cases {
		if err := Validate(json.RawMessage(raw)); err == nil {
			t.Fatalf("case %d: expected error for %s", i, raw)
		}
	}
}

func TestDataBindingResolvesAndTypeChecks(t *testing.T) {
	ok := json.RawMessage(`{
		"version": 2,
		"data": {
			"title": "Hello",
			"progress": 0.5,
			"color": "success",
			"trend": [1, 2, 3],
			"room": "A302",
			"flag": true
		},
		"root": {
			"type": "vstack",
			"gap": 8,
			"children": [
				{"type": "text", "text": {"$ref": "title"}, "color": {"$ref": "color"}, "maxLines": 1},
				{"type": "progress", "value": {"$ref": "progress"}},
				{"type": "sparkline", "values": {"$ref": "trend"}, "frame": {"width": "fill", "height": 32}},
				{"type": "button", "label": "Go", "actionId": "go", "params": {"room": {"$ref": "room"}}, "disabled": {"$ref": "flag"}},
				{"type": "text", "text": "shown", "when": {"all": [{"ref": "flag", "op": "eq", "value": true}, {"ref": "progress", "op": "gte", "value": 0.5}]}}
			]
		}
	}`)
	if err := Validate(ok); err != nil {
		t.Fatalf("expected valid bound view: %v", err)
	}

	bad := []string{
		// missing data key
		`{"version":2,"root":{"type":"text","text":{"$ref":"missing"}}}`,
		// resolved type mismatch
		`{"version":2,"data":{"title":3},"root":{"type":"text","text":{"$ref":"title"}}}`,
		`{"version":2,"data":{"n":"x"},"root":{"type":"progress","value":{"$ref":"n"}}}`,
		`{"version":2,"data":{"c":"magenta"},"root":{"type":"text","text":"x","color":{"$ref":"c"}}}`,
		// ref inside structural field is not resolved
		`{"version":2,"data":{"p":8},"root":{"type":"vstack","gap":{"$ref":"p"},"children":[]}}`,
		// bad data types
		`{"version":2,"data":{"bad-key":"x"},"root":{"type":"text","text":"x"}}`,
		`{"version":2,"data":{"nested":{"a":1}},"root":{"type":"text","text":"x"}}`,
		`{"version":2,"data":{"arr":["x"]},"root":{"type":"text","text":"x"}}`,
	}
	for i, raw := range bad {
		if err := Validate(json.RawMessage(raw)); err == nil {
			t.Fatalf("bad case %d: expected error for %s", i, raw)
		}
	}
}

func TestConditionValidation(t *testing.T) {
	valid := []string{
		`{"version":2,"data":{"on":true,"n":3,"s":"x"},"root":{"type":"vstack","children":[
			{"type":"text","text":"a","when":{"ref":"on"}},
			{"type":"text","text":"b","when":{"ref":"missing","op":"exists"}},
			{"type":"text","text":"c","when":{"ref":"n","op":"gt","value":2}},
			{"type":"text","text":"d","when":{"not":{"ref":"s","op":"eq","value":"y"}}}
		]}}`,
	}
	for i, raw := range valid {
		if err := Validate(json.RawMessage(raw)); err != nil {
			t.Fatalf("valid case %d: %v", i, err)
		}
	}
	invalid := []string{
		`{"version":2,"root":{"type":"text","text":"x","when":{"ref":"a"}}}`, // when on root
		`{"version":2,"data":{"n":1},"root":{"type":"vstack","children":[{"type":"text","text":"x","when":{"ref":"n","op":"bad"}}]}}`,
		`{"version":2,"data":{"s":"x"},"root":{"type":"vstack","children":[{"type":"text","text":"x","when":{"ref":"s","op":"gt","value":1}}]}}`,
		`{"version":2,"data":{"n":1},"root":{"type":"vstack","children":[{"type":"text","text":"x","when":{"ref":"n","op":"eq","value":"1"}}]}}`,
		`{"version":2,"data":{"n":1},"root":{"type":"vstack","children":[{"type":"text","text":"x","when":{"ref":"n","op":"gt"}}]}}`,
		`{"version":2,"data":{"n":1},"root":{"type":"vstack","children":[{"type":"text","text":"x","when":{"all":[]}}]}}`,
		`{"version":2,"data":{"n":1},"root":{"type":"vstack","children":[{"type":"text","text":"x","when":{"ref":"n","op":"truthy","value":1}}]}}`,
	}
	for i, raw := range invalid {
		if err := Validate(json.RawMessage(raw)); err == nil {
			t.Fatalf("invalid case %d: expected error for %s", i, raw)
		}
	}
}

func TestFrameAndSizingValidation(t *testing.T) {
	valid := []string{
		`{"version":2,"root":{"type":"vstack","children":[{"type":"text","text":"x","frame":{"width":"fill","maxWidth":200}}]}}`,
		`{"version":2,"root":{"type":"vstack","children":[{"type":"image","source":{"kind":"url","url":"https://example.com/a.png"},"frame":{"width":48,"height":48}}]}}`,
		`{"version":2,"root":{"type":"vstack","children":[{"type":"shape","kind":"circle","frame":{"width":"fill","height":"fill"}}]}}`,
	}
	for i, raw := range valid {
		if err := Validate(json.RawMessage(raw)); err != nil {
			t.Fatalf("valid case %d: %v", i, err)
		}
	}
	invalid := []string{
		`{"version":2,"root":{"type":"image","source":{"kind":"url","url":"https://example.com/a.png"}}}`,
		`{"version":2,"root":{"type":"image","source":{"kind":"url","url":"https://example.com/a.png"},"frame":{"width":48}}}`,
		`{"version":2,"root":{"type":"shape","frame":{"width":8}}}`,
		`{"version":2,"root":{"type":"vstack","children":[{"type":"text","text":"x","frame":{"width":100,"maxWidth":120}}]}}`,
		`{"version":2,"root":{"type":"vstack","children":[{"type":"text","text":"x","frame":{"minWidth":120,"maxWidth":80}}]}}`,
		`{"version":2,"root":{"type":"vstack","children":[{"type":"text","text":"x","frame":{"width":4}}]}}`,
		`{"version":2,"root":{"type":"vstack","children":[{"type":"text","text":"x","padding":5}]}}`,
		`{"version":2,"root":{"type":"vstack","children":[{"type":"text","text":"x","height":10}]}}`,
	}
	for i, raw := range invalid {
		if err := Validate(json.RawMessage(raw)); err == nil {
			t.Fatalf("invalid case %d: expected error for %s", i, raw)
		}
	}
}

func TestNewPrimitivesValidation(t *testing.T) {
	long := strings.Repeat("a", 241)
	invalid := map[string]string{
		"grid columns":          `{"version":2,"root":{"type":"grid","columns":5,"children":[]}}`,
		"grid missing children": `{"version":2,"root":{"type":"grid","columns":2}}`,
		"hstack align":          `{"version":2,"root":{"type":"hstack","align":"leading","children":[]}}`,
		"vstack align":          `{"version":2,"root":{"type":"vstack","align":"top","children":[]}}`,
		"sparkline empty":       `{"version":2,"root":{"type":"sparkline","values":[]}}`,
		"sparkline string":      `{"version":2,"root":{"type":"sparkline","values":[1,"x"]}}`,
		"sparkline too many":    `{"version":2,"root":{"type":"sparkline","values":[` + strings.Repeat("1,", 59) + `1,1]}}`,
		"date invalid":          `{"version":2,"root":{"type":"date","date":"tomorrow"}}`,
		"date format":           `{"version":2,"root":{"type":"date","date":"2026-12-17T14:00:00Z","format":"weekday"}}`,
		"image scheme":          `{"version":2,"root":{"type":"image","source":{"kind":"url","url":"file:///etc/passwd"},"frame":{"width":10,"height":10}}}`,
		"image asset":           `{"version":2,"root":{"type":"image","source":{"kind":"asset","name":"../secret"},"frame":{"width":10,"height":10}}}`,
		"image extra":           `{"version":2,"root":{"type":"image","source":{"kind":"url","url":"https://x.test/a.png","name":"x"},"frame":{"width":10,"height":10}}}`,
		"link scheme":           `{"version":2,"root":{"type":"link","label":"x","url":"javascript:alert(1)"}}`,
		"shape opacity":         `{"version":2,"root":{"type":"shape","opacity":2,"frame":{"width":10,"height":10}}}`,
		"text too long":         `{"version":2,"root":{"type":"text","text":"` + long + `"}}`,
		"text maxLines":         `{"version":2,"root":{"type":"text","text":"x","maxLines":5}}`,
		"text style":            `{"version":2,"root":{"type":"text","text":"x","style":"mega"}}`,
		"text design":           `{"version":2,"root":{"type":"text","text":"x","design":"comic"}}`,
		"symbol weight":         `{"version":2,"root":{"type":"symbol","name":"star","weight":"heavy"}}`,
	}
	for name, raw := range invalid {
		if err := Validate(json.RawMessage(raw)); err == nil {
			t.Fatalf("%s: expected error for %s", name, raw)
		}
	}
	valid := []string{
		`{"version":2,"root":{"type":"grid","columns":3,"gap":8,"align":"center","children":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}}`,
		`{"version":2,"root":{"type":"sparkline","values":[0.1,0.4,0.2],"style":"bar","color":"accent","frame":{"width":"fill","height":24}}}`,
		`{"version":2,"root":{"type":"link","label":"Mail","url":"mailto:hi@example.com"}}`,
		`{"version":2,"root":{"type":"date","date":"2026-12-17T14:00:00+08:00","format":"relative","style":"title","weight":"bold","design":"serif","color":"brand"}}`,
		`{"version":2,"root":{"type":"zstack","align":"bottomTrailing","children":[{"type":"shape","kind":"capsule","color":"muted","opacity":0.5,"frame":{"width":"fill","height":8}}]}}`,
	}
	for i, raw := range valid {
		if err := Validate(json.RawMessage(raw)); err != nil {
			t.Fatalf("valid case %d: %v", i, err)
		}
	}
}

func TestLiveActivityViewKeepsBindingsAndIslandRegions(t *testing.T) {
	sample := loadSampleView(t)
	live, err := LiveActivityView(sample)
	if err != nil {
		t.Fatalf("filter view: %v", err)
	}
	text := string(live)
	if strings.Contains(text, "widgetSmall") || strings.Contains(text, "menuBar") ||
		strings.Contains(text, "lockScreenCircular") || strings.Contains(text, "lockScreenInline") {
		t.Fatalf("live view should not carry widget/lock screen widget variants: %s", text)
	}
	for _, want := range []string{`"data"`, "islandCompactLeading", "islandCompactTrailing", "islandExpandedBottom", "lockScreen"} {
		if !strings.Contains(text, want) {
			t.Fatalf("live view should keep %s: %s", want, text)
		}
	}
	if err := CheckLiveActivitySize("srf_00000000000000000000", "AI", sample, 1, "2026-12-17T00:00:00Z"); err != nil {
		t.Fatalf("sample should fit live activity budget: %v", err)
	}
}

func TestLiveActivitySizeLimit(t *testing.T) {
	children := make([]map[string]any, 0, 20)
	for i := 0; i < 20; i++ {
		children = append(children, map[string]any{"type": "text", "text": strings.Repeat("a", 240)})
	}
	doc := map[string]any{
		"version": 2,
		"root": map[string]any{
			"type": "vstack", "gap": 0, "children": children,
		},
	}
	raw, _ := json.Marshal(doc)
	if err := Validate(raw); err != nil {
		t.Fatalf("view should be valid: %v", err)
	}
	err := CheckLiveActivitySize("srf_00000000000000000000", "Big", raw, 1, "2026-12-17T00:00:00Z")
	var se *SizeError
	if !errors.As(err, &se) {
		t.Fatalf("expected SizeError, got %v", err)
	}
	if se.Limit != 4096 {
		t.Fatalf("unexpected limit %d", se.Limit)
	}
}

func TestMaxNodesAndDepth(t *testing.T) {
	// 25 children exceed MaxChildren.
	children := make([]map[string]any, 0, 25)
	for i := 0; i < 25; i++ {
		children = append(children, map[string]any{"type": "text", "text": "x"})
	}
	raw, _ := json.Marshal(map[string]any{"version": 2, "root": map[string]any{"type": "vstack", "children": children}})
	if err := Validate(raw); err == nil {
		t.Fatal("expected children limit error")
	}

	// Deep nesting exceeds MaxDepth.
	var node any = map[string]any{"type": "text", "text": "x"}
	for i := 0; i < MaxDepth+1; i++ {
		node = map[string]any{"type": "vstack", "children": []any{node}}
	}
	raw, _ = json.Marshal(map[string]any{"version": 2, "root": node})
	if err := Validate(raw); err == nil {
		t.Fatal("expected depth limit error")
	}
}

func TestLiveActivityStartEnvelopeLimit(t *testing.T) {
	// Simulate a layout that fits an update but not an alert carrying the same title.
	title := strings.Repeat("课", 100)
	children := make([]map[string]string, 14)
	for i := range children {
		children[i] = map[string]string{"type": "text", "text": strings.Repeat("x", 213)}
	}
	raw, _ := json.Marshal(map[string]any{"version": 2, "root": map[string]any{"type": "vstack", "children": children}})
	if err := Validate(raw); err != nil {
		t.Fatal(err)
	}
	const id = "srf_00000000000000000000"
	const stamp = "2026-12-17T00:00:00Z"
	state := apns.LiveActivityContentState{SurfaceID: id, Version: 1, Title: title, View: raw, UpdatedAt: stamp}
	attrs := apns.LiveActivityAttributes{SurfaceID: id}
	update, _ := apns.LiveActivityPayload("update", attrs, state)
	start, _ := apns.LiveActivityPayload("start", attrs, state)
	if len(update) > MaxLiveActivityBytes || len(start) <= MaxLiveActivityBytes {
		t.Fatalf("bad fixture: update %d start %d", len(update), len(start))
	}
	var size *SizeError
	if err := CheckLiveActivitySize(id, title, raw, 1, stamp); !errors.As(err, &size) || size.Bytes != len(start) {
		t.Fatalf("start size not enforced: %v", err)
	}
}

func TestOpenURLActionsAndActivityProjection(t *testing.T) {
	raw := json.RawMessage(`{"version":2,"data":{"target":"custom://","style":"primary"},
 "onTap":{"url":{"$ref":"target"}},
 "root":{"type":"vstack","children":[
 {"type":"link","label":"Open","style":{"$ref":"style"},"url":{"$ref":"target"}},
 {"type":"button","label":"Retry","actionId":"retry"}
 ]},"variants":{"widgetSmall":{"type":"text","text":"Small"}}}`)
	if err := Validate(raw); err != nil {
		t.Fatal(err)
	}
	projected, err := LiveActivityView(raw)
	if err != nil || Validate(projected) != nil || !strings.Contains(string(projected), `"onTap"`) || strings.Contains(string(projected), "widgetSmall") {
		t.Fatal("activity lost whole-card URL or retained widget")
	}
	long := json.RawMessage(`{"version":2,"onTap":{"url":"myapp://host/` + strings.Repeat("x", 3900) + `"},"root":{"type":"text","text":"foo"}}`)
	if Validate(long) != nil || CheckLiveActivitySize("id", "Title", long, 1, "now") == nil {
		t.Fatal("whole-card URL ignored in ActivityKit budget")
	}
	for _, v := range []string{
		`{"version":2,"onTap":null,"root":{"type":"text","text":"ok"}}`,
		`{"version":2,"onTap":{"url":"myapp://","actionId":"x"},"root":{"type":"text","text":"ok"}}`,
		`{"version":2,"data":{"target":"javascript:sensitive"},"onTap":{"url":{"$ref":"target"}},"root":{"type":"text","text":"ok"}}`,
		`{"version":2,"data":{"target":"data:sensitive"},"root":{"type":"link","label":"Go","url":{"$ref":"target"}}}`,
		`{"version":2,"root":{"type":"link","label":"Go","url":"myapp://","style":"invalid"}}`,
		`{"version":2,"root":{"type":"button","label":"Go","url":"myapp://","actionId":"go"}}`,
		`{"version":2,"root":{"type":"image","source":{"kind":"url","url":"myapp://"},"frame":{"width":40,"height":40}}}`,
	} {
		if err := Validate(json.RawMessage(v)); err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatalf("accepted or leaked invalid document: %v", err)
		}
	}
}
