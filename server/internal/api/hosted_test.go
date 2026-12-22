package api_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/api"
	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/appleid"
	"github.com/orbipin/orbipin/server/internal/runtime"
	"github.com/orbipin/orbipin/server/internal/store"
)

type fakeApple struct{}

func (fakeApple) Verify(_ context.Context, p appleid.Proof) (appleid.Identity, error) {
	if p.AuthorizationCode != "fixture" || p.IdentityToken == "" {
		return appleid.Identity{}, appleid.ErrProof
	}
	return appleid.Identity{Subject: p.IdentityToken, ClientID: "com.orbipin.app"}, nil
}

// This fake identity provider exists only in the test binary. Run with
// ORBIPIN_TEST_SOCKET to cover the production gVisor path as well.
func TestHostedAccounts(t *testing.T) {
	dsn := os.Getenv("ORBIPIN_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("requires temporary Postgres")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pg, err := store.OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	v, err := store.NewVault(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	pg.UseVault(v)
	rt := runtime.New()
	if sock := os.Getenv("ORBIPIN_TEST_SOCKET"); sock != "" {
		rt = runtime.NewIsolated(sock)
	}
	push, _ := apns.New(apns.Config{})
	app := api.NewHosted(pg, fakeApple{}, nil, push, rt, "https://orbipin.oines.dev")
	toolDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(toolDir, "darwin-arm64"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(toolDir, "darwin-arm64", "orbipin-preview"), []byte("fixture tool"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.ConfigurePreviewTools(toolDir); err != nil {
		t.Fatal(err)
	}
	e := &testEnv{t: t, httpSrv: httptest.NewServer(app)}
	defer e.httpSrv.Close()
	done := make(chan struct{})
	go func() { defer close(done); app.Run(ctx) }()
	defer func() { cancel(); <-done }()
	const login = "/api/v1/auth/apple"
	proof := func(user string) map[string]any {
		nonce := e.mustStatus(200, "POST", login+"/challenge", "", nil)["nonce"]
		return map[string]any{"nonce": nonce, "identityToken": user, "authorizationCode": "fixture", "device": map[string]any{"name": "Phone", "platform": "ios", "capabilities": map[string]bool{"widgets": true}}}
	}
	signIn := func(user string) (string, string) {
		body := proof(user)
		resp := e.mustStatus(200, "POST", login, "", body)
		if resp["device"].(map[string]any)["isAdmin"] != true {
			t.Fatal("not a management device")
		}
		e.mustStatus(401, "POST", login, "", body)
		return resp["managementToken"].(string), resp["token"].(string)
	}
	userA, userB := store.NewID("alice"), store.NewID("bob")
	manager, widget := signIn(userA)
	other, otherWidget := signIn(userB)
	e.mustStatus(403, "GET", "/api/v1/devices", widget, nil)
	e.mustStatus(404, "POST", "/api/v1/pairing-codes", manager, nil)
	makeAgent := func(token string) map[string]any {
		return e.mustStatus(201, "POST", "/api/v1/tokens", token, map[string]string{"name": "Helper"})
	}
	created := makeAgent(manager)
	agent := created["token"].(string)
	testWidgetEditor(t, e, agent, widget, other)
	const download = "/api/v1/tools/preview"
	catalog := e.mustStatus(200, "GET", download, agent, nil)["platforms"].(map[string]any)
	tool := catalog["darwin-arm64"].(map[string]any)
	if tool["filename"] != "orbipin-preview" || tool["png"] != true || tool["sha256"] != fmt.Sprintf("%x", sha256.Sum256([]byte("fixture tool"))) || tool["path"] != nil {
		t.Fatal("bad tool catalog")
	}
	if code, raw := e.raw("GET", download+"/darwin-arm64", agent, nil); code != 200 || string(raw) != "fixture tool" {
		t.Fatal("wrong preview executable")
	}
	e.mustStatus(401, "GET", download, "", nil)
	e.mustStatus(403, "GET", download, widget, nil)
	e.mustStatus(403, "GET", download+"/darwin-arm64", manager, nil)
	if code, _ := e.raw("GET", download+"/not-a-platform", agent, nil); code != 404 {
		t.Fatal("unknown platform accepted")
	}
	if status, _ := e.raw("GET", "/s/"+agent+"/SKILL.md", "", nil); status != 200 {
		t.Fatalf("skill %d", status)
	}
	const refresh = "/api/v1/skill/private"
	if code, data := e.raw("GET", refresh, agent, nil); code != 200 || !strings.Contains(string(data), agent) {
		t.Fatal("expected Agent's private Skill")
	}
	e.mustStatus(403, "GET", refresh, manager, nil)
	e.mustStatus(403, "GET", refresh, widget, nil)
	input := map[string]any{"name": "counter", "source": counterSource, "permissions": map[string]bool{"state": true, "surfaces": true}, "triggers": []any{map[string]any{"kind": "webhook"}, map[string]any{"kind": "action", "config": map[string]string{"actionId": "inc"}}}}
	program := e.mustStatus(201, "POST", "/api/v1/programs", agent, input)
	path := "/api/v1/programs/" + program["id"].(string)
	e.mustStatus(404, "GET", path, other, nil)
	e.mustStatus(201, "POST", "/api/v1/programs", other, input)
	e.mustStatus(202, "POST", path+"/run", agent, nil)
	const state = "/api/v1/device/state"
	waitFor := func(minVersion float64) string {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			rows := e.mustStatus(200, "GET", state, widget, nil)["surfaces"].([]any)
			if len(rows) > 0 {
				s := rows[0].(map[string]any)
				if s["version"].(float64) >= minVersion {
					return s["id"].(string)
				}
			}
			time.Sleep(45 * time.Millisecond)
		}
		events := e.mustStatus(200, "GET", "/api/v1/events", agent, nil)
		t.Fatalf("no version %v: %v", minVersion, events["events"])
		return ""
	}
	sf := waitFor(1)
	e.mustStatus(202, "POST", "/api/v1/actions", widget, map[string]string{"surfaceId": sf, "actionId": "inc", "requestId": "once"})
	waitFor(2)
	for _, trig := range program["triggers"].([]any) {
		if u, ok := trig.(map[string]any)["webhookUrl"].(string); ok && u != "" {
			e.mustStatus(202, "POST", strings.TrimPrefix(u, "https://orbipin.oines.dev"), "", nil)
		}
	}
	waitFor(3)
	if len(e.mustStatus(200, "GET", state, otherWidget, nil)["surfaces"].([]any)) != 0 {
		t.Fatal("cross-account data")
	}
	testSkillNotification(t, e, agent)
	second, secondWidget := signIn(userA)
	if len(e.mustStatus(200, "GET", state, secondWidget, nil)["surfaces"].([]any)) != 1 {
		t.Fatal("missing sync")
	}
	testHostedExample(t, e, second, widget, otherWidget)
	e.mustStatus(204, "DELETE", "/api/v1/tokens/"+created["id"].(string), second, nil)
	e.mustStatus(401, "GET", download+"/darwin-arm64", agent, nil)
	e.mustStatus(401, "GET", refresh, agent, nil)
	e.mustStatus(401, "GET", path, agent, nil)
	if status, _ := e.raw("GET", "/s/"+agent+"/SKILL.md", "", nil); status != 404 {
		t.Fatal("revoked skill")
	}
	e.mustStatus(204, "DELETE", "/api/v1/device/self", widget, nil)
	e.mustStatus(401, "GET", path, manager, nil)
	e.mustStatus(403, "DELETE", "/api/v1/account", second, proof(userB))
	e.mustStatus(204, "DELETE", "/api/v1/account", second, proof(userA))
	e.mustStatus(401, "GET", state, secondWidget, nil)
	e.mustStatus(200, "GET", state, otherWidget, nil)
	e.mustStatus(204, "DELETE", "/api/v1/device/self", otherWidget, nil)
	other, _ = signIn(userB)
	e.mustStatus(204, "DELETE", "/api/v1/account", other, proof(userB))
}

// Run the actual Skill example through the hosted scheduler. The fixture
// has no push provider or device route, so no network notification can escape.
func testSkillNotification(t *testing.T, e *testEnv, token string) {
	t.Helper()
	_, doc := e.raw("GET", "/references/notifications.md", "", nil)
	_, example, _ := strings.Cut(string(doc), "### Notifications")
	_, js, _ := strings.Cut(example, "```js\n")
	source, _, ok := strings.Cut(js, "\n```")
	if !ok {
		t.Fatal("no example notification")
	}
	result := e.mustStatus(201, "POST", "/api/v1/programs", token, map[string]any{
		"name": "build-failed", "permissions": map[string]bool{"notifications": true, "surfaces": false}, "source": source,
	})
	id := result["id"].(string)
	receipt := e.mustStatus(202, "POST", "/api/v1/programs/"+id+"/run", token, map[string]any{"payload": map[string]any{"failed": true, "buildId": "42"}})
	jobID, ok := receipt["jobId"].(string)
	if !ok || jobID == "" {
		t.Fatal("run missing job ID")
	}
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		events := e.mustStatus(200, "GET", "/api/v1/events?programId="+id, token, nil)["events"].([]any)
		for _, item := range events {
			ev := item.(map[string]any)
			data, _ := ev["data"].(map[string]any)
			if data["jobId"] != jobID {
				continue
			}
			if ev["type"] == "program.failed" {
				t.Fatalf("example failed: %s", ev["message"])
			}
			if ev["type"] == "delivery" && data["kind"] == "notification" && data["status"] == "skipped" {
				return
			}
		}
		time.Sleep(70 * time.Millisecond)
	}
	t.Fatal("no notification delivery receipt for the Skill example")
}

// The hosted scheduler must see the starter's real first run. A manager
// installs on one device; a second device reads the resulting widget.
func testHostedExample(t *testing.T, e *testEnv, manager, device, other string) {
	t.Helper()
	const path = examplePath + "checklist"
	const language = `{"language":"zh"}`
	const state = "/api/v1/device/state"
	receipt := e.mustStatus(202, "POST", path, manager, language)
	program := receipt["programId"].(string)
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		for _, raw := range e.mustStatus(200, "GET", state, device, nil)["surfaces"].([]any) {
			item := raw.(map[string]any)
			if item["programId"] != program {
				continue
			}
			if item["key"] != "checklist" {
				t.Fatal("wrong example surface")
			}
			again := e.mustStatus(200, "POST", path, manager, language)
			if again["programId"] != program || again["jobId"] != nil {
				t.Fatal("duplicate install")
			}
			if len(e.mustStatus(200, "GET", state, other, nil)["surfaces"].([]any)) != 0 {
				t.Fatal("starter crossed workspaces")
			}
			return
		}
		time.Sleep(60 * time.Millisecond)
	}
	t.Fatal("starter card not delivered")
}
