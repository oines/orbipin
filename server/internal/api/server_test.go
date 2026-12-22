package api_test

import (
	"bytes"
	"context"

	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/orbipin/orbipin/server/internal/api"
	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/bus"
	"github.com/orbipin/orbipin/server/internal/core"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/runtime"
	"github.com/orbipin/orbipin/server/internal/store"
	"github.com/orbipin/orbipin/skills"
)

const testAdminToken = "op_adm_test_admin_token_1234567890"

type testEnv struct {
	t         *testing.T
	storePath string
	store     *store.Store
	svc       *core.Service
	srv       *api.Server
	httpSrv   *httptest.Server
	apns      *apns.Client
	now       int64
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "orbipin.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if _, created, err := st.EnsureAdminToken(testAdminToken); err != nil || !created {
		t.Fatalf("bootstrap admin: created=%v err=%v", created, err)
	}
	apnsClient, err := apns.New(apns.Config{})
	if err != nil {
		t.Fatalf("apns: %v", err)
	}
	e := &testEnv{t: t, storePath: filepath.Join(dir, "orbipin.db"), store: st, apns: apnsClient, now: time.Now().UnixMilli()}
	e.boot()
	t.Cleanup(func() {
		e.httpSrv.Close()
		_ = e.store.Close()
	})
	return e
}

func (e *testEnv) boot() {
	e.svc = core.New(e.store, bus.New(), e.apns, runtime.New(), "")
	e.svc.Clock = func() int64 { return e.now }
	// The integration fixtures provide loopback-only httptest upstreams.
	e.svc.HTTPClient = &http.Client{Timeout: 5 * time.Second}
	srv, err := api.New(e.svc)
	if err != nil {
		e.t.Fatalf("api: %v", err)
	}
	e.srv = srv
	e.httpSrv = httptest.NewServer(api.WithLogging(srv.Handler()))
}

func (e *testEnv) restart() {
	e.httpSrv.Close()
	if err := e.store.Close(); err != nil {
		e.t.Fatalf("close store: %v", err)
	}
	st, err := store.Open(e.storePath)
	if err != nil {
		e.t.Fatalf("reopen store: %v", err)
	}
	e.store = st
	e.boot()
}

func (e *testEnv) raw(method, path, token string, body any) (int, []byte) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		switch v := body.(type) {
		case []byte:
			reader = bytes.NewReader(v)
		case string:
			reader = strings.NewReader(v)
		default:
			b, err := json.Marshal(v)
			if err != nil {
				e.t.Fatalf("marshal body: %v", err)
			}
			reader = bytes.NewReader(b)
		}
	}
	req, err := http.NewRequest(method, e.httpSrv.URL+path, reader)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.httpSrv.Client().Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, data
}

func (e *testEnv) do(method, path, token string, body any) (int, map[string]any) {
	e.t.Helper()
	status, data := e.raw(method, path, token, body)
	if len(data) == 0 {
		return status, nil
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		e.t.Fatalf("%s %s: decode response (%d): %v body=%s", method, path, status, err, string(data))
	}
	return status, out
}

func (e *testEnv) mustStatus(want int, method, path, token string, body any) map[string]any {
	e.t.Helper()
	status, out := e.do(method, path, token, body)
	if status != want {
		e.t.Fatalf("%s %s: status=%d want=%d body=%v", method, path, status, want, out)
	}
	return out
}

func errCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func (e *testEnv) newAgentToken(name string) string {
	e.t.Helper()
	out := e.mustStatus(201, "POST", "/api/v1/tokens", testAdminToken, map[string]any{"name": name})
	tok, _ := out["token"].(string)
	if tok == "" {
		e.t.Fatalf("missing agent token: %v", out)
	}
	return tok
}

func (e *testEnv) pairDevice() (deviceID, deviceToken string) {
	e.t.Helper()
	out := e.mustStatus(201, "POST", "/api/v1/pairing-codes", testAdminToken, nil)
	code, _ := out["code"].(string)
	pair := e.mustStatus(200, "POST", "/api/v1/pair", "", map[string]any{
		"code": code, "name": "iPhone", "platform": "ios", "model": "iPhone 17 Pro", "osVersion": "26.0",
		"capabilities": map[string]any{"widgets": true, "liveActivities": true, "dynamicIsland": true},
	})
	dev, _ := pair["device"].(map[string]any)
	deviceID, _ = dev["id"].(string)
	deviceToken, _ = pair["token"].(string)
	if deviceID == "" || deviceToken == "" {
		e.t.Fatalf("bad pair response: %v", pair)
	}
	return
}

