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
	s := supervisor{command: func(ctx context.Context) *exec.Cmd {
		var id [16]byte
		rand.Read(id[:])
		cmd := exec.CommandContext(ctx, runsc, "--root="+state, "--rootless=true", "--ignore-cgroups=true",
			"--network=none", "--platform=systrap", "--directfs=false", "run", "op-"+hex.EncodeToString(id[:]))
		cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/", "GOMAXPROCS=1", "TZ=UTC"}
		return cmd
	}, startup: 5 * time.Second, execution: 10 * time.Second}
	return s.serve(ctx, l)
}

type supervisor struct {
	command            func(context.Context) *exec.Cmd
	startup, execution time.Duration
}

func (s supervisor) serve(parent context.Context, l net.Listener) error {
	ctx, abort := context.WithCancelCause(parent)
	defer abort(nil)
	var slots sync.WaitGroup
	for range sandbox.ExecutionSlots {
		slots.Go(func() {
			for ctx.Err() == nil {
				if err := s.serveOne(ctx, abort, l); err != nil {
					abort(err)
					return
				}
			}
		})
	}
	<-ctx.Done()
	// Interrupt all pending Accept calls. Existing handshakes and active
	// exchanges own their connections and close them on cancellation.
	l.Close()
	slots.Wait()
	return context.Cause(ctx)
}

func (s supervisor) serveOne(ctx context.Context, abort context.CancelCauseFunc, l net.Listener) error {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := s.command(child)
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
			abort(errors.New("prewarmed sandbox worker exited"))
		}
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()
	// A surviving descendant could retain a pipe until systemd tears down
	// the cgroup. Do not let it delay shutdown of the other slots.
	stop := context.AfterFunc(ctx, func() {
		stdin.Close()
		stdout.Close()
	})
	defer stop()
	worker := &sandbox.Wire{In: stdout, Out: stdin}
	timeout := func() { abort(errors.New("worker watchdog timeout")) }
	warm := time.AfterFunc(s.startup, timeout)
	err = worker.ReadReady()
	if !warm.Stop() || err != nil {
		return errors.New("runsc worker failed to start")
	}
	client, spec, err := next(ctx, l)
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
		// An abnormal runsc exit cannot guarantee its children are gone.
		// Stop the group before accepting further work in this unit.
		return err
	}
	return nil
}

func next(ctx context.Context, l net.Listener) (net.Conn, []byte, error) {
	for ctx.Err() == nil {
		conn, err := l.Accept()
		if err != nil {
			return nil, nil, err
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
