package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// The service's existing aggregate limits still apply. Only this unit's
// delegated subtree is used. Never accept a target cgroup path from a caller.
type linuxSlot struct {
	dir, events, kill *os.File
}

func newSlotGroup() (slotGroup, error) {
	raw, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return nil, err
	}
	var parent string
	for line := range strings.SplitSeq(string(raw), "\n") {
		if name, ok := strings.CutPrefix(line, "0::"); ok && filepath.IsAbs(name) && name != "/" && filepath.Clean(name) == name {
			parent = filepath.Join("/sys/fs/cgroup", name)
			break
		}
	}
	if parent == "" {
		return nil, errors.New("expected delegated cgroup v2 service")
	}
	path, err := os.MkdirTemp(parent, "orbipin-slot-")
	if err != nil {
		return nil, err
	}
	g := &linuxSlot{}
	// Pin all three files before starting any guest. Nothing is looked up
	// by a recycled PID, and the descriptors are close-on-exec.
	if g.dir, err = os.Open(path); err != nil {
		os.Remove(path)
		return nil, err
	}
	if g.events, err = os.Open(filepath.Join(path, "cgroup.events")); err != nil {
		g.close()
		return nil, err
	}
	if g.kill, err = os.OpenFile(filepath.Join(path, "cgroup.kill"), os.O_WRONLY, 0); err != nil {
		g.close()
		return nil, err
	}
	return g, nil
}

func (g *linuxSlot) assign(cmd *exec.Cmd) {
	// CLONE_INTO_CGROUP places the worker in its own group at creation,
	// before runsc can fork any helpers.
	cmd.SysProcAttr = &syscall.SysProcAttr{UseCgroupFD: true, CgroupFD: int(g.dir.Fd())}
}

func (g *linuxSlot) reset() error {
	deadline := time.Now().Add(time.Second)
	for first := true; ; first = false {
		if _, err := g.events.Seek(0, io.SeekStart); err != nil {
			return err
		}
		b, err := io.ReadAll(g.events)
		if err != nil {
			return err
		}
		if empty, err := groupEmpty(string(b)); err != nil || empty {
			return err
		}
		if first {
			if _, err := g.kill.Seek(0, io.SeekStart); err != nil {
				return err
			}
			if _, err := g.kill.WriteString("1"); err != nil {
				return err
			}
		}
		if time.Now().After(deadline) {
			return errors.New("sandbox slot still populated after cleanup")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (g *linuxSlot) close() error {
	if g.kill != nil {
		g.kill.Close()
	}
	if g.events != nil {
		g.events.Close()
	}
	g.dir.Close()
	return os.Remove(g.dir.Name())
}
