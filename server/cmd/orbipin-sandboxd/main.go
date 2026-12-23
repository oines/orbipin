// orbipin-sandboxd prewarms one disposable gVisor process per execution slot.
// It has no database, HTTP client, signing keys or application credentials.
// KillMode=control-group in the systemd unit also tears down every descendant.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/orbipin/orbipin/server/internal/sandbox"
)

const runsc = "/usr/local/bin/runsc"

func main() {
	if os.Geteuid() == 0 {
		log.Fatal("must run under the dedicated sandbox account")
	}
	root, err := runtimeDir(os.Getenv("RUNTIME_DIRECTORY"))
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, root); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}

func runtimeDir(dir string) (string, error) {
	if dir == "" {
		return "/run/orbipin-sandbox", nil
	}
	if !filepath.IsAbs(dir) || len(filepath.SplitList(dir)) != 1 || filepath.Clean(dir) == "/" {
		return "", errors.New("RUNTIME_DIRECTORY must be a single absolute directory")
	}
	return filepath.Clean(dir), nil
}

func run(ctx context.Context, root string) error {
	state := filepath.Join(root, "state")
	if err := os.MkdirAll(state, 0700); err != nil {
		return err
	}
	socket := filepath.Join(root, "runner.sock")
	if info, err := os.Lstat(socket); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return errors.New("unexpected file at sandbox socket")
		}
		if err := os.Remove(socket); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer l.Close()
	if err := os.Chmod(socket, 0660); err != nil {
		return err
	}
	s := supervisor{state: state, command: func(ctx context.Context, root string) *exec.Cmd {
		var id [16]byte
		rand.Read(id[:])
		cmd := exec.CommandContext(ctx, runsc, "--root="+root, "--rootless=true", "--ignore-cgroups=true",
			"--network=none", "--platform=systrap", "--directfs=false", "run", "op-"+hex.EncodeToString(id[:]))
		cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/", "GOMAXPROCS=1", "TZ=UTC"}
		return cmd
	}, startup: 5 * time.Second, execution: 10 * time.Second}
	// Older units have no delegated subtree. They must continue to rely
	// on systemd to reap the entire service after an abnormal runsc exit.
	if os.Getenv("ORBIPIN_SLOT_CGROUPS") == "1" {
		s.newGroup = newSlotGroup
	}
	return s.serve(ctx, l)
}

type slotGroup interface {
	assign(*exec.Cmd)
	reset() error
	close() error
}

type supervisor struct {
	state              string
	newGroup           func() (slotGroup, error)
	command            func(context.Context, string) *exec.Cmd
	startup, execution time.Duration
}

func (s supervisor) serve(parent context.Context, l net.Listener) error {
	ctx, abort := context.WithCancelCause(parent)
	defer abort(nil)
	// A single acceptor owns the listener. An idle worker can now be
	// cancelled without closing the sockets of the other execution slots.
	incoming := make(chan net.Conn)
	var slots sync.WaitGroup
	slots.Go(func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				abort(err)
				return
			}
			select {
			case incoming <- conn:
			case <-ctx.Done():
				conn.Close()
				return
			}
		}
	})
	for range sandbox.ExecutionSlots {
		slots.Go(func() {
			if err := s.runSlot(ctx, incoming); err != nil {
				abort(err)
			}
		})
	}
	<-ctx.Done()
	l.Close()
	slots.Wait()
	// NotifyContext uses a signal-specific cause on normal shutdown. Keep
	// that distinct from supervisor faults such as failed worker cleanup.
	if parent.Err() != nil {
		return parent.Err()
	}
	return context.Cause(ctx)
}

