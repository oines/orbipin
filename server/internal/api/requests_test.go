package api_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/orbipin/orbipin/server/internal/api"
	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/runtime"
	"github.com/orbipin/orbipin/server/internal/store"
)

func TestHostedDeviceRequests(t *testing.T) {
	dsn := os.Getenv("ORBIPIN_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("requires temporary Postgres")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	db, err := store.OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	vault, err := store.NewVault(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	db.UseVault(vault)
	push, _ := apns.New(apns.Config{})
	app := api.NewHosted(db, fakeApple{}, nil, push, runtime.New(), "https://orbipin.oines.dev")
	e := &testEnv{t: t, httpSrv: httptest.NewServer(api.WithLogging(app))}
	defer e.httpSrv.Close()
	done := make(chan struct{})
	go func() { defer close(done); app.Run(ctx) }()
	defer func() { cancel(); <-done }()
	const base = "/api/v1"
	const device = base + "/device/requests"
	const requests = base + "/requests"
	const caps = base + "/capabilities"
	login := func(user string) (string, string) {
		const path = base + "/auth/apple"
		nonce := e.mustStatus(200, "POST", path+"/challenge", "", nil)["nonce"]
		resp := e.mustStatus(200, "POST", path, "", map[string]any{"nonce": nonce, "identityToken": user, "authorizationCode": "fixture", "device": map[string]any{"name": "iPhone", "platform": "ios", "capabilities": map[string]bool{"widgets": true}}})
		return resp["managementToken"].(string), resp["token"].(string)
	}
	uid := store.NewID("request")
	manager, widget := login(uid)
	otherPhone, _ := login(uid)
	makeAgent := func(name string) string {
		return e.mustStatus(201, "POST", base+"/tokens", manager, map[string]string{"name": name})["token"].(string)
	}
	agent, other := makeAgent("Assistant"), makeAgent("Guest")
	input := map[string]any{"key": "focus-1", "type": "timer.start", "params": map[string]any{"durationSeconds": 1500}, "reason": "Focus"}
	e.mustStatus(409, "POST", requests, agent, input)
	e.mustStatus(403, "POST", requests, manager, input)
	e.mustStatus(403, "POST", device+"/register", widget, nil)
	e.mustStatus(204, "POST", device+"/register", manager, map[string]any{"version": 1, "kinds": []string{"timer.start", "calendar.events.query", "location.get"}})
	info := e.mustStatus(200, "GET", caps+"/timers", agent, nil)["operations"].(map[string]any)
	if info["timer.start"].(map[string]any)["available"] != true || info["timer.pause"].(map[string]any)["available"] != false {
		t.Fatal(info)
	}
	for _, group := range []string{"calendar", "alarms", "reminders", "location", "timers"} {
		example := e.mustStatus(200, "GET", caps+"/"+group, agent, nil)["example"]
		code, raw := e.raw("POST", requests, agent, example)
		if code != 202 && code != 409 {
			t.Fatalf("invalid %s example: %s", group, raw)
		}
		if code == 202 {
			var r struct{ ID string }
			json.Unmarshal(raw, &r)
			e.mustStatus(200, "POST", requests+"/"+r.ID+"/cancel", agent, nil)
		}
	}
	input["key"] = "distinct"
	start := time.Now()
	req := e.mustStatus(202, "POST", requests, agent, input)
	if time.Since(start) > 3*time.Second {
		t.Fatal("creation blocked on device")
	}
	id := req["id"].(string)
	path := requests + "/" + id
	if req["next"].(map[string]any)["path"] != "/requests/"+id || req["ttlSeconds"] != float64(120) {
		t.Fatal(req)
	}
	if retry := e.mustStatus(202, "POST", requests, agent, input); retry["id"] != id {
		t.Fatal("duplicate request")
	}
	if status := e.mustStatus(200, "GET", path, agent, nil); status["status"] != "pending" || !strings.Contains(status["instruction"].(string), "Keep this turn active") {
		t.Fatal(status)
	}
	e.mustStatus(404, "GET", path, other, nil)
	e.mustStatus(404, "POST", path+"/cancel", other, nil)
	e.mustStatus(403, "GET", device, widget, nil)
	e.mustStatus(403, "GET", device, agent, nil)
	e.mustStatus(404, "GET", device+"/"+id, otherPhone, nil)
	if tasks := e.mustStatus(200, "GET", device, manager, nil)["requests"].([]any); len(tasks) != 1 {
		t.Fatal(tasks)
	}
	claim := uuid.NewString()
	e.mustStatus(200, "POST", device+"/"+id+"/claim", manager, map[string]any{"claimId": claim})
	e.mustStatus(409, "POST", path+"/cancel", agent, nil)
	if status := e.mustStatus(200, "GET", path, agent, nil); status["status"] != "executing" || status["next"] == nil {
		t.Fatal(status)
	}
	resolve := func(id, claim string) {
		e.mustStatus(200, "POST", device+"/"+id+"/result", manager, map[string]any{"status": "completed", "claimId": claim, "data": map[string]any{"id": "private-device-result"}})
	}
	resolve(id, claim)
	resolve(id, claim)
	status := e.mustStatus(200, "GET", path, agent, nil)
	if status["status"] != "completed" || status["next"] != nil || status["instruction"] != nil || status["result"].(map[string]any)["data"].(map[string]any)["id"] != "private-device-result" {
		t.Fatal(status)
	}
	e.mustStatus(404, "GET", path, other, nil)

	// Check the actual asynchronous JS path, including the version-specific
	// completion handler. Neither log messages nor error details may leak.
	source := `export function run(ctx) {
  if(ctx.event.type==="manual") orbipin.request({key:"timer",type:"timer.start",reason:"Focus",params:{durationSeconds:1500}})
  else if(ctx.event.type==="request.completed") {
   orbipin.log(ctx.event.payload.result.data.id)
   if(ctx.event.payload.result.data.id!=="private-device-result") throw Error("missing callback")
   orbipin.surface.publish({key:"status",title:"Ready",view:{version:2,root:{type:"text",text:"Ready"}}})
  }
 }`
	program := e.mustStatus(201, "POST", base+"/programs", agent, map[string]any{"name": "device-test", "source": source, "permissions": map[string]bool{"requests": true, "surfaces": true}})
	e.mustStatus(202, "POST", base+"/programs/"+program["id"].(string)+"/run", agent, nil)
	until := func(test func() bool) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			if test() {
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("device callback timeout: %v", e.mustStatus(200, "GET", base+"/events", agent, nil))
	}
	until(func() bool {
		tasks := e.mustStatus(200, "GET", device, manager, nil)["requests"].([]any)
		if len(tasks) == 0 {
			return false
		}
		id = tasks[0].(map[string]any)["id"].(string)
		return true
	})
	e.mustStatus(404, "GET", requests+"/"+id, agent, nil)
	claim = uuid.NewString()
	e.mustStatus(200, "POST", device+"/"+id+"/claim", manager, map[string]any{"claimId": claim})
	resolve(id, claim)
	until(func() bool {
		return len(e.mustStatus(200, "GET", base+"/surfaces", agent, nil)["surfaces"].([]any)) > 0
	})
	if _, raw := e.raw("GET", base+"/events", other, nil); strings.Contains(string(raw), "private-device-result") {
		t.Fatal("shared log contained request data")
	}
	// Only remote operations may create requests, including after the
	// system catalog starts advertising local capabilities.
	local := e.mustStatus(200, "GET", caps+"/device", agent, nil)
	if local["request"] != nil || local["operations"].(map[string]any)["device.info"].(map[string]any)["available"] != false {
		t.Fatal("advertised local API as remote")
	}
	e.mustStatus(400, "POST", requests, agent, map[string]any{"type": "device.info", "reason": "x", "key": "local"})
	for _, auth := range []string{manager, otherPhone} {
		e.mustStatus(204, "POST", device+"/register", auth, map[string]any{"version": 2, "kinds": []string{"timer.start"}, "quick": []string{"timer.start"}})
	}
	input["key"] = "multi"
	shared := e.mustStatus(202, "POST", requests, agent, input)["id"].(string)
	for _, auth := range []string{manager, otherPhone} {
		if e.mustStatus(200, "GET", device+"/"+shared, auth, nil)["id"] != shared {
			t.Fatal("different request IDs")
		}
	}
	e.mustStatus(200, "POST", device+"/"+shared+"/result", otherPhone, map[string]any{"status": "rejected"})
	e.mustStatus(404, "POST", device+"/"+shared+"/claim", manager, map[string]any{"claimId": uuid.NewString()})
	if e.mustStatus(200, "GET", requests+"/"+shared, agent, nil)["status"] != "rejected" {
		t.Fatal("rejection lost")
	}

}
