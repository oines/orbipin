package api_test

import (
	"strings"
	"testing"
)

func TestQueuedTapKeepsOriginalProgramAndTrigger(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		edit                  map[string]any
		wantStatus, wantCount string
	}{
		{"source", map[string]any{"source": strings.Replace(counterSource, "+ 1;", "+ 100;", 1)}, "skipped", "1"},
		{"permissions", map[string]any{"permissions": map[string]bool{"notifications": true}}, "skipped", "1"},
		{"trigger", map[string]any{"triggers": []any{}}, "skipped", "1"},
		{"description", map[string]any{"displayName": "New title"}, "done", "2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEnv(t)
			_, device := e.pairDevice()
			token := e.newAgentToken("author")
			trigger := map[string]any{"kind": "action", "config": map[string]string{"actionId": "inc"}}
			p := e.mustStatus(201, "POST", "/api/v1/programs", token, map[string]any{"name": "counter", "source": counterSource, "triggers": []any{trigger}})
			id := p["id"].(string)
			path := "/api/v1/programs/" + id
			e.mustStatus(202, "POST", path+"/run", token, nil)
			executePending(t, e)
			surfaces, err := e.store.ActiveSurfacesForProgram(id)
			if err != nil || len(surfaces) != 1 {
				t.Fatal(surfaces, err)
			}
			tap := map[string]string{"surfaceId": surfaces[0].ID, "actionId": "inc", "requestId": "original"}
			queued := e.mustStatus(202, "POST", "/api/v1/actions", device, tap)
			e.mustStatus(200, "PUT", path, token, tc.edit)
			e.restart()
			if tc.name == "source" {
				retry := e.mustStatus(202, "POST", "/api/v1/actions", device, tap)
				if retry["jobId"] != queued["jobId"] {
					t.Fatal("a retry ran new code")
				}
			}
			executePending(t, e)
			j, err := e.store.GetJob(queued["jobId"].(string))
			if err != nil || j == nil || j.Status != tc.wantStatus || j.Attempts != 1 {
				t.Fatalf("unexpected job %+v %v", j, err)
			}
			if count, ok, err := e.store.StateGet(id, "count"); err != nil || !ok || string(count) != tc.wantCount {
				t.Fatalf("count=%s want %s err %v", count, tc.wantCount, err)
			}
		})
	}
}
