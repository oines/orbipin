package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/sandbox"
)

// Re-exec only this test in lieu of runsc. Real pipes, process exit and the
// Unix listener all participate. A callback acts as a barrier for each slot.
func TestWorkerFixture(t *testing.T) {
	id := os.Getenv("ORBIPIN_TEST_GUEST")
	if id == "" {
		return
	}
	mode := os.Getenv("ORBIPIN_TEST_MODE")
	if base, first := strings.CutPrefix(mode, "first-"); first {
		mode = ""
		if id == "1" {
			mode = base
		}
	}
	if mode == "hang-at-start" {
		io.Copy(io.Discard, os.Stdin)
		os.Exit(2)
	}
	w := &sandbox.Wire{In: os.Stdin, Out: os.Stdout}
	if w.Write(sandbox.Ready, nil) != nil || mode == "exit-when-warm" {
		os.Exit(2)
	}
	kind, body, err := w.Read()
	if err != nil || kind != sandbox.Execute {
		os.Exit(2)
	}
	switch string(body) {
	case "crash":
		os.Exit(3)
	case "hang":
		io.Copy(io.Discard, os.Stdin)
		os.Exit(2)
	case "error":
		w.Write(sandbox.Finish, []byte("script error"))
	default:
		w.Write(sandbox.Call, []byte(id+"/"+string(body)))
		kind, reply, err := w.Read()
		if kind != sandbox.Reply || err != nil {
			reply = []byte("caller gone")
		}
		w.Write(sandbox.Finish, reply)
	}
	os.Exit(0)
}

type fixture struct {
	addr   net.Addr
	cancel context.CancelFunc
	done   chan struct{}
	err    error
	cmds   []*exec.Cmd
}

func start(t *testing.T, mode string, startup, execution time.Duration) *fixture {
	t.Helper()
	return startWithGroups(t, mode, startup, execution, nil)
}

