package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/sandbox"
)

type testGroup struct {
	clean func() error
}

func (*testGroup) assign(*exec.Cmd) {}
func (g *testGroup) reset() error   { return g.clean() }
func (*testGroup) close()           {}

func TestCrashReplacesOnlyTheCleanedSlot(t *testing.T) {
	cleaning := make(chan struct{})
	allow := make(chan struct{})
	var once sync.Once
	f := startWithGroups(t, "", 5*time.Second, 10*time.Second, func() (slotGroup, error) {
		return &testGroup{clean: func() error {
			once.Do(func() { close(cleaning); <-allow })
			return nil
		}}, nil
	})
	unblock := sync.OnceFunc(func() { close(allow) })
	defer unblock()
	var peers []peer
	for i := 0; i < sandbox.ExecutionSlots-1; i++ {
		p := f.dial(t)
		p.hold(t, fmt.Sprintf("active-%d", i))
		peers = append(peers, p)
	}
	failed := f.dial(t)
	failed.receive(t, sandbox.Ready)
	failed.send(t, sandbox.Execute, "crash")
	failed.receive(t, sandbox.WorkerExit)
	select {
	case <-cleaning:
	case <-time.After(3 * time.Second):
		t.Fatal("missing slot cleanup")
	}
	next := f.dial(t)
	if err := next.SetReadDeadline(time.Now().Add(200 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if err := next.ReadReady(); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("replacement ran before group cleanup", err)
	}
	unblock()
	if err := next.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if id := next.hold(t, "replacement"); id != fmt.Sprint(sandbox.ExecutionSlots+1) {
		t.Fatal("unexpected worker", id)
	}
	next.release(t, "fresh")
	for _, p := range peers {
		p.release(t, "survived")
	}
}

func TestIsolatedWarmAndExecutionFaultsRecover(t *testing.T) {
	for _, mode := range []string{"first-hang-at-start", "first-exit-when-warm", "hang"} {
		t.Run(mode, func(t *testing.T) {
			reaped := make(chan struct{}, 1)
			startup, execution := 5*time.Second, 10*time.Second
			if mode == "first-hang-at-start" {
				startup = 300 * time.Millisecond
			}
			if mode == "hang" {
				execution = 500 * time.Millisecond
			}
			f := startWithGroups(t, mode, startup, execution, func() (slotGroup, error) {
				return &testGroup{clean: func() error {
					select {
					case reaped <- struct{}{}:
					default:
					}
					return nil
				}}, nil
			})
			if mode == "hang" {
				p := f.dial(t)
				p.receive(t, sandbox.Ready)
				p.send(t, sandbox.Execute, "hang")
			}
			select {
			case <-reaped:
			case <-time.After(5 * time.Second):
				t.Fatal("slot was never cleaned")
			}
			var peers []peer
			for range sandbox.ExecutionSlots {
				p := f.dial(t)
				p.hold(t, "after failure")
				peers = append(peers, p)
			}
			for _, p := range peers {
				p.release(t, "ok")
			}
		})
	}
}

func TestUnconfirmedGroupCleanupStopsService(t *testing.T) {
	fault := errors.New("could not confirm cleanup")
	f := startWithGroups(t, "", 5*time.Second, 10*time.Second, func() (slotGroup, error) {
		return &testGroup{clean: func() error { return fault }}, nil
	})
	peer := f.dial(t)
	peer.receive(t, sandbox.Ready)
	peer.send(t, sandbox.Execute, "crash")
	peer.receive(t, sandbox.WorkerExit)
	if err := f.wait(t); !errors.Is(err, fault) {
		t.Fatal("unsafe slot reuse", err)
	}
}

func TestCgroupPopulation(t *testing.T) {
	for _, tc := range []struct {
		events       string
		empty, valid bool
	}{
		{"populated 0\nfrozen 0\n", true, true},
		{"frozen 0\npopulated 1\n", false, true},
		{"populated 01\n", false, false},
		{"frozen 0\n", false, false},
	} {
		if empty, err := groupEmpty(tc.events); empty != tc.empty || (err == nil) != tc.valid {
			t.Errorf("events=%q empty=%v err=%v", tc.events, empty, err)
		}
	}
}
