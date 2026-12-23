package surfacejs

import (
	"encoding/json"
	"strings"
	"testing"
)

const demo = `function render(c){return {version:2,root:{type:"text",text:c.data.title+String(c.state.n??0)}}}
function onAction(c){c.state.n=(c.state.n??0)+Number(c.params.delta)}`

func TestLocalLifecycle(t *testing.T) {
	data := json.RawMessage(`{"title":"Count "}`)
	out, err := Evaluate(t.Context(), demo, Input{Data: data, Action: "add", Params: map[string]string{"delta": "2"}})
	state := out.State
	if err != nil || string(state) != `{"n":2}` {
		t.Fatal(string(state), err)
	}
	doc, err := Render(demo, data, state, 0)
	if err != nil || !strings.Contains(string(doc), "Count 2") {
		t.Fatal(string(doc), err)
	}
}

func TestLocalScriptsUseDeviceGlobals(t *testing.T) {
	for _, source := range []string{
		"Promise.resolve(0)", "queueMicrotask(()=>{})", "new Uint8Array(1)",
		"new Proxy({}, {})", "new Intl.DateTimeFormat()", "new TextEncoder()",
	} {
		script := "function render(){" + source + ";return {version:2,root:{type:'text',text:'ok'}}}"
		if _, err := Render(script, nil, nil, 0); err == nil {
			t.Errorf("accepted unsupported global in %s", source)
		}
	}
}

func TestRejectInvalidLocalScripts(t *testing.T) {
	for _, s := range []string{
		`function render(c){c.state.n=3;return {version:2,root:{type:"text",text:"oops"}}}`,
		`function render(c){return {version:2,root:{type:"text",text:"a"},variants:{widgetSmall:{type:"image",source:{kind:"url",url:"https://example.org/a"},frame:{width:20,height:20}}}}}`,
		`function render(){return {version:2,root:{type:"button",label:"a"}}}`,
		`function render(){return {version:2,root:{type:"button",label:"a",actionId:"add"}}}`,
		`function render(){return {version:2,root:{type:"text",text:"ok"},onTap:{actionId:"add"}}}`,
		`function render(){return {version:2,root:{type:"text",text:"ok"},variants:{widgetSmall:{type:"link",label:"go",onTap:{actionId:"go"}}}}}`,
		`async function render(c){return {version:2,root:{type:"text",text:"async"}}}`,
		`function render(c){return {version:2,root:{type:"text",text:eval("'text'")}}}`,
		`function render(c){return {version:2,root:{type:"text",text:c.fetch("x")}}}`,
	} {
		if raw, err := Render(s, nil, nil, 0); err == nil {
			t.Errorf("accepted %s: %s", s, raw)
		}
	}
}
