package api_test

import (
	"net/http/httptest"
	"os"
	"testing"

	"github.com/orbipin/orbipin/server/internal/api"
	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/bus"
	"github.com/orbipin/orbipin/server/internal/core"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/runtime"
	"github.com/orbipin/orbipin/server/internal/store"
)

func TestDeleteWidgetCardKeepsAutomation(t *testing.T) {
	e := newTestEnv(t)
	e.svc.OnWakeDelivery = func() {}
	device, token := e.pairDevice()
	if err := e.store.UpdateDevicePushToken(device, "app", "route"); err != nil {
		t.Fatal(err)
	}
	agent := e.newAgentToken("author")
	const script = `export function run(){
		const n=(orbipin.state.get("n")||0)+1
		orbipin.state.set("n",n)
		const view={version:2,root:{type:"text",text:"Run "+n}}
		const saved=orbipin.state.get("ID")
		if(saved) orbipin.surface.update(saved,{view})
		const first=orbipin.surface.publish({title:"Build",key:"build",cardKey:"ci",view})
		if(!saved) orbipin.state.set("ID",first.id)
		orbipin.surface.publish({title:"Live",key:"live",cardKey:"ci",presentations:["live_activity"],view})
		if(n>1)orbipin.surface.publish({title:"Extra",key:"new-"+n,cardKey:"ci",view})
		orbipin.surface.publish({title:"Keep "+n,key:"keep",view})
		orbipin.notify({key:"n"+n,title:"CI",body:"Run "+n})
	}`
	program := e.mustStatus(201, "POST", "/api/v1/programs", agent, map[string]any{
		"name": "builds", "source": script, "permissions": map[string]bool{"surfaces": true, "state": true, "notifications": true},
		"triggers": []any{map[string]any{"kind": "action", "config": map[string]string{"actionId": "run"}}},
	})
	pid := program["id"].(string)
	run := func() {
		t.Helper()
		job := e.mustStatus(202, "POST", "/api/v1/programs/"+pid+"/run", agent, nil)
		executePending(t, e)
		if j, err := e.store.GetJob(job["jobId"].(string)); err != nil || j == nil || j.Status != "done" {
			t.Fatal("automation failed", j, err)
		}
	}
	state := func() []any { return e.mustStatus(200, "GET", "/api/v1/device/state", token, nil)["surfaces"].([]any) }
	run()
	records := map[string]map[string]any{}
	for _, item := range state() {
		row := item.(map[string]any)
		records[row["key"].(string)] = row
	}
	if len(records) != 3 || records["build"]["cardId"] != records["live"]["cardId"] {
		t.Fatal("unexpected initial presentations")
	}
	legacy := "/api/v1/cards/" + records["live"]["id"].(string)
	card := "/api/v1/cards/" + records["build"]["cardId"].(string)
	e.mustStatus(409, "DELETE", card, token, nil)
	e.mustStatus(404, "DELETE", legacy, token, nil)
	e.mustStatus(400, "DELETE", legacy+"?scope=other", token, nil)
	e.mustStatus(400, "DELETE", legacy+"?scope=widget&scope=other", token, nil)
	e.mustStatus(403, "DELETE", legacy+"?scope=widget", agent, nil)
	e.mustStatus(200, "PATCH", card, token, `{"paused":true,"locations":[]}`)
	e.mustStatus(204, "DELETE", legacy+"?scope=widget", token, nil)
	e.mustStatus(404, "PATCH", card, testAdminToken, `{"paused":false}`)
	e.mustStatus(404, "DELETE", card+"?scope=widget", token, nil)
	for _, key := range []string{"build", "live"} {
		id := records[key]["id"].(string)
		e.mustStatus(404, "GET", "/api/v1/surfaces/"+id, agent, nil)
		e.mustStatus(404, "POST", "/api/v1/actions", token, map[string]string{"surfaceId": id, "actionId": "run"})
	}
	notify := func(body string) {
		t.Helper()
		n, err := e.store.ClaimNotification(model.NowMs())
		if err != nil || n == nil || n.SkipReason != "" || n.Body != body {
			t.Fatalf("lost notification %s: %#v %v", body, n, err)
		}
		if err := e.store.CompleteNotification(*n, 0); err != nil {
			t.Fatal(err)
		}
	}
	notify("Run 1")
	e.restart()
	e.svc.OnWakeDelivery = func() {}
	run()
	notify("Run 2")
	rows := state()
	if len(rows) != 1 || rows[0].(map[string]any)["title"] != "Keep 2" {
		t.Fatal("deleted card returned or affected sibling", rows)
	}
	if rows := e.mustStatus(200, "GET", "/api/v1/surfaces?programId="+pid, agent, nil)["surfaces"].([]any); len(rows) != 1 {
		t.Fatal("deleted row leaked into history", rows)
	}
	e.mustStatus(204, "DELETE", "/api/v1/cards/"+records["keep"]["cardId"].(string)+"?scope=widget", testAdminToken, nil)
	run()
	notify("Run 3")
	if len(state()) != 0 {
		t.Fatal("key or cardKey restored a deleted widget")
	}
	if v, ok, err := e.store.StateGet(pid, "n"); err != nil || !ok || string(v) != "3" {
		t.Fatal("lost automation state")
	}
	e.mustStatus(204, "DELETE", "/api/v1/programs/"+pid, agent, nil)
}

