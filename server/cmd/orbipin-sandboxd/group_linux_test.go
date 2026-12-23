package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Run only inside a dedicated delegated test service. Launch directly into
// a fresh child group and check cleanup on two consecutive slot occupants.
func TestDelegatedSlotGroup(t *testing.T) {
	if os.Getenv("ORBIPIN_TEST_SLOT_CGROUPS") != "1" {
		t.Skip("requires a private delegated Linux test unit")
	}
	for i := range 2 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			group, err := newSlotGroup()
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := group.close(); err != nil {
					t.Error(err)
				}
			}()
			cmd := exec.CommandContext(t.Context(), "sleep", "15")
			group.assign(cmd)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			pid := cmd.Process.Pid
			// A PID at clone time alone does not imply a live replacement.
			time.Sleep(50 * time.Millisecond)
			placement, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
			if err != nil || !strings.Contains(string(placement), "/"+filepath.Base(group.(*linuxSlot).dir.Name())+"\n") {
				cmd.Process.Kill()
				cmd.Wait()
				t.Fatalf("test process not placed in slot: %q, %v", placement, err)
			}
			if err := group.reset(); err != nil {
				cmd.Process.Kill()
				cmd.Wait()
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil || cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatalf("slot process was not terminated: %v", err)
			}
		})
	}
}
