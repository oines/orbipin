package view

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTapAliases(t *testing.T) {
	raw := json.RawMessage(`{"version":2,"data":{"dest":"myapp://open/123","id":"retry"},"root":{"type":"vstack","children":[
        {"type":"button","label":"details","url":{"$ref":"dest"}},
        {"type":"link","label":"try","onTap":{"actionId":{"$ref":"id"},"params":{"n":"42"}}}
    ]},"variants":{"widgetMedium":{"type":"button","style":"primary","label":"see","onTap":{"url":"http://intranet:81"}}}}`)
	b, err := Prepare(raw)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Root     struct{ Children []map[string]any }
		Variants map[string]map[string]any
	}
	if err = json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	x, y, z := doc.Root.Children[0], doc.Root.Children[1], doc.Variants["widgetMedium"]
	if x["type"] != "link" || x["style"] != "secondary" || x["url"] == nil || y["type"] != "button" || y["style"] != "plain" || y["params"] == nil || z["type"] != "link" || z["style"] != "primary" || z["url"] != "http://intranet:81" {
		t.Fatal("unexpected projection")
	}
	if out, err := Prepare(b); err != nil || string(out) != string(b) {
		t.Fatal("canonical encoding not stable")
	}
	for _, fields := range []string{`"url":"myapp://","params":{}`, `"url":"myapp://","actionId":"x"`, `"onTap":{"url":"https://github.com","actionId":"y"}`, `"onTap":{"url":"javascript:bad"}`, `"onTap":{},"url":"tel:1"`, `"onTap":{"url":"weixin://","extra":true}`, `"url":"https://a/","disabled":true`} {
		for _, kind := range []string{"link", "button"} {
			d := `{"version":2,"root":{"type":"` + kind + `","label":"go",` + fields + `}}`
			if err := Validate(json.RawMessage(d)); err == nil || strings.Contains(err.Error(), "javascript:bad") {
				t.Fatal("accepted mixed/invalid tap or exposed target")
			}
		}
	}
}

func TestCardTapAction(t *testing.T) {
	makeDoc := func(tap string) json.RawMessage {
		return json.RawMessage(`{"version":2,"data":{"mode":"mania","id":"switch"},"onTap":` + tap + `,"root":{"type":"button","label":"Refresh","actionId":"refresh"}}`)
	}
	raw := makeDoc(`{"actionId":{"$ref":"id"},"params":{"mode":{"$ref":"mode"}}}`)
	doc, err := Prepare(raw)
	if err != nil {
		t.Fatal(err)
	}
	activity, err := LiveActivityView(doc)
	if err != nil || !strings.Contains(string(activity), `"onTap"`) || Validate(activity) != nil {
		t.Fatal("lost activity action")
	}
	for _, bad := range []string{`{"actionId":"","params":{}}`, `{"actionId":{"$ref":"missing"}}`, `{"actionId":"retry","url":"myapp://"}`, `{"actionId":"ok","params":{"foo":false}}`, `{"url":"foo://","params":{}}`, `{"actionId":"ok","params":null}`, `{"params":{}}`, `{}`, `null`} {
		if Validate(makeDoc(bad)) == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}