func (e *testEnv) events(query string) []map[string]any {
	e.t.Helper()
	out := e.mustStatus(200, "GET", "/api/v1/events?"+query, testAdminToken, nil)
	raw, _ := out["events"].([]any)
	res := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			res = append(res, m)
		}
	}
	return res
}

func findEvent(events []map[string]any, typ string, pred func(map[string]any) bool) map[string]any {
	for _, ev := range events {
		if ev["type"] != typ {
			continue
		}
		if pred == nil || pred(ev) {
			return ev
		}
	}
	return nil
}

func eventData(t *testing.T, ev map[string]any) map[string]any {
	t.Helper()
	m, ok := ev["data"].(map[string]any)
	if !ok {
		t.Fatalf("event data is not object: %v", ev)
	}
	return m
}

func TestWebSocketStreamsEvents(t *testing.T) {
	e := newTestEnv(t)
	wsURL := "ws" + strings.TrimPrefix(e.httpSrv.URL, "http") + "/api/v1/ws"
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Authorization": {"Bearer " + testAdminToken}})
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("dial websocket: %v (status=%d)", err, status)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var hello map[string]any
	if err := conn.ReadJSON(&hello); err != nil {
		t.Fatalf("read hello: %v", err)
	}
	if hello["type"] != "hello" {
		t.Fatalf("expected hello, got %v", hello)
	}
	// Pairing a device broadcasts events to connected subscribers.
	e.mustStatus(201, "POST", "/api/v1/pairing-codes", testAdminToken, nil)
	// Trigger an event via pairing; reuse a fresh code.
	out := e.mustStatus(201, "POST", "/api/v1/pairing-codes", testAdminToken, nil)
	code, _ := out["code"].(string)
	e.mustStatus(200, "POST", "/api/v1/pair", "", map[string]any{
		"code": code, "name": "WS iPhone", "platform": "ios",
	})
	gotEvent := false
	for i := 0; i < 4; i++ {
		var msg map[string]any
		if err := conn.ReadJSON(&msg); err != nil {
			t.Fatalf("read ws message: %v", err)
		}
		if msg["type"] == "event" {
			ev, _ := msg["event"].(map[string]any)
			if ev != nil && ev["type"] == "device.paired" {
				gotEvent = true
				break
			}
		}
	}
	if !gotEvent {
		t.Fatal("did not receive device.paired event over websocket")
	}
}

func TestAuthSkillAndTokens(t *testing.T) {
	e := newTestEnv(t)

	// Health is public.
	health := e.mustStatus(200, "GET", "/api/v1/health", "", nil)
	if health["ok"] != true {
		t.Fatalf("health: %v", health)
	}
	wantRevision := skills.Revision
	if health["skillRevision"] != wantRevision {
		t.Fatal("health must advertise the embedded Skill revision")
	}

	// Missing token rejected.
	out := e.mustStatus(401, "GET", "/api/v1/programs", "", nil)
	if errCode(out) != "unauthorized" {
		t.Fatalf("expected unauthorized, got %v", out)
	}

	// Skill download is public and embeds the reachable server URL.
	status, data := e.raw("GET", "/skill.md", "", nil)
	if status != 200 {
		t.Fatalf("skill status=%d", status)
	}
	md := string(data)
	if strings.Contains(md, "{{ORBIPIN_") {
		t.Fatalf("skill template was not rendered")
	}
	if !strings.Contains(md, e.httpSrv.URL) || !strings.Contains(md, e.httpSrv.URL+"/api/v1") {
		t.Fatalf("skill does not contain server URL %s", e.httpSrv.URL)
	}
	skillJSON := e.mustStatus(200, "GET", "/api/v1/skill", "", nil)
	if skillJSON["url"] != e.httpSrv.URL+"/skill.md" {
		t.Fatalf("skill json url: %v", skillJSON["url"])
	}

	// Agent tokens can be created, used, and revoked.
	agentTok := e.newAgentToken("codex")
	e.mustStatus(200, "GET", "/api/v1/programs", agentTok, nil)
	tokens := e.mustStatus(200, "GET", "/api/v1/tokens", testAdminToken, nil)
	list, _ := tokens["tokens"].([]any)
	var agentID string
	for _, item := range list {
		m := item.(map[string]any)
		if m["kind"] == "agent" {
			agentID, _ = m["id"].(string)
		}
	}
	if agentID == "" {
		t.Fatalf("agent token missing from list: %v", tokens)
	}
	// Agent token cannot access admin-only endpoints.
	e.mustStatus(403, "GET", "/api/v1/settings", agentTok, nil)
	e.mustStatus(204, "DELETE", "/api/v1/tokens/"+agentID, testAdminToken, nil)
	e.mustStatus(401, "GET", "/api/v1/programs", agentTok, nil)
}

