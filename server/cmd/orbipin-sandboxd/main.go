// orbipin-sandboxd is a local, single-slot supervisor. It has no database,
// HTTP client, signing keys or application credentials. It must run in
// orbipin-sandbox.service so the watchdog also tears down every descendant.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/orbipin/orbipin/server/internal/sandbox"
)

const (
	socket = "/run/orbipin-sandbox/runner.sock"
	state  = "/run/orbipin-sandbox/state"
	runsc  = "/usr/local/bin/runsc"
)

func main() {
	if os.Geteuid() == 0 {
		log.Fatal("must run under the dedicated sandbox account")
	}
	if err := os.MkdirAll(state, 0700); err != nil {
		log.Fatal(err)
	}
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatal(err)
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.Chmod(socket, 0660); err != nil {
		log.Fatal(err)
	}
	// Exit on isolation or process failures: KillMode=control-group reaps
	// the entire runsc tree before systemd can start another interpreter.
	for {
		if err := serveOne(l); err != nil {
			log.Fatal(err)
		}
	}
}

func serveOne(l net.Listener) error {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	cmd := exec.Command(runsc, "--root="+state, "--rootless=true", "--ignore-cgroups=true",
		"--network=none", "--platform=systrap", "--directfs=false", "run", "op-"+hex.EncodeToString(id[:]))
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/", "GOMAXPROCS=1", "TZ=UTC"}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	worker := &sandbox.Wire{In: stdout, Out: stdin}
	timer := time.AfterFunc(5*time.Second, func() { log.Fatal("worker watchdog timeout") })
	defer timer.Stop()
	if err := worker.ReadReady(); err != nil {
		return errors.New("runsc worker failed to start")
	}
	timer.Stop()
	// A probe or a requester that timed out while queued does not use up
	// the empty worker. No script or tenant context has reached it yet.
	client, spec, err := next(l)
	if err != nil {
		return err
	}
	defer client.Close()
	timer.Reset(10 * time.Second)
	wait := sync.OnceValue(func() error {
		stdin.Close()
		return cmd.Wait()
	})
	err = sandbox.Relay(&sandbox.Wire{In: client, Out: client}, worker, spec, wait)
	if err != nil {
		// The caller may cancel a job or reject a callback. Remove all
		// host authority, but drain the final error frame so that the guest
		// can exit normally without a broken pipe restarting the supervisor.
		stdin.Close()
		_, _ = io.CopyN(io.Discard, stdout, 5+2048)
	}
	if err := wait(); err != nil {
		// Never send command output or process details to the caller.
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			_ = (&sandbox.Wire{Out: client}).Write(sandbox.WorkerExit, nil)
		}
		return err
	}
	return nil
}

func next(l net.Listener) (net.Conn, []byte, error) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return nil, nil, err
		}
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		client := &sandbox.Wire{In: conn, Out: conn}
		if err := client.Write(sandbox.Ready, nil); err == nil {
			kind, body, err := client.Read()
			if err == nil && kind == sandbox.Execute {
				conn.SetDeadline(time.Now().Add(9 * time.Second))
				return conn, body, nil
			}
		}
		conn.Close()
	}
}