func startWithGroups(t *testing.T, mode string, startup, execution time.Duration, groups func() (slotGroup, error)) *fixture {
	t.Helper()
	// t.TempDir() can exceed the Unix socket path limit on macOS.
	dir, err := os.MkdirTemp("", "op-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	f := &fixture{addr: l.Addr(), cancel: cancel, done: make(chan struct{})}
	var mu sync.Mutex
	s := supervisor{
		state:    dir,
		newGroup: groups,
		command: func(ctx context.Context, root string) *exec.Cmd {
			mu.Lock()
			defer mu.Unlock()
			if groups != nil {
				// Mimic the runsc files left behind after a forced exit.
				err := os.WriteFile(filepath.Join(root, "container.state"), nil, 0600)
				if err != nil {
					t.Error(err)
				}
			}
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkerFixture$")
			cmd.Env = []string{"GORACE=atexit_sleep_ms=0", "ORBIPIN_TEST_MODE=" + mode,
				fmt.Sprintf("ORBIPIN_TEST_GUEST=%d", len(f.cmds)+1)}
			f.cmds = append(f.cmds, cmd)
			return cmd
		},
		startup: startup, execution: execution,
	}
	go func() {
		f.err = s.serve(ctx, l)
		close(f.done)
	}()
	t.Cleanup(func() {
		cancel()
		f.wait(t)
		if groups != nil && errors.Is(f.err, context.Canceled) {
			if remaining, err := os.ReadDir(dir); err != nil || len(remaining) != 0 {
				t.Errorf("worker state leaked after successful cleanup: %v, %v", remaining, err)
			}
		}
		for _, cmd := range f.cmds {
			if cmd.Process != nil && cmd.ProcessState == nil {
				t.Error("child was not reaped")
			}
		}
	})
	return f
}

func (f *fixture) wait(t *testing.T) error {
	t.Helper()
	select {
	case <-f.done:
		return f.err
	case <-time.After(10 * time.Second):
		t.Fatal("supervisor did not stop")
		return nil
	}
}

type peer struct {
	net.Conn
	*sandbox.Wire
}

func (f *fixture) dial(t *testing.T) peer {
	t.Helper()
	c, err := net.DialTimeout(f.addr.Network(), f.addr.String(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if err := c.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return peer{c, &sandbox.Wire{In: c, Out: c}}
}

func (p peer) send(t *testing.T, k sandbox.Kind, value string) {
	t.Helper()
	if err := p.Wire.Write(k, []byte(value)); err != nil {
		t.Fatal(err)
	}
}

func (p peer) receive(t *testing.T, expected sandbox.Kind) string {
	t.Helper()
	kind, body, err := p.Wire.Read()
	if err != nil || kind != expected {
		t.Fatalf("want frame %d, got %d (%v)", expected, kind, err)
	}
	return string(body)
}

func (p peer) hold(t *testing.T, nonce string) string {
	t.Helper()
	p.receive(t, sandbox.Ready)
	p.send(t, sandbox.Execute, nonce)
	id, value, ok := strings.Cut(p.receive(t, sandbox.Call), "/")
	if !ok || value != nonce {
		t.Fatal("guest received another client's input")
	}
	return id
}

func (p peer) release(t *testing.T, answer string) {
	t.Helper()
	p.send(t, sandbox.Reply, answer)
	if p.receive(t, sandbox.Finish) != answer {
		t.Fatal("client received another guest's response")
	}
}

func TestSlotsPrewarmAndOnlyServeOneExecution(t *testing.T) {
	f := start(t, "", 5*time.Second, 10*time.Second)
	for i := range 2 * sandbox.ExecutionSlots {
		p := f.dial(t)
		p.receive(t, sandbox.Ready)
		if i%2 == 1 {
			p.send(t, sandbox.Reply, "unexpected")
		}
		p.Close()
	}

	var held []peer
	ids := map[string]bool{}
	for i := range sandbox.ExecutionSlots {
		p := f.dial(t)
		id := p.hold(t, fmt.Sprint("task-", i))
		held = append(held, p)
		ids[id] = true
	}
	for i := range sandbox.ExecutionSlots {
		if !ids[fmt.Sprint(i+1)] {
			t.Fatal("a probe consumed a worker or an interpreter was reused")
		}
	}
	queued := f.dial(t)
	if err := queued.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if err := queued.ReadReady(); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("exceeded concurrency limit: %v", err)
	}
	if err := queued.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	held[0].release(t, "first")
	if id := queued.hold(t, "replacement"); ids[id] {
		t.Fatal("replacement received a used interpreter")
	}
	queued.release(t, "new guest")
	for i, p := range held[1:] {
		p.release(t, fmt.Sprint("reply-", i))
	}
	f.cancel()
	if err := f.wait(t); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestScriptErrorAndDisconnectedCallerLeaveOtherSlotsRunning(t *testing.T) {
	f := start(t, "", 5*time.Second, 10*time.Second)
	stillRunning := f.dial(t)
	stillRunning.hold(t, "unrelated")
	failed := f.dial(t)
	failed.receive(t, sandbox.Ready)
	failed.send(t, sandbox.Execute, "error")
	if failed.receive(t, sandbox.Finish) != "script error" {
		t.Fatal("script error not returned")
	}
	disconnected := f.dial(t)
	disconnected.hold(t, "canceled")
	disconnected.Close()
	next := f.dial(t)
	next.hold(t, "next")
	next.release(t, "fresh")
	stillRunning.release(t, "unaffected")
}

func TestWorkerCrashClosesIdleAndInFlightConnections(t *testing.T) {
	f := start(t, "", 5*time.Second, 10*time.Second)
	active := f.dial(t)
	active.hold(t, "active")
	handshake := f.dial(t)
	handshake.receive(t, sandbox.Ready)
	failed := f.dial(t)
	failed.receive(t, sandbox.Ready)
	failed.send(t, sandbox.Execute, "crash")
	if failed.receive(t, sandbox.WorkerExit) != "" {
		t.Fatal("unexpected process details")
	}
	var exit *exec.ExitError
	if err := f.wait(t); !errors.As(err, &exit) {
		t.Fatalf("abnormal child exit was ignored: %v", err)
	}
	for _, p := range []peer{active, handshake} {
		if _, _, err := p.Wire.Read(); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("client left waiting after fatal exit: %v", err)
		}
	}
}

func TestWarmAndExecutionWatchdogsAndIdleExit(t *testing.T) {
	for _, mode := range []string{"hang-at-start", "exit-when-warm", "hang"} {
		t.Run(mode, func(t *testing.T) {
			startup := 5 * time.Second
			if mode == "hang-at-start" {
				startup = 150 * time.Millisecond
			}
			f := start(t, mode, startup, 150*time.Millisecond)
			if mode == "hang" {
				p := f.dial(t)
				p.receive(t, sandbox.Ready)
				p.send(t, sandbox.Execute, mode)
			}
			err := f.wait(t)
			if err == nil || (mode != "exit-when-warm" && !strings.Contains(err.Error(), "watchdog")) {
				t.Fatalf("worker failure did not terminate the supervisor: %v", err)
			}
		})
	}
}

func TestPrivateRuntimeDirectory(t *testing.T) {
	for input, expected := range map[string]string{"": "/run/orbipin-sandbox", "/run/custom/": "/run/custom"} {
		if got, err := runtimeDir(input); err != nil || got != expected {
			t.Fatalf("bad runtime directory: %q, %v", got, err)
		}
	}
	for _, input := range []string{"relative", "/run/first:/run/second", "/run/../", "/"} {
		if _, err := runtimeDir(input); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}