const counterSource = `
export function run(ctx) {
  const count = (orbipin.state.get("count") ?? 0) + 1;
  orbipin.state.set("count", count);
  let label = "Run " + count;
  if (ctx.trigger.kind === "action") {
    orbipin.log("action " + ctx.event.payload.actionId + " " + (ctx.event.payload.params.note ?? ""), { count });
    label = "Action " + ctx.event.payload.actionId;
  }
  orbipin.surface.publish({
    key: "counter",
    title: "Counter",
    presentations: ["widget"],
    view: {
      version: 2,
      root: {
        type: "vstack", gap: 8, children: [
          { type: "text", text: label },
          { type: "button", label: "Inc", actionId: "inc", params: { note: "hi" } }
        ]
      }
    }
  });
}
`

func TestProgramLifecycleActionAndDelivery(t *testing.T) {
	e := newTestEnv(t)
	agentTok := e.newAgentToken("agent")

	// Create program with interval + action triggers.
	created := e.mustStatus(201, "POST", "/api/v1/programs", agentTok, map[string]any{
		"name":        "counter",
		"source":      counterSource,
		"permissions": map[string]any{"http": []string{}, "state": true, "surfaces": true, "secrets": []string{}},
		"triggers": []map[string]any{
			{"kind": "interval", "config": map[string]any{"everySeconds": 60}},
			{"kind": "action", "config": map[string]any{"actionId": "inc"}},
		},
	})
	programID, _ := created["id"].(string)
	if programID == "" || created["latestVersion"].(float64) != 1 {
		t.Fatalf("unexpected detail: %v", created)
	}

	// Manual run enqueues job; scheduler executes it.
	run := e.mustStatus(202, "POST", "/api/v1/programs/"+programID+"/run", agentTok, map[string]any{"payload": map[string]any{"from": "test"}})
	if run["jobId"] == "" {
		t.Fatalf("missing jobId: %v", run)
	}
	if _, err := e.svc.ExecuteDueJobs(context.Background(), 10); err != nil {
		t.Fatalf("execute jobs: %v", err)
	}
	surfaces := e.mustStatus(200, "GET", "/api/v1/surfaces?status=active", agentTok, nil)
	slist, _ := surfaces["surfaces"].([]any)
	if len(slist) != 1 {
		t.Fatalf("expected 1 surface, got %v", surfaces)
	}
	sf := slist[0].(map[string]any)
	if sf["title"] != "Counter" || sf["version"].(float64) != 1 {
		t.Fatalf("unexpected surface: %v", sf)
	}
	text := firstText(sf["view"])
	if text != "Run 1" {
		t.Fatalf("expected Run 1, got %q", text)
	}

	// Second manual run updates the same surface (key upsert) and bumps version.
	e.mustStatus(202, "POST", "/api/v1/programs/"+programID+"/run", agentTok, nil)
	if _, err := e.svc.ExecuteDueJobs(context.Background(), 10); err != nil {
		t.Fatalf("execute jobs: %v", err)
	}
	surfaces = e.mustStatus(200, "GET", "/api/v1/surfaces?status=active", agentTok, nil)
	slist = surfaces["surfaces"].([]any)
	if len(slist) != 1 {
		t.Fatalf("key upsert should keep one surface, got %d", len(slist))
	}
	sf = slist[0].(map[string]any)
	if sf["version"].(float64) != 2 || firstText(sf["view"]) != "Run 2" {
		t.Fatalf("expected version 2 / Run 2, got %v text=%v", sf["version"], firstText(sf["view"]))
	}

	// Pair device and register push tokens; delivery should be dry-run skipped.
	deviceID, deviceTok := e.pairDevice()
	e.mustStatus(204, "POST", "/api/v1/device/push-tokens", deviceTok, map[string]any{"kind": "widget", "token": "abcdef1234567890"})
	e.mustStatus(204, "POST", "/api/v1/device/push-tokens", deviceTok, map[string]any{"kind": "live_activity_start", "token": "fedcba0987654321"})
	state := e.mustStatus(200, "GET", "/api/v1/device/state", deviceTok, nil)
	if len(state["surfaces"].([]any)) != 1 {
		t.Fatalf("device state surfaces: %v", state)
	}

	// Action via device token triggers matching action trigger once.
	surfaceID, _ := sf["id"].(string)
	action := e.mustStatus(202, "POST", "/api/v1/actions", deviceTok, map[string]any{
		"surfaceId": surfaceID, "actionId": "inc", "params": map[string]string{"note": "yo"}, "requestId": "req-1",
	})
	if action["triggered"] != true || action["jobId"] == "" {
		t.Fatalf("action response: %v", action)
	}
	// Duplicate requestId: recorded as event but job is idempotent.
	e.mustStatus(202, "POST", "/api/v1/actions", deviceTok, map[string]any{
		"surfaceId": surfaceID, "actionId": "inc", "params": map[string]string{"note": "yo"}, "requestId": "req-1",
	})
	if n, err := e.svc.ExecuteDueJobs(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("expected exactly 1 job executed, got n=%d err=%v", n, err)
	}
	sfOut := e.mustStatus(200, "GET", "/api/v1/surfaces/"+surfaceID, agentTok, nil)
	if sfOut["version"].(float64) != 3 || firstText(sfOut["view"]) != "Action inc" {
		t.Fatalf("expected version 3 / Action inc, got %v %v", sfOut["version"], firstText(sfOut["view"]))
	}
	stateRaw, ok, err := e.store.StateGet(programID, "count")
	if err != nil || !ok || string(stateRaw) != "3" {
		t.Fatalf("state count: ok=%v err=%v val=%s", ok, err, string(stateRaw))
	}
	actions := e.events("type=action.received")
	if len(actions) != 2 {
		t.Fatalf("expected 2 action.received events, got %d", len(actions))
	}
	logs := e.events("type=program.log")
	if findEvent(logs, "program.log", func(ev map[string]any) bool {
		msg, _ := ev["message"].(string)
		return strings.Contains(msg, "action inc yo")
	}) == nil {
		t.Fatalf("missing program.log event: %v", logs)
	}

	// Widget delivery attempts are recorded even when APNs is not configured.
	e.mustStatus(200, "PUT", "/api/v1/surfaces/"+surfaceID, agentTok, map[string]any{
		"view": map[string]any{
			"version": 2,
			"root":    map[string]any{"type": "text", "text": "Updated"},
		},
	})
	// The action job published revision 3. The direct edit at revision 4
	// cannot inherit that job, even if the two pushes occur together.
	changes := e.events("type=surface.updated")
	deliveries := e.events("type=delivery")
	for _, version := range []float64{3, 4} {
		change := findEvent(changes, "surface.updated", func(ev map[string]any) bool {
			return ev["surfaceId"] == surfaceID && eventData(t, ev)["version"] == version
		})
		if change == nil {
			t.Fatalf("missing change for revision %v", version)
		}
		revision := eventData(t, change)
		if version == 3 && revision["jobId"] != action["jobId"] || version == 4 && revision["jobId"] != nil {
			t.Fatalf("wrong source job for revision %v", version)
		}
		delivery := findEvent(deliveries, "delivery", func(ev map[string]any) bool {
			data := eventData(t, ev)
			return ev["surfaceId"] == surfaceID && data["version"] == version && data["cycle"] == revision["cycle"] &&
				data["kind"] == "widget_push" && data["status"] == "skipped"
		})
		if delivery == nil {
			t.Fatalf("missing widget delivery for revision %v", version)
		}
	}

	// Source changes advance the grant guard without exposing old scripts.
	nextSource := strings.Replace(counterSource, "let label = \"Run \" + count;", "let label = \"v2 \" + count;", 1)
	updated := e.mustStatus(200, "PUT", "/api/v1/programs/"+programID, agentTok, map[string]any{
		"source": nextSource,
	})
	if _, exposed := updated["versions"]; exposed || updated["source"] != nextSource || updated["latestVersion"].(float64) != 2 {
		t.Fatal("expected only the current script and its approval revision")
	}
	e.mustStatus(200, "PATCH", "/api/v1/programs/"+programID, agentTok, map[string]any{"enabled": false})
	out := e.mustStatus(409, "POST", "/api/v1/programs/"+programID+"/run", agentTok, nil)
	if errCode(out) != "program_disabled" {
		t.Fatalf("expected program_disabled, got %v", out)
	}
	e.mustStatus(200, "PATCH", "/api/v1/programs/"+programID, agentTok, map[string]any{"enabled": true})
	e.mustStatus(202, "POST", "/api/v1/programs/"+programID+"/run", agentTok, nil)
	if _, err := e.svc.ExecuteDueJobs(context.Background(), 10); err != nil {
		t.Fatalf("execute jobs: %v", err)
	}
	sfOut = e.mustStatus(200, "GET", "/api/v1/surfaces/"+surfaceID, agentTok, nil)
	if !strings.HasPrefix(firstText(sfOut["view"]), "v2 ") {
		t.Fatalf("expected v2 label, got %q", firstText(sfOut["view"]))
	}

	e.mustStatus(204, "DELETE", "/api/v1/programs/"+programID, agentTok, nil)
	e.mustStatus(404, "GET", "/api/v1/surfaces/"+surfaceID, agentTok, nil)
	e.mustStatus(404, "GET", "/api/v1/programs/"+programID, agentTok, nil)
	if len(e.events("programId="+programID)) != 0 || len(e.events("surfaceId="+surfaceID)) != 0 {
		t.Fatal("deleted program or card still has visible events")
	}
	_ = deviceID
}

