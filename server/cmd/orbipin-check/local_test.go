package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orbipin/orbipin/skills"
)

func TestLocalSurfacePreview(t *testing.T) {
	body, err := skills.Resource("examples/counter.json")
	if err != nil {
		t.Fatal(err)
	}
	actions, err := skills.Resource("examples/counter-actions.json")
	if err != nil {
		t.Fatal(err)
	}
	fixture := writeFile(t, "actions.json", string(actions))
	raw, _, rows := runOK(t, string(body), "--fixture", fixture, "-")
	if len(rows) != 4 || strings.Contains(raw, "function render") {
		t.Fatal(raw)
	}
	var got snapshot
	if err := json.Unmarshal([]byte(raw), &got); err != nil || len(got.Frames) != 4 {
		t.Fatal(raw, err)
	}
	for i, want := range []string{"5", "6", "7", "0"} {
		if string(got.Frames[i].State) != `{"count":`+want+"}" || !bytes.Contains(rows[i].View, []byte(`"text":"`+want+`"`)) {
			t.Fatal(raw)
		}
	}
	restored, _, _ := runOK(t, raw, "-")
	if restored != raw {
		t.Fatal("saved snapshot changed")
	}
	out := filepath.Join(t.TempDir(), "result")
	if err := run(t.Context(), []string{"--fixture", fixture, "--out", out, "-"}, bytes.NewReader(body), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"overview.png", "01-widgetMedium-light.png", "04-widgetSmall-dark.png"} {
		if _, err := os.Stat(filepath.Join(out, "images", file)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLocalTapResolvesBindings(t *testing.T) {
	const script = `function render(c){return {version:2,data:{label:'Keys',key:'k',checked:!!c.state.checked,visible:false},
 root:{type:'vstack',children:[
 {type:'toggle',label:{$ref:'label'},isOn:{$ref:'checked'},params:{id:{$ref:'key'}},actionId:'check'},
 {type:'button',label:'Hidden',actionId:'hidden',when:{ref:'visible'}},
 {type:'button',label:'Off',actionId:'disabled',disabled:true}]}}}
 function onAction(c){if(c.params.id==='k')c.state.checked=c.params.value==='true'}`
	b, _ := json.Marshal(map[string]string{"script": script, "key": "keys", "title": "Keys"})
	fixture := writeFile(t, "taps.json", `{"actions":[{"action":"check"},{"action":"check"}]}`)
	raw, _, _ := runOK(t, string(b), "--fixture", fixture, "-")
	if !strings.Contains(raw, `"state":{"checked":true}`) || !strings.Contains(raw, `"state":{"checked":false}`) {
		t.Fatal(raw)
	}
	for _, a := range []string{`"action":"hidden"`, `"action":"disabled"`, `"action":"check","params":{"id":"forged"}`, `"action":"check","variant":"lockScreenInline"`} {
		f := writeFile(t, "test.json", `{"actions":[{`+a+`}]}`)
		if err := run(t.Context(), []string{"--fixture", f, "-"}, bytes.NewReader(b), io.Discard, io.Discard); err == nil {
			t.Error("accepted invalid tap", a)
		}
	}
}

func TestRejectedScriptDrafts(t *testing.T) {
	for _, input := range []string{
		`{"title":"Wrong mode","key":"test","programId":"program","script":"function render(){return {version:2,root:{type:'spacer'}}}"}`,
		`{"title":"Wrong mode","key":"test","script":"function render(){}","view":{"version":2,"root":{"type":"spacer"}}}`,
		`{"title":"Missing key","script":"function render(){return {version:2,root:{type:'spacer'}}}"}`,
		`{"version":3,"root":{"type":"text","text":"test"}}`,
	} {
		if err := run(t.Context(), []string{"-"}, strings.NewReader(input), io.Discard, io.Discard); err == nil {
			t.Error("accepted", input)
		}
	}
}