func (s supervisor) runSlot(ctx context.Context, incoming <-chan net.Conn) error {
	delay := 100 * time.Millisecond
	for ctx.Err() == nil {
		// A replacement child can be killed on entry into a previously
		// killed cgroup. The slot survives, but each process tree gets a
		// new group, created only after its predecessor has been removed.
		var group slotGroup
		root := s.state
		if s.newGroup != nil {
			var err error
			if group, err = s.newGroup(); err != nil {
				return err
			}
			// A killed runsc can leave sockets, locks and state behind.
			// Isolate its root so cleanup never touches another worker.
			if root, err = os.MkdirTemp(s.state, "runsc-"); err != nil {
				return errors.Join(err, group.close())
			}
		}
		attempt, stop := context.WithCancelCause(ctx)
		cmd := s.command(attempt, root)
		if group != nil {
			group.assign(cmd)
		}
		err := s.serveOne(attempt, stop, cmd, incoming)
		stop(nil)
		if group != nil {
			// Never accept a replacement until the previous process tree
			// has gone, including descendants that kept a pipe open.
			if cleanupErr := errors.Join(group.reset(), group.close()); cleanupErr != nil {
				return cleanupErr
			}
			if cleanupErr := os.RemoveAll(root); cleanupErr != nil {
				return cleanupErr
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		if err == nil {
			delay = 100 * time.Millisecond
			continue
		}
		if group == nil || cmd.Process == nil {
			return err
		}
		log.Printf("restarting isolated sandbox slot: %v", err)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
			delay = min(2*time.Second, 2*delay)
		}
	}
	return nil
}

func (s supervisor) serveOne(ctx context.Context, stopSlot context.CancelCauseFunc, cmd *exec.Cmd, incoming <-chan net.Conn) (result error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer stdin.Close()
	// Own the read end so Wait can detect the death of an idle guest without
	// closing the pipe before Relay has read its final frame.
	stdout, writeEnd, err := os.Pipe()
	if err != nil {
		return err
	}
	defer stdout.Close()
	cmd.Stdout = writeEnd
	err = cmd.Start()
	writeEnd.Close()
	if err != nil {
		return err
	}
	var assigned atomic.Bool
	var exitErr error
	done := make(chan struct{})
	go func() {
		exitErr = cmd.Wait()
		if !assigned.Load() {
			stopSlot(errors.New("prewarmed sandbox worker exited"))
		}
		close(done)
	}()
	defer func() {
		if cause := context.Cause(ctx); cause != nil {
			result = cause
		}
		stopSlot(nil)
		<-done
	}()
	// A surviving descendant could retain a pipe until group cleanup.
	stop := context.AfterFunc(ctx, func() {
		stdin.Close()
		stdout.Close()
	})
	defer stop()
	worker := &sandbox.Wire{In: stdout, Out: stdin}
	timeout := func() { stopSlot(errors.New("worker watchdog timeout")) }
	warm := time.AfterFunc(s.startup, timeout)
	err = worker.ReadReady()
	if !warm.Stop() || err != nil {
		return errors.New("runsc worker failed to start")
	}
	client, spec, err := next(ctx, incoming)
	if err != nil {
		return err
	}
	defer client.Close()
	closeClient := context.AfterFunc(ctx, func() { client.Close() })
	defer closeClient()
	assigned.Store(true)
	deadline := time.AfterFunc(s.execution, timeout)
	defer deadline.Stop()
	wait := func() error {
		stdin.Close()
		<-done
		return exitErr
	}
	err = sandbox.Relay(&sandbox.Wire{In: client, Out: client}, worker, spec, wait)
	if err != nil {
		// Drop host authority on client cancellation. Let the guest write its
		// bounded final error and exit normally, leaving other slots alone.
		stdin.Close()
		_, _ = io.CopyN(io.Discard, stdout, 5+2048)
	}
	if err := wait(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && ctx.Err() == nil {
			_ = (&sandbox.Wire{Out: client}).Write(sandbox.WorkerExit, nil)
		}
		return err
	}
	return nil
}

func next(ctx context.Context, incoming <-chan net.Conn) (net.Conn, []byte, error) {
	for ctx.Err() == nil {
		var conn net.Conn
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case conn = <-incoming:
		}
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		client := &sandbox.Wire{In: conn, Out: conn}
		if conn.SetDeadline(time.Now().Add(2*time.Second)) == nil && client.Write(sandbox.Ready, nil) == nil {
			kind, body, err := client.Read()
			if err == nil && kind == sandbox.Execute && conn.SetDeadline(time.Now().Add(9*time.Second)) == nil && stop() {
				return conn, body, nil
			}
		}
		// A disconnected probe never consumes a prewarmed worker.
		stop()
		conn.Close()
	}
	return nil, nil, ctx.Err()
}