func TestDeleteWidgetCardStandaloneLegacyID(t *testing.T) {
	e := newTestEnv(t)
	_, token := e.pairDevice()
	card := e.mustStatus(201, "POST", "/api/v1/surfaces", testAdminToken, plainCard("widget"))
	live := e.mustStatus(201, "POST", "/api/v1/surfaces", testAdminToken, plainCard("live_activity"))
	e.mustStatus(204, "DELETE", "/api/v1/cards/"+card["id"].(string)+"?scope=widget", token, nil)
	e.mustStatus(404, "GET", "/api/v1/surfaces/"+live["id"].(string), testAdminToken, nil)
	fresh := e.mustStatus(201, "POST", "/api/v1/surfaces", testAdminToken, plainCard("widget"))
	if fresh["id"] == card["id"] {
		t.Fatal("standalone card was not erased")
	}
}

func TestHostedDeleteWidgetCardTenantAndTokens(t *testing.T) {
	dsn := os.Getenv("ORBIPIN_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("requires temporary Postgres")
	}
	ctx := t.Context()
	db, err := store.OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	push, _ := apns.New(apns.Config{})
	rt := runtime.New()
	e := &testEnv{t: t, httpSrv: httptest.NewServer(api.NewHosted(db, fakeApple{}, nil, push, rt, "https://orbipin.oines.dev"))}
	defer e.httpSrv.Close()
	var sessions []struct{ admin, token, first, second string }
	for range 2 {
		sub := store.NewID("apple")
		s, err := db.AppleWorkspace(ctx, sub)
		if err != nil {
			t.Fatal(err)
		}
		defer db.DeleteAccount(ctx, s.WorkspaceID(), sub)
		user, err := s.RegisterDevice(model.Device{Platform: "ios"})
		if err != nil {
			t.Fatal(err)
		}
		admin := user.ManagementToken
		created := e.mustStatus(201, "POST", "/api/v1/programs", admin, map[string]string{"name": "same", "source": counterSource})
		pid := created["id"].(string)
		svc := core.New(s, bus.New(), push, rt, "")
		publish := func(key string) string {
			title := "Active"
			sf, err := svc.PublishSurface(&pid, model.SurfaceInput{Key: &key, CardKey: &key, Title: &title, View: []byte(`{"version":2,"root":{"type":"text","text":"ok"}}`)})
			if err != nil {
				t.Fatal(err)
			}
			return sf.CardID
		}
		sessions = append(sessions, struct{ admin, token, first, second string }{admin, user.Token, publish("same"), publish("second")})
	}
	a, b := sessions[0], sessions[1]
	path := "/api/v1/cards/" + a.first + "?scope=widget"
	e.mustStatus(404, "DELETE", path, b.admin, nil)
	e.mustStatus(404, "DELETE", path, b.token, nil)
	e.mustStatus(204, "DELETE", path, a.admin, nil)
	e.mustStatus(204, "DELETE", "/api/v1/cards/"+a.second+"?scope=widget", a.token, nil)
	for token, want := range map[string]int{a.token: 0, b.token: 2} {
		if rows := e.mustStatus(200, "GET", "/api/v1/device/state", token, nil)["surfaces"].([]any); len(rows) != want {
			t.Fatal("cross-tenant delete", len(rows), want)
		}
	}
}
