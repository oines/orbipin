package runtime

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/sandbox"
)

type probeHost struct {
	Host
	value         any
	reads         int
	logs          int
	notifications []map[string]any
}

func (h *probeHost) StateSet(key string, v any) error         { h.value = v; return nil }
func (h *probeHost) StateGet(key string) (any, error)         { return h.value, nil }
func (h *probeHost) Log(msg string, v any) error              { h.logs++; return nil }
func (h *probeHost) Secret(name string) (string, bool, error) { h.reads++; return "", false, nil }

func (h *probeHost) Notify(fields map[string]any) error {
	h.notifications = append(h.notifications, fields)
	return nil
}

// The default fixture uses the real guest and API codecs, without requiring
// Linux or runsc on development Macs. Set the socket to check a real deployment.
func isolatedFixture(t *testing.T) *Engine {
	t.Helper()
	if socket := os.Getenv("ORBIPIN_TEST_SOCKET"); socket != "" {
		return NewIsolated(socket)
	}
	// A short directory avoids macOS's Unix socket path length limit.
	dir, err := os.MkdirTemp("", "op-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	addr := filepath.Join(dir, "run")
	l, err := net.Listen("unix", addr)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = RunOnce(conn, conn)
	}()
	t.Cleanup(func() { l.Close(); <-done })
	return NewIsolated(addr)
}

func TestIsolatedHostCallbacks(t *testing.T) {
	h := &probeHost{}
	err := isolatedFixture(t).Run(t.Context(), RunSpec{
		Source: `export function run(ctx) {
			orbipin.state.set("n", ctx.x + 1);
			if (orbipin.state.get("n") !== 42) throw new Error("bad result");
			orbipin.log("ok");
		}`, Input: map[string]any{"x": 41},
	}, h)
	if err != nil || h.logs != 1 || h.value != float64(42) {
		t.Fatalf("callback: %v, %+v", err, h)
	}
}

func TestIsolatedSecretNotForwarded(t *testing.T) {
	h := &probeHost{}
	err := isolatedFixture(t).Run(t.Context(), RunSpec{Source: `export function run(){orbipin.secret("TOKEN");}`}, h)
	if err == nil || h.reads != 0 {
		t.Fatalf("credential: %v, %d reads", err, h.reads)
	}
	// A compromised guest cannot bypass the JS binding via a raw RPC either.
	_, err = (call{Op: "secret", Key: "TOKEN"}).dispatch(t.Context(), h)
	if !errors.Is(err, sandbox.ErrProtocol) || h.reads != 0 {
		t.Fatalf("raw secret RPC accepted: %v", err)
	}
}

func TestIsolatedQuotaStopsWrites(t *testing.T) {
	h := &probeHost{}
	err := isolatedFixture(t).Run(t.Context(), RunSpec{Source: `export function run(){
	for(let i=0;i<20;i++)orbipin.log("called");
	orbipin.state.set("n",3);
	}`}, h)
	if !errors.Is(err, sandbox.ErrQuota) || h.logs != 16 || h.value != nil {
		t.Fatalf("quota: %v, %+v", err, h)
	}
}

func TestIsolatedNotificationBudget(t *testing.T) {
	h := &probeHost{}
	err := isolatedFixture(t).Run(t.Context(), RunSpec{Source: `export function run(){
		const alert = {key:"one",title:"New",body:"Ready"};
		if (orbipin.notify(alert) !== true) throw Error("not staged");
		orbipin.notify(alert);
	}`}, h)
	if !errors.Is(err, sandbox.ErrQuota) || len(h.notifications) != 1 || h.notifications[0]["key"] != "one" {
		t.Fatalf("notification quota: %v, %+v", err, h)
	}
	for _, c := range []call{{Op: "notify"}, {Op: "notify", Key: "unexpected", Fields: map[string]any{}}, {Op: "notify", Value: 1, Fields: map[string]any{}}} {
		if _, err := c.dispatch(t.Context(), h); !errors.Is(err, sandbox.ErrProtocol) {
			t.Fatal("malformed notification RPC reached host")
		}
	}
}

func TestIsolatedNoLocalFallback(t *testing.T) {
	for _, socket := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		h := &probeHost{}
		engine := NewIsolated(socket)
		err := engine.Run(t.Context(), RunSpec{Source: `export function run(){orbipin.log("no");}`}, h)
		if !errors.Is(err, errUnavailable) || h.logs != 0 || engine.Ready(t.Context()) == nil {
			t.Fatalf("unavailable sandbox executed: %v", err)
		}
	}
}

func TestIsolatedCompilationErrors(t *testing.T) {
	err := isolatedFixture(t).Run(t.Context(), RunSpec{Source: "export function run("}, &probeHost{})
	if err == nil || !strings.Contains(err.Error(), "compile program") {
		t.Fatalf("compile error: %v", err)
	}
}

func TestIsolatedDeadline(t *testing.T) {
	engine := isolatedFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	err := engine.Run(ctx, RunSpec{Source: "export function run(){while(true){}}"}, &probeHost{})
	if err == nil || (!errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "deadline exceeded")) {
		t.Fatalf("timeout: %v", err)
	}
	if os.Getenv("ORBIPIN_TEST_SOCKET") != "" {
		next, done := context.WithTimeout(t.Context(), 2*time.Second)
		defer done()
		if err := engine.Ready(next); err != nil {
			t.Fatalf("expired job blocked next worker: %v", err)
		}
	}
}

func (h *probeHost) Request(fields map[string]any) error { h.value = fields["type"]; return nil }

func TestIsolatedDeviceRequest(t *testing.T) {
	h := &probeHost{}
	err := isolatedFixture(t).Run(t.Context(), RunSpec{Source: `export function run(){orbipin.request({key:"loc",type:"location.get",reason:"Nearby cafés"})}`}, h)
	if err != nil || h.value != "location.get" {
		t.Fatalf("request RPC: %v %+v", err, h)
	}
	for _, c := range []call{{Op: "request"}, {Op: "request", Key: "wrong", Fields: map[string]any{}}} {
		if _, err := c.dispatch(t.Context(), h); !errors.Is(err, sandbox.ErrProtocol) {
			t.Fatal("malformed device RPC accepted")
		}
	}
}

func TestIsolatedSurfaceRenderHasNoAutomationHost(t *testing.T) {
	const source = `function render(c) {
 if (typeof orbipin !== "undefined" || c.fetch || c.system || Object.keys(c.state).length) throw Error("unexpected capability")
 return {version:2,root:{type:"vstack",children:Array.from({length:20},()=>({type:"text",text:c.data.title + c.now + "x".repeat(120)}))}}
}`
	raw, err := isolatedFixture(t).RenderSurface(t.Context(), source, []byte(`{"title":"Title"}`), 12345)
	if err != nil || len(raw) <= 2048 || !strings.Contains(string(raw), "Title12345") {
		t.Fatalf("render output %d bytes: %v", len(raw), err)
	}
	if _, err := isolatedFixture(t).RenderSurface(t.Context(), `function render(){return orbipin.state.get("secret")}`, nil, 0); err == nil {
		t.Fatal("host API available to render")
	}
	if _, err := NewIsolated(filepath.Join(t.TempDir(), "missing")).RenderSurface(t.Context(), source, nil, 0); !errors.Is(err, errUnavailable) {
		t.Fatal("unexpected sandbox fallback", err)
	}
}
