package runtime

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/sandbox"
)

func TestIsolatedSupervisorExitFrame(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	go func() {
		w := sandbox.Wire{In: server, Out: server}
		if w.Write(sandbox.Ready, nil) == nil {
			if kind, _, err := w.Read(); err == nil && kind == sandbox.Execute {
				_ = w.Write(sandbox.WorkerExit, nil)
			}
		}
	}()
	i := isolated{dial: func(context.Context) (net.Conn, error) { return client, nil }}
	if err := i.run(ctx, RunSpec{}, nil); !errors.Is(err, sandbox.ErrWorkerExit) {
		t.Fatalf("missing supervisor failure: %v", err)
	}
}
