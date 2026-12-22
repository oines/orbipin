package api_test

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func (e *testEnv) socket(token string) *websocket.Conn {
	e.t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(e.httpSrv.URL, "http")+"/api/v1/ws", http.Header{"Authorization": {"Bearer " + token}})
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { conn.Close() })
	_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	var msg struct{ Type string }
	if err = conn.ReadJSON(&msg); err != nil || msg.Type != "hello" {
		e.t.Fatalf("expected hello, got %v, %v", msg, err)
	}
	return conn
}
func expectClosed(t *testing.T, c *websocket.Conn) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	for {
		_, _, err := c.ReadMessage()
		if err == nil {
			continue
		}
		if !websocket.IsCloseError(err, websocket.CloseAbnormalClosure, websocket.CloseGoingAway, websocket.CloseNormalClosure, websocket.ClosePolicyViolation) {
			t.Fatalf("expected socket closure, got %v", err)
		}
		return
	}
}

func TestPrivateSkillAndRevocation(t *testing.T) {
	var logs bytes.Buffer
	saved := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(saved)
	e := newTestEnv(t)
	created := e.mustStatus(201, "POST", "/api/v1/tokens", testAdminToken, map[string]string{"name": "旅行助手"})
	key := created["token"].(string)
	path := "/s/" + key + "/SKILL.md"
	if !strings.HasPrefix(created["prompt"].(string), "Read and install this private OrbiPin Skill") ||
		!strings.HasSuffix(created["prompt"].(string), e.httpSrv.URL+path) {
		t.Fatal("invalid installation prompt")
	}
	resp, err := http.Get(e.httpSrv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" || !bytes.Contains(body, []byte(key)) {
		t.Fatal("expected private skill with bearer credentials")
	}
	const refresh = "/api/v1/skill/private"
	req, err := http.NewRequest("GET", e.httpSrv.URL+refresh, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err = http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	refreshed, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Location") != "" || resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" || !bytes.Equal(body, refreshed) {
		t.Fatal("refresh must return the same private Skill directly without caching")
	}
	e.mustStatus(401, "GET", refresh, "", nil)
	e.mustStatus(403, "GET", refresh, testAdminToken, nil)
	_, device := e.pairDevice()
	e.mustStatus(403, "GET", refresh, device, nil)
	other := e.newAgentToken("other")
	if code, data := e.raw("GET", refresh, other, nil); code != 200 || !bytes.Contains(data, []byte(other)) || bytes.Contains(data, []byte(key)) {
		t.Fatal("refresh must use the caller's own Agent credential")
	}
	_, public := e.raw("GET", "/skill.md", "", nil)
	if code, data := e.raw("GET", "/api/v1/skill", key, nil); code != 200 || bytes.Contains(data, []byte(key)) {
		t.Fatal("public Skill JSON must stay uncredentialed")
	}
	_, list := e.raw("GET", "/api/v1/tokens", testAdminToken, nil)
	if bytes.Contains(public, []byte(key)) || bytes.Contains(list, []byte(key)) || !bytes.Contains(list, []byte("lastUsedAt")) {
		t.Fatal("unexpected public credential or metadata")
	}
	for _, forbidden := range []string{"devices", "settings", "secrets", "tokens"} {
		e.mustStatus(403, "GET", "/api/v1/"+forbidden, key, nil)
	}
	e.mustStatus(403, "POST", "/api/v1/pairing-codes", key, nil)
	ws := e.socket(key)
	e.mustStatus(204, "DELETE", "/api/v1/tokens/"+created["id"].(string), testAdminToken, nil)
	e.mustStatus(401, "GET", refresh, key, nil)
	expectClosed(t, ws)
	for _, path := range []string{path, "/s/" + testAdminToken + "/SKILL.md", "/s/" + key + "/other"} {
		if status, _ := e.raw("GET", path, "", nil); status != 404 {
			t.Errorf("private URL status=%d", status)
		}
	}
	e.mustStatus(404, "POST", "/api/v1/hooks/private-webhook-key", "", map[string]any{})
	e.httpSrv.Close()
	if strings.Contains(logs.String(), key) || strings.Contains(logs.String(), testAdminToken) || strings.Contains(logs.String(), "private-webhook-key") {
		t.Fatal("logs exposed a credential")
	}
}

func TestDeviceSeesOnlyOwnStateAndCards(t *testing.T) {
	e := newTestEnv(t)
	id, token := e.pairDevice()
	c := e.socket(token)
	e.pairDevice()
	e.mustStatus(201, "POST", "/api/v1/programs", testAdminToken, map[string]string{"name": "counter", "source": counterSource})
	e.mustStatus(201, "POST", "/api/v1/surfaces", testAdminToken, plainCard("widget"))
	for {
		var frame map[string]any
		if err := c.ReadJSON(&frame); err != nil {
			t.Fatal(err)
		}
		switch frame["type"] {
		case "cards.changed":
			continue
		case "device.updated":
			if frame["device"].(map[string]any)["id"] != id {
				t.Fatal("received a different device")
			}
		case "surface.updated":
			if frame["surface"].(map[string]any)["cardTitle"] != "课表" {
				t.Fatal("metadata missing")
			}
		default:
			t.Fatalf("device got unexpected message %s", frame["type"])
		}
		if frame["type"] == "surface.updated" {
			break
		}
	}
	e.mustStatus(204, "DELETE", "/api/v1/devices/"+id, testAdminToken, nil)
	expectClosed(t, c)
	e.mustStatus(401, "GET", "/api/v1/device/state", token, nil)
}

func plainCard(location string) map[string]any {
	return map[string]any{"key": location, "title": "课程", "cardTitle": "课表", "cardKey": "schedule", "cardSymbol": "graduationcap.fill", "presentations": []string{location}, "view": map[string]any{"version": 2, "root": map[string]any{"type": "text", "text": "操作系统"}}}
}

func TestCardPreferencesSurviveRepublishAndRestart(t *testing.T) {
	e := newTestEnv(t)
	_, token := e.pairDevice()
	agent := e.newAgentToken("test")
	publish := func(location string) map[string]any {
		return e.mustStatus(201, "POST", "/api/v1/surfaces", agent, plainCard(location))
	}
	state := func() []any { return e.mustStatus(200, "GET", "/api/v1/device/state", token, nil)["surfaces"].([]any) }
	widget, live := publish("widget"), publish("live_activity")
	if widget["id"] == live["id"] || widget["cardId"] != live["cardId"] {
		t.Fatal("expected independent views of one card")
	}
	path := "/api/v1/cards/" + widget["cardId"].(string)
	for _, invalid := range []string{`{}`, `{"locations":null}`, `{"locations":["home"]}`, `{"locations":["widget","widget"]}`, `{"paused":true}{}`} {
		e.mustStatus(400, "PATCH", path, token, invalid)
	}
	e.mustStatus(403, "PATCH", path, agent, `{"paused":true}`)
	e.mustStatus(200, "PATCH", path, token, `{"paused":true,"locations":["widget"]}`)
	publish("widget")
	e.restart()
	rows := state()
	if len(rows) != 2 {
		t.Fatal("missing views")
	}
	for _, v := range rows {
		row := v.(map[string]any)
		if row["paused"] != true || len(row["locations"].([]any)) != 1 || row["locations"].([]any)[0] != "widget" {
			t.Fatal("lost preference")
		}
	}
	act := map[string]any{"surfaceId": widget["id"], "actionId": "mark"}
	e.mustStatus(409, "POST", "/api/v1/actions", token, act)
	e.mustStatus(200, "PATCH", path, testAdminToken, `{"paused":false}`)
	e.mustStatus(409, "POST", "/api/v1/device/live-activities", token, map[string]any{"surfaceId": live["id"], "activityId": "test", "pushToken": "1234"})
	r := e.mustStatus(202, "POST", "/api/v1/surfaces/"+widget["id"].(string)+"/actions", testAdminToken, act)
	if r["triggered"] != false {
		t.Fatal("direct publication should not run a program")
	}
	e.mustStatus(204, "DELETE", path, token, nil)
	e.restart()
	if len(state()) != 0 {
		t.Fatal("deleted output returned")
	}
	for _, row := range []map[string]any{widget, live} {
		e.mustStatus(404, "GET", "/api/v1/surfaces/"+row["id"].(string), agent, nil)
	}
	e.mustStatus(404, "POST", "/api/v1/actions", token, act)
	e.mustStatus(404, "DELETE", path, token, nil)
	fresh := publish("live_activity")
	if fresh["id"] == live["id"] || len(state()) != 1 {
		t.Fatal("new publication inherited deleted output")
	}

}

func TestSecretApprovalBelongsToReviewedCode(t *testing.T) {
	e := newTestEnv(t)
	agent := e.newAgentToken("test")
	e.mustStatus(204, "PUT", "/api/v1/secrets/SERVICE", testAdminToken, `{"value":"testvalue"}`)
	source := `export function run(ctx){orbipin.state.set("has_access", !!orbipin.secret("SERVICE"))}`
	p := e.mustStatus(201, "POST", "/api/v1/programs", agent, map[string]any{"name": "approval", "source": source, "permissions": map[string]any{"secrets": []string{"SERVICE"}}})
	id := p["id"].(string)
	path := "/api/v1/programs/" + id
	approval := `{"version":1,"secrets":["SERVICE"]}`
	e.mustStatus(403, "PUT", path+"/grants", agent, approval)
	e.mustStatus(403, "GET", path+"/grants", agent, nil)
	def, err := e.store.GetProgramDetail(id)
	if err != nil || def.LatestVersion != 1 {
		t.Fatal("bad version")
	}
	run := func(want bool) {
		t.Helper()
		e.mustStatus(202, "POST", path+"/run", agent, nil)
		executePending(t, e)
		value, ok, err := e.store.StateGet(id, "has_access")
		if err != nil || (ok && string(value) == "true") != want {
			t.Fatalf("approved=%t got %s %v", want, value, err)
		}
	}
	run(false)
	e.mustStatus(200, "PUT", path+"/grants", testAdminToken, approval)
	e.mustStatus(400, "PUT", path+"/grants", testAdminToken, `{"version":1,"secrets":["SERVICE","OTHER"]}`)
	run(true)
	e.mustStatus(200, "PUT", path, agent, map[string]string{"source": source + "\n// edited"})
	e.mustStatus(409, "PUT", path+"/grants", testAdminToken, approval)
	checkEmpty := func() {
		out := e.mustStatus(200, "GET", path+"/grants", testAdminToken, nil)
		if len(out["secrets"].([]any)) != 0 {
			t.Fatal("unreviewed grants")
		}
	}
	checkEmpty()
	e.mustStatus(200, "PUT", path+"/grants", testAdminToken, `{"version":2,"secrets":["SERVICE"]}`)
	e.mustStatus(204, "DELETE", "/api/v1/secrets/SERVICE", testAdminToken, nil)
	checkEmpty()
}

func TestSkillFocusExamplePublishesAndExpires(t *testing.T) {
	e := newTestEnv(t)
	agent := e.newAgentToken("focus")
	_, phone := e.pairDevice()
	status, index := e.raw("GET", "/s/"+agent+"/SKILL.md", "", nil)
	if status != 200 || !bytes.Contains(index, []byte("/references/live-activities.md")) {
		t.Fatal("layout reference missing")
	}
	status, doc := e.raw("GET", "/references/live-activities.md", "", nil)
	if bytes.Contains(doc, []byte(agent)) {
		t.Fatal("public reference leaked token")
	}
	_, example, found := strings.Cut(string(doc), "## One program, different layouts")
	if status != 200 || !found {
		t.Fatal("private skill has no layout example")
	}
	_, js, _ := strings.Cut(example, "```js\n")
	source, _, ok := strings.Cut(js, "\n```")
	if !ok {
		t.Fatal("no JS module in example")
	}
	p := e.mustStatus(201, "POST", "/api/v1/programs", agent, map[string]string{"source": source, "name": "focus-timer"})
	path := "/api/v1/programs/" + p["id"].(string)
	e.mustStatus(202, "POST", path+"/run", agent, `{"payload":{"minutes":25}}`)
	executePending(t, e)
	read := func() []any { return e.mustStatus(200, "GET", "/api/v1/device/state", phone, nil)["surfaces"].([]any) }
	cards := read()
	if len(cards) != 1 {
		t.Fatalf("focus-timer published %d cards, want one", len(cards))
	}
	sf := cards[0].(map[string]any)
	variants := sf["view"].(map[string]any)["variants"].(map[string]any)
	for key, kind := range map[string]string{"widgetSmall": "vstack", "widgetMedium": "hstack", "islandMinimal": "symbol", "islandCompactTrailing": "timer", "islandExpandedBottom": "hstack"} {
		if variants[key].(map[string]any)["type"] != kind {
			t.Errorf("unexpected %s", key)
		}
	}
	e.now += 25 * 60_000
	if err := e.svc.EnqueueDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(read()) != 0 {
		t.Fatal("expired timer is still visible")
	}
}

func TestSimultaneousEditPreservesNewerProgram(t *testing.T) {
	e := newTestEnv(t)
	token := e.newAgentToken("review")
	p := e.mustStatus(201, "POST", "/api/v1/programs", token, map[string]string{"source": counterSource, "name": "concurrent"})
	path := "/api/v1/programs/" + p["id"].(string)
	next := e.mustStatus(200, "PUT", path, token, map[string]any{"expectedUpdatedAt": p["updatedAt"], "triggers": []map[string]any{{"kind": "webhook"}}})
	if next["latestVersion"] != p["latestVersion"] || next["updatedAt"] == p["updatedAt"] {
		t.Fatal("trigger-only edit needs a new timestamp, not a new program version")
	}
	stale := e.mustStatus(409, "PUT", path, testAdminToken, map[string]any{"expectedUpdatedAt": p["updatedAt"], "source": counterSource + "\n// stale"})
	if errCode(stale) != "version_changed" {
		t.Fatal("expected version_changed")
	}
	current := e.mustStatus(200, "GET", path, token, nil)
	if current["source"] != counterSource || len(current["triggers"].([]any)) != 1 {
		t.Fatal("lost newer edit")
	}
}

func TestLiveActivityRegistrationOrigin(t *testing.T) {
	const path = "/api/v1/device/live-activities"
	for _, origin := range []string{"", "local", "observed", "other"} {
		t.Run("origin="+origin, func(t *testing.T) {
			e := newTestEnv(t)
			_, token := e.pairDevice()
			sf := e.mustStatus(201, "POST", "/api/v1/surfaces", e.newAgentToken("test"), plainCard("live_activity"))
			body := map[string]any{"surfaceId": sf["id"], "activityId": "fixture", "pushToken": "fixture-push-value"}
			if origin != "" {
				body["origin"] = origin
			}
			if origin == "other" {
				e.mustStatus(400, "POST", path, token, body)
				if findEvent(e.events(""), "live_activity.started", nil) != nil {
					t.Fatal("invalid origin changed activity")
				}
				return
			}
			e.mustStatus(204, "POST", path, token, body)
			body["origin"] = "observed"
			body["pushToken"] = "rotated"
			e.mustStatus(204, "POST", path, token, body)
			var starts int
			for _, event := range e.events("") {
				if event["type"] != "live_activity.started" {
					continue
				}
				starts++
				data := event["data"].(map[string]any)
				if got, _ := data["origin"].(string); got != origin || data["surfaceId"] != sf["id"] || data["pushToken"] != nil || data["activityId"] != nil {
					t.Fatal("unexpected activity metadata")
				}
			}
			if starts != 1 {
				t.Fatalf("%d registrations", starts)
			}
		})
	}
}
