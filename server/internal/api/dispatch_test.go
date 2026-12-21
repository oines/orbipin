package api

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/runtime"
	"github.com/orbipin/orbipin/server/internal/sandbox"
	"github.com/orbipin/orbipin/server/internal/store"
)

func TestHostedSchedulerRotationAndShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &Hosted{runs: newWorkspaceRuns(), wakeSched: make(chan string, 16)}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		started := make(chan string, 16)
		stopped := make(chan string, 16)
		release := make(chan struct{})
		done := make(chan struct{})
		due := func(context.Context, int64) ([]string, error) {
			return []string{"a", "a", "b", "c", "d", "e"}, nil
		}
		run := func(ctx context.Context, id string, claimed func() context.Context) {
			ctx = claimed()
			started <- id
			select {
			case <-ctx.Done():
				stopped <- id
			case <-release:
			}
		}
		go func() {
			defer close(done)
			h.dispatchSchedules(ctx, due, run)
		}()
		expect := func(ch chan string, want ...string) {
			t.Helper()
			synctest.Wait()
			var got []string
			for len(ch) > 0 {
				got = append(got, <-ch)
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
		expect(started, "a", "b", "c", "d")
		before := h.LastScan()
		for range 8 {
			h.notifySched("a")
		}
		time.Sleep(2 * time.Second)
		expect(started)
		if !h.LastScan().After(before) {
			t.Fatal("full execution pool stalled deadline scans")
		}
		h.runs.cancel("a")
		expect(stopped, "a")
		expect(started, "e") // no second turn until all five got their first
		release <- struct{}{}
		synctest.Wait()
		if len(started) != 1 {
			t.Fatal("free slot was not refilled exactly once")
		}
		<-started
		cancel()
		time.Sleep(9 * time.Second)
		expect(started)
		expect(stopped)
		time.Sleep(time.Second)
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("dispatcher stuck on shutdown")
		}
		if len(stopped) != sandbox.ExecutionSlots || len(h.runs.cancels) != 0 {
			t.Fatalf("shutdown left active work, stopped=%d", len(stopped))
		}
	})
}

func TestHostedSchedulerDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &Hosted{runs: newWorkspaceRuns(), wakeSched: make(chan string, 16)}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan struct{})
		finish := make(chan struct{})
		completed := make(chan string, 4)
		stopped := make(chan string, 4)
		go func() {
			defer close(done)
			h.dispatchSchedules(ctx, func(context.Context, int64) ([]string, error) {
				return []string{"a", "b", "c", "d", "waiting"}, nil
			}, func(_ context.Context, id string, claimed func() context.Context) {
				jobCtx := claimed()
				select {
				case <-jobCtx.Done():
					stopped <- id
				case <-finish:
					completed <- id
				}
			})
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		h.notifySched("late")
		h.runs.cancel("b")
		synctest.Wait()
		if len(stopped) != 1 || <-stopped != "b" {
			t.Fatal("account deletion should cancel only its own job during drain")
		}
		time.Sleep(2 * time.Second)
		close(finish)
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("shutdown waited past the last completed job")
		}
		if len(stopped) != 0 || len(completed) != 3 || len(h.runs.cancels) != 0 {
			t.Fatalf("unexpected drain: stopped=%d, completed=%d", len(stopped), len(completed))
		}
	})
}

func TestHostedSchedulerStopDuringClaim(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &Hosted{runs: newWorkspaceRuns()}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.dispatchSchedules(ctx, func(context.Context, int64) ([]string, error) {
				return []string{"a"}, nil
			}, func(claimCtx context.Context, id string, claimed func() context.Context) {
				<-claimCtx.Done()
			})
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("shutdown granted a grace period before a lease was obtained")
		}
	})
}

func TestHostedSchedulerWakeDuringEmptyClaim(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &Hosted{runs: newWorkspaceRuns(), wakeSched: make(chan string, 16)}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		release := make(chan struct{})
		calls := 0
		go h.dispatchSchedules(ctx, func(context.Context, int64) ([]string, error) {
			return []string{"a"}, nil
		}, func(ctx context.Context, id string, claimed func() context.Context) {
			calls++
			if calls == 1 {
				select {
				case <-release:
				case <-ctx.Done():
				}
			}
		})
		synctest.Wait()
		for range 10 {
			h.notifySched("a")
		}
		synctest.Wait()
		if calls != 1 {
			t.Fatal("concurrent claims in one workspace")
		}
		close(release)
		synctest.Wait()
		if calls != 2 {
			t.Fatalf("expected one coalesced follow-up claim, got %d total", calls)
		}
	})
}

