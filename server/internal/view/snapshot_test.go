package view

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestScriptSnapshotHasNoActionOrURL(t *testing.T) {
	raw := json.RawMessage(`{
 "version":2,"data":{"name":"Count","hidden":false},
 "onTap":{"url":"https://example.org"},
 "root":{"type":"vstack","children":[
  {"type":"button","label":{"$ref":"name"},"actionId":"add","params":{"id":"42"}},
  {"type":"toggle","label":"Done","isOn":true,"actionId":"check","when":{"ref":"hidden"}}]},
 "variants":{
 "widgetLarge":{"type":"link","label":"Open","url":"https://example.org","style":"plain"},
 "menuBar":{"type":"button","label":"Docs","onTap":{"url":"https://example.org"}}
 }}`)
	got, err := ReadOnlySnapshot(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(got); err != nil {
		t.Fatal(err)
	}
	for _, unsafe := range []string{`"actionId"`, `"onTap"`, `"link"`, `"url"`, `"button"`, `"toggle"`, `"params"`, `"isOn"`} {
		if strings.Contains(string(got), unsafe) {
			t.Error("interactive field in snapshot", unsafe, string(got))
		}
	}
	for _, field := range []string{`"text":{"$ref":"name"}`, `"when":{"ref":"hidden"}`, `"text":"Docs"`, `"text":"Open"`} {
		if !strings.Contains(string(got), field) {
			t.Error("missing binding, condition or label", field, string(got))
		}
	}
}

func TestScriptSnapshotRejectsHiddenRemoteImages(t *testing.T) {
	const input = `{"version":2,"data":{"kind":"url"},"root":{"type":"text","text":"Hello"},"variants":{"widgetSmall":{"type":"image","source":{"kind":{"$ref":"kind"},"url":"https://example.org/photo"},"frame":{"width":32,"height":32}}}}`
	if err := Validate([]byte(input)); err != nil {
		t.Fatal("invalid v2 fixture", err)
	}
	if _, err := ReadOnlySnapshot([]byte(input)); err == nil {
		t.Fatal("remote image survived")
	}
	if _, err := ReadOnlySnapshot([]byte(`{"version":2,"root":{"type":"button"}}`)); err == nil {
		t.Fatal("invalid control silently stripped")
	}
}
