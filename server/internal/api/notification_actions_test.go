package api_test

import (
	"strings"
	"testing"

	"github.com/orbipin/orbipin/server/internal/model"
)

func TestNotificationActionHTTP(t *testing.T) {
	e := newTestEnv(t)
	e.svc.OnWakeDelivery = func() {} // Simulate APNs acceptance explicitly.
	device, token := e.pairDevice()
	_, other := e.pairDevice()
	if err := e.store.UpdateDevicePushToken(device, "app", "route"); err != nil {
		t.Fatal(err)
	}
	agent := e.newAgentToken("author")
	const src = `export function run(ctx){
		if(ctx.trigger.kind==='action'){
			const x=ctx.event.payload;
			if(x.actionId!=='confirm'||x.params.value!=='yes'||x.surfaceId||!x.notificationId)throw Error("bad payload")
			orbipin.state.set("confirmed",true)
		}else{
			orbipin.notify({key:"ready",title:"Reminder",body:"Tap to confirm",onTap:{actionId:"confirm",params:{value:"yes"}}})
		}
	}`
	program := e.mustStatus(201, "POST", "/api/v1/programs", agent, map[string]any{
		"name": "notification-only", "source": src, "permissions": map[string]any{"state": true, "notifications": true, "surfaces": false},
		"triggers": []any{map[string]any{"kind": "action", "config": map[string]string{"actionId": "confirm"}}},
	})
	id := program["id"].(string)
	e.mustStatus(202, "POST", "/api/v1/programs/"+id+"/run", agent, nil)
	executePending(t, e)
	n, err := e.store.ClaimNotification(model.NowMs())
	if err != nil || n == nil || !n.HasAction {
		t.Fatal("missing action", err)
	}
	const endpoint = "/api/v1/device/notification-actions"
	body := map[string]string{"notificationId": strings.ToUpper(n.ID)}
	e.mustStatus(401, "POST", endpoint, "", body)
	e.mustStatus(403, "POST", endpoint, agent, body)
	e.mustStatus(403, "POST", endpoint, testAdminToken, body)
	e.mustStatus(404, "POST", endpoint, token, body)
	n.Accepted = true
	if err := e.store.CompleteNotification(*n, 0); err != nil {
		t.Fatal(err)
	}
	e.mustStatus(404, "POST", endpoint, other, body)
	e.mustStatus(400, "POST", endpoint, token, map[string]string{"notificationId": n.ID, "actionId": "forged"})
	e.mustStatus(400, "POST", endpoint, token, map[string]string{"notificationId": "bad"})
	e.mustStatus(204, "POST", endpoint, token, body)
	e.mustStatus(204, "POST", endpoint, token, body)
	e.now = model.NowMs()
	executePending(t, e)
	if raw, ok, err := e.store.StateGet(id, "confirmed"); err != nil || !ok || string(raw) != "true" {
		t.Fatal("action did not run")
	}
	if events := e.events("type=action.received"); len(events) != 0 {
		t.Fatal("tap tracking event recorded")
	}
}