// Use the real PostgreSQL leases and isolated runtime protocol. Holding each
// socket before Finish makes the overlap observable without sleeping in JS.
func TestHostedSchedulerProgramLeases(t *testing.T) {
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
	sub := store.NewID("parallel")
	st, err := pg.AppleWorkspace(ctx, sub)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.DeleteAccount(context.Background(), st.WorkspaceID(), sub)
	enqueue := func(pid string) string {
		t.Helper()
		id, _, err := st.EnqueueJob(store.EnqueueJobData{
			ProgramID: pid, Kind: "manual", IdempotencyKey: store.NewID("run"), RunAtMs: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	var jobs []string
	var sameProgram string
	for _, name := range []string{"first", "second", "third", "fourth", "fifth"} {
		p, err := st.CreateProgram(store.CreateProgramData{Name: name, Enabled: true, Source: "export function run() {}"})
		if err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, enqueue(p.ID))
		if len(jobs) == 1 {
			sameProgram = enqueue(p.ID)
		}
	}
	// Short path for Unix sockets on macOS.
	dir, err := os.MkdirTemp("", "op")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "runner.sock")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	push, _ := apns.New(apns.Config{})
	h := NewHosted(pg, stubApple{}, nil, push, runtime.NewIsolated(socket), "")
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.dispatchSchedules(ctx, func(context.Context, int64) ([]string, error) {
			return []string{st.WorkspaceID()}, nil
		}, h.runScheduledJob)
	}()
	defer func() { cancel(); <-done }()
	peers := map[string]*sandbox.Wire{}
	accept := func() string {
		t.Helper()
		until := time.Now().Add(3 * time.Second)
		l.SetDeadline(until)
		conn, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		conn.SetReadDeadline(until)
		wire := &sandbox.Wire{In: conn, Out: conn}
		if err := wire.Write(sandbox.Ready, nil); err != nil {
			t.Fatal(err)
		}
		kind, payload, err := wire.Read()
		var spec runtime.RunSpec
		if err != nil || kind != sandbox.Execute || json.Unmarshal(payload, &spec) != nil {
			t.Fatalf("invalid worker request: %v", err)
		}
		id, _ := spec.Input["jobId"].(string)
		if id == "" || peers[id] != nil {
			t.Fatalf("missing or duplicate job %q", id)
		}
		peers[id] = wire
		return id
	}
	for range 4 {
		if id := accept(); !slices.Contains(jobs[:4], id) {
			t.Fatalf("wrong job in first four %s", id)
		}
	}
	pending := func(id string) {
		t.Helper()
		j, err := st.GetJob(id)
		if err != nil || j == nil || j.Status != "pending" || j.Attempts != 0 || j.LeaseUntilMs != nil {
			t.Fatalf("waiting job was prematurely claimed: %+v %v", j, err)
		}
	}
	pending(jobs[4])
	pending(sameProgram)
	finish := func(id string) {
		t.Helper()
		if err := peers[id].Write(sandbox.Finish, nil); err != nil {
			t.Fatal(err)
		}
	}
	finish(jobs[1])
	if accept() != jobs[4] {
		t.Fatal("fifth independent program did not take the free slot")
	}
	pending(sameProgram)
	finish(jobs[0])
	if accept() != sameProgram {
		t.Fatal("waiting invocation did not resume after program lease released")
	}
	for _, id := range append(jobs[2:], sameProgram) {
		finish(id)
	}
	for range 6 {
		select {
		case <-h.wakeDeliver:
		case <-time.After(3 * time.Second):
			t.Fatal("job did not settle")
		}
	}
	for id := range peers {
		j, err := st.GetJob(id)
		if err != nil || j == nil || j.Status != "done" || j.Attempts != 1 {
			t.Fatalf("wrong terminal status: %+v %v", j, err)
		}
	}
}
