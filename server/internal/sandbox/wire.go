// Package sandbox implements the bounded transport between the API, the local
// sandbox supervisor and a disposable interpreter. No credentials cross it.
package sandbox

import (
	"encoding/binary"
	"errors"
	"io"
)

type Kind byte

const (
	Ready Kind = iota + 1
	Execute
	Call
	Reply
	Finish
	// WorkerExit is supervisor-to-API only. Relay rejects this frame from
	// the guest. Older APIs reject unknown frames as execution failures.
	WorkerExit
	// Rendered is a terminal, callback-free response to a surface preview.
	Rendered
)

const (
	MaxCalls       = 128
	MaxRenderBytes = 32 << 10
	maxFrame       = 2 << 20
	maxTraffic     = 8 << 20
)

var ErrWorkerExit = errors.New("sandbox worker exited abnormally")
var ErrProtocol = errors.New("invalid sandbox protocol")
var ErrQuota = errors.New("sandbox request limit exceeded")

// Wire is half-duplex. Check length before allocating or decoding a payload.
// Each endpoint enforces its own budget, including the untrusted side's output.
type Wire struct {
	In    io.Reader
	Out   io.Writer
	total int
}

func (w *Wire) charge(n uint32) error {
	if n > maxFrame || w.total+int(n) > maxTraffic {
		return ErrQuota
	}
	w.total += int(n)
	return nil
}

func (w *Wire) Read() (Kind, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(w.In, header[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(header[1:])
	if err := w.charge(n); err != nil {
		return 0, nil, err
	}
	body := make([]byte, n)
	_, err := io.ReadFull(w.In, body)
	return Kind(header[0]), body, err
}

func (w *Wire) Write(kind Kind, body []byte) error {
	if len(body) > maxFrame {
		return ErrQuota
	}
	if err := w.charge(uint32(len(body))); err != nil {
		return err
	}
	var header [5]byte
	header[0] = byte(kind)
	binary.BigEndian.PutUint32(header[1:], uint32(len(body)))
	if _, err := w.Out.Write(header[:]); err != nil || len(body) == 0 {
		return err
	}
	_, err := w.Out.Write(body)
	return err
}

func (w *Wire) ReadReady() error {
	kind, data, err := w.Read()
	if err != nil {
		return err
	}
	if kind != Ready || len(data) != 0 {
		return ErrProtocol
	}
	return nil
}