func TestSchedulerPersistsAndSkipsMissedSlots(t *testing.T) {
	e := newTestEnv(t)
	agentTok := e.newAgentToken("agent")
	source := `
export function run(ctx) {
  const n = (orbipin.state.get("ticks") ?? 0) + 1;
  orbipin.state.set("ticks", n);
  orbipin.surface.publish({ key: "tick", title: "Tick", presentations: ["widget"], view: { version: 2, root: { type: "text", text: "Tick " + n } } });
}
`
	created := e.mustStatus(201, "POST", "/api/v1/programs", agentTok, map[string]any{
		"name":   "ticker",
		"source": source,
		"triggers": []map[string]any{
			{"kind": "interval", "config": map[string]any{"everySeconds": 60}},
		},
	})
	programID, _ := created["id"].(string)

	ctx := context.Background()
	if err := e.svc.EnqueueDue(ctx); err != nil {
		t.Fatalf("enqueue due: %v", err)
	}
	if n, _ := e.svc.ExecuteDueJobs(ctx, 10); n != 0 {
		t.Fatalf("expected no due jobs before interval, got %d", n)
	}

	// Advance to the first slot.
	e.now += 60_000
	if err := e.svc.EnqueueDue(ctx); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if err := e.svc.EnqueueDue(ctx); err != nil {
		t.Fatalf("enqueue again: %v", err)
	}
	if n, err := e.svc.ExecuteDueJobs(ctx, 10); err != nil || n != 1 {
		t.Fatalf("expected exactly one job at first slot, n=%d err=%v", n, err)
	}

	// Jump three intervals ahead: missed slots collapse into one job.
	e.now += 180_000
	if err := e.svc.EnqueueDue(ctx); err != nil {
		t.Fatalf("enqueue missed: %v", err)
	}
	if err := e.svc.EnqueueDue(ctx); err != nil {
		t.Fatalf("enqueue missed again: %v", err)
	}
	if n, err := e.svc.ExecuteDueJobs(ctx, 10); err != nil || n != 1 {
		t.Fatalf("expected one collapsed job, n=%d err=%v", n, err)
	}
	raw, _, _ := e.store.StateGet(programID, "ticks")
	if string(raw) != "2" {
		t.Fatalf("expected ticks=2, got %s", string(raw))
	}

	// Restart the process; pending schedule and dedupe survive.
	e.restart()
	// Advance to the next slot (the previous next_run_at was computed into the future).
	detail := e.mustStatus(200, "GET", "/api/v1/programs/"+programID, agentTok, nil)
	nextStr := detail["triggers"].([]any)[0].(map[string]any)["nextRunAt"].(string)
	nextMs, err := model.ParseTime(nextStr)
	if err != nil {
		t.Fatalf("parse nextRunAt: %v", err)
	}
	e.now = nextMs
	if err := e.svc.EnqueueDue(ctx); err != nil {
		t.Fatalf("enqueue after restart: %v", err)
	}
	if err := e.svc.EnqueueDue(ctx); err != nil {
		t.Fatalf("enqueue after restart twice: %v", err)
	}
	if n, err := e.svc.ExecuteDueJobs(ctx, 10); err != nil || n != 1 {
		t.Fatalf("expected one job after restart, n=%d err=%v", n, err)
	}
	raw, _, _ = e.store.StateGet(programID, "ticks")
	if string(raw) != "3" {
		t.Fatalf("expected ticks=3 after restart, got %s", string(raw))
	}

	// Lease recovery: a job claimed by a crashed worker is re-claimed after lease expiry.
	jobID, inserted, err := e.store.EnqueueJob(store.EnqueueJobData{
		ProgramID: programID, Kind: "manual", Payload: json.RawMessage(`{}`),
		IdempotencyKey: "manual:crash-test", RunAtMs: e.now,
	})
	if err != nil || !inserted {
		t.Fatalf("enqueue crash job: inserted=%v err=%v", inserted, err)
	}
	claimed, err := e.store.ClaimDueJobs(e.now, 1000, 10)
	if err != nil || len(claimed) != 1 || claimed[0].ID != jobID {
		t.Fatalf("claim: %v %v", claimed, err)
	}
	e.now += 2000
	reclaimed, err := e.store.ClaimDueJobs(e.now, 1000, 10)
	if err != nil || len(reclaimed) != 1 || reclaimed[0].ID != jobID || reclaimed[0].Attempts != 2 {
		t.Fatalf("expected lease recovery, got %v err=%v", reclaimed, err)
	}
	if err := e.svc.ExecuteJob(ctx, reclaimed[0]); err != nil {
		t.Fatalf("execute reclaimed: %v", err)
	}
	job, _ := e.store.GetJob(jobID)
	if job == nil || job.Status != "done" {
		t.Fatalf("job should be done: %v", job)
	}

	// Expired job is skipped instead of executed.
	expPast := e.now - 1
	expID, _, err := e.store.EnqueueJob(store.EnqueueJobData{
		ProgramID: programID, Kind: "manual", Payload: json.RawMessage(`{}`),
		IdempotencyKey: "manual:expired-test", RunAtMs: e.now, ExpiresAtMs: &expPast,
	})
	if err != nil {
		t.Fatalf("enqueue expired: %v", err)
	}
	if _, err := e.svc.ExecuteDueJobs(ctx, 10); err != nil {
		t.Fatalf("execute expired: %v", err)
	}
	job, _ = e.store.GetJob(expID)
	if job == nil || job.Status != "skipped" {
		t.Fatalf("expired job should be skipped: %v", job)
	}
	if findEvent(e.events("type=job.skipped"), "job.skipped", nil) == nil {
		t.Fatalf("missing job.skipped event")
	}
}

