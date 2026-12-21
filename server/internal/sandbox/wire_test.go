package sandbox

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func TestWireRejectsOversizeBeforeBodyAndBoundsTotal(t *testing.T) {
	w := Wire{In: bytes.NewReader([]byte{byte(Call), 0xff, 0xff, 0xff, 0xff}), Out: io.Discard}
	if _, _, err := w.Read(); !errors.Is(err, ErrQuota) {
		t.Fatalf("oversized header: %v", err)
	}
	for range maxTraffic / maxFrame {
		if err := w.Write(Reply, make([]byte, maxFrame)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Write(Reply, []byte("x")); !errors.Is(err, ErrQuota) {
		t.Fatalf("unbounded traffic: %v", err)
	}
}

func frame(t *testing.T, kind Kind) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	if err := (&Wire{Out: &b}).Write(kind, nil); err != nil {
		t.Fatal(err)
	}
	return &b
}

func TestRelayCannotAcknowledgeBeforeExit(t *testing.T) {
	failed := errors.New("process failed")
	var out bytes.Buffer
	client := Wire{Out: &out}
	worker := Wire{In: frame(t, Finish), Out: io.Discard}
	err := Relay(&client, &worker, nil, func() error { return failed })
	if !errors.Is(err, failed) || out.Len() != 0 {
		t.Fatalf("failure was accepted: %v, %d bytes", err, out.Len())
	}
}

func TestRelayRejectsUnexpectedFrames(t *testing.T) {
	client := Wire{Out: io.Discard, In: frame(t, Execute)}
	for _, kind := range []Kind{Ready, Execute, Reply, Call, WorkerExit} {
		worker := Wire{In: frame(t, kind), Out: io.Discard}
		if err := Relay(&client, &worker, nil, nil); !errors.Is(err, ErrProtocol) {
			t.Fatalf("accepted invalid exchange: %v", err)
		}
	}
}