func TestSurfaceValidationLifecycleAndExpiry(t *testing.T) {
	e := newTestEnv(t)
	agentTok := e.newAgentToken("agent")

	// Invalid views rejected.
	out := e.mustStatus(400, "POST", "/api/v1/surfaces", agentTok, map[string]any{
		"title": "Bad", "view": map[string]any{"version": 2, "root": map[string]any{"type": "script"}},
	})
	if errCode(out) != "invalid_view" {
		t.Fatalf("expected invalid_view: %v", out)
	}

	// Live Activity size limit enforced with a clear error.
	children := make([]map[string]any, 0, 20)
	for i := 0; i < 20; i++ {
		children = append(children, map[string]any{"type": "text", "text": strings.Repeat("a", 240)})
	}
	out = e.mustStatus(400, "POST", "/api/v1/surfaces", agentTok, map[string]any{
		"title": "Big", "presentations": []string{"live_activity"},
		"view": map[string]any{"version": 2, "root": map[string]any{"type": "vstack", "gap": 0, "children": children}},
	})
	if errCode(out) != "view_too_large_for_live_activity" {
		t.Fatalf("expected size error: %v", out)
	}

	// Sample surface publish is idempotent by key.
	sample, err := os.ReadFile(filepath.Join("..", "..", "..", "protocol", "examples", "sample-surface.json"))
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}
	first := e.mustStatus(201, "POST", "/api/v1/surfaces", agentTok, sample)
	second := e.mustStatus(201, "POST", "/api/v1/surfaces", agentTok, sample)
	if first["id"] != second["id"] || second["version"].(float64) != 2 {
		t.Fatalf("expected key upsert to bump version, first=%v second=%v", first, second)
	}
	sid, _ := first["id"].(string)
	// Update then end, then ending again is idempotent.
	upd := e.mustStatus(200, "PUT", "/api/v1/surfaces/"+sid, agentTok, map[string]any{
		"view": map[string]any{"version": 2, "root": map[string]any{"type": "text", "text": "Hello"}},
	})
	if upd["version"].(float64) != 3 {
		t.Fatalf("expected version 3 after update: %v", upd["version"])
	}
	ended := e.mustStatus(200, "POST", "/api/v1/surfaces/"+sid+"/end", agentTok, map[string]any{
		"view": map[string]any{"version": 2, "root": map[string]any{"type": "text", "text": "Bye"}},
	})
	if ended["status"] != "ended" || ended["endedAt"] == nil {
		t.Fatalf("expected ended: %v", ended)
	}
	endedAgain := e.mustStatus(200, "POST", "/api/v1/surfaces/"+sid+"/end", agentTok, nil)
	if endedAgain["version"] != ended["version"] {
		t.Fatalf("second end should be idempotent")
	}
	out = e.mustStatus(409, "PUT", "/api/v1/surfaces/"+sid, agentTok, map[string]any{
		"view": map[string]any{"version": 2, "root": map[string]any{"type": "text", "text": "Nope"}},
	})
	if errCode(out) != "surface_ended" {
		t.Fatalf("expected surface_ended: %v", out)
	}

	// Expiry via scheduler.
	exp := e.mustStatus(201, "POST", "/api/v1/surfaces", agentTok, map[string]any{
		"key": "expiring", "title": "Soon", "presentations": []string{"widget"},
		"view":      map[string]any{"version": 2, "root": map[string]any{"type": "text", "text": "Soon"}},
		"expiresAt": model.FormatMs(e.now + 30_000),
	})
	expID, _ := exp["id"].(string)
	e.now += 31_000
	if err := e.svc.EnqueueDue(context.Background()); err != nil {
		t.Fatalf("enqueue due: %v", err)
	}
	got := e.mustStatus(200, "GET", "/api/v1/surfaces/"+expID, agentTok, nil)
	if got["status"] != "ended" {
		t.Fatalf("expected expired surface ended: %v", got)
	}
	if findEvent(e.events("type=surface.expired"), "surface.expired", nil) == nil {
		t.Fatalf("missing surface.expired event")
	}
}

func TestPermissionsFetchSecretsAndWebhook(t *testing.T) {
	e := newTestEnv(t)
	agentTok := e.newAgentToken("agent")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":"pong"}`))
	}))
	defer upstream.Close()

	// Secrets are write-only through the API.
	e.mustStatus(204, "PUT", "/api/v1/secrets/GITHUB_TOKEN", testAdminToken, map[string]any{"value": "s3cret"})
	secrets := e.mustStatus(200, "GET", "/api/v1/secrets", testAdminToken, nil)
	rawSecrets, _ := json.Marshal(secrets)
	if strings.Contains(string(rawSecrets), "s3cret") {
		t.Fatalf("secret value leaked in API response")
	}

	upURL := upstream.URL // http://127.0.0.1:port
	source := fmt.Sprintf(`
export function run(ctx) {
  const res = orbipin.fetch(%q, { headers: { "x-test": "1" } });
  const body = JSON.parse(res.body);
  const secret = orbipin.secret("GITHUB_TOKEN");
  orbipin.surface.publish({
    key: "fetch",
    title: "Fetch",
    presentations: ["widget"],
    view: { version: 2, root: { type: "text", text: body.message + ":" + secret.length } }
  });
}
`, upURL)
	created := e.mustStatus(201, "POST", "/api/v1/programs", agentTok, map[string]any{
		"name":   "fetcher",
		"source": source,
		"permissions": map[string]any{
			"http": []string{"127.0.0.1"}, "state": true, "surfaces": true, "secrets": []string{"GITHUB_TOKEN"},
		},
		"triggers": []map[string]any{{"kind": "webhook", "config": map[string]any{}}},
	})
	programID, _ := created["id"].(string)
	e.mustStatus(200, "PUT", "/api/v1/programs/"+programID+"/grants", testAdminToken, map[string]any{"version": created["latestVersion"], "secrets": []string{"GITHUB_TOKEN"}})
	hookURL, _ := created["triggers"].([]any)[0].(map[string]any)["webhookUrl"].(string)
	if !strings.HasPrefix(hookURL, e.httpSrv.URL+"/api/v1/hooks/") {
		t.Fatalf("unexpected webhookUrl: %q", hookURL)
	}
	hookPath := strings.TrimPrefix(hookURL, e.httpSrv.URL)
	e.mustStatus(202, "POST", hookPath, "", map[string]any{"hello": "world"})
	if n, err := e.svc.ExecuteDueJobs(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("webhook job n=%d err=%v", n, err)
	}
	sf := e.mustStatus(200, "GET", "/api/v1/surfaces?status=active", agentTok, nil)["surfaces"].([]any)[0].(map[string]any)
	if firstText(sf["view"]) != "pong:6" {
		t.Fatalf("expected pong:6, got %q", firstText(sf["view"]))
	}

	// Unknown webhook key returns 404.
	e.mustStatus(404, "POST", "/api/v1/hooks/does-not-exist", "", map[string]any{})

	// Disallowed host fails and schedules a retry.
	badSource := fmt.Sprintf(`
export function run(ctx) {
  orbipin.fetch(%q);
}
`, upURL)
	e.mustStatus(201, "POST", "/api/v1/programs", agentTok, map[string]any{
		"name":   "bad-fetcher",
		"source": badSource,
		"permissions": map[string]any{
			"http": []string{}, "state": true, "surfaces": true, "secrets": []string{},
		},
	})
	e.mustStatus(202, "POST", "/api/v1/programs/"+programIDForName(t, e, agentTok, "bad-fetcher")+"/run", agentTok, nil)
	if _, err := e.svc.ExecuteDueJobs(context.Background(), 10); err != nil {
		t.Fatalf("execute bad fetch: %v", err)
	}
	found := false
	for _, ev := range e.events("type=program.run") {
		if ev["level"] != "warn" {
			continue
		}
		data := eventData(t, ev)
		msg, _ := data["error"].(string)
		if strings.Contains(msg, "not allowed") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected retry event containing 'not allowed'")
	}
	_ = programID
}

func programIDForName(t *testing.T, e *testEnv, token, name string) string {
	t.Helper()
	out := e.mustStatus(200, "GET", "/api/v1/programs", token, nil)
	for _, item := range out["programs"].([]any) {
		m := item.(map[string]any)
		if m["name"] == name {
			id, _ := m["id"].(string)
			return id
		}
	}
	t.Fatalf("program %q not found", name)
	return ""
}

func firstText(viewAny any) string {
	m, ok := viewAny.(map[string]any)
	if !ok {
		return ""
	}
	return findText(m["root"])
}

func findText(node any) string {
	m, ok := node.(map[string]any)
	if !ok {
		return ""
	}
	if m["type"] == "text" {
		s, _ := m["text"].(string)
		return s
	}
	if children, ok := m["children"].([]any); ok {
		for _, c := range children {
			if s := findText(c); s != "" {
				return s
			}
		}
	}
	return ""
}
