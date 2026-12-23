package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Run only inside a dedicated delegated test service. Launch directly into
// the fresh child group and check cleanup twice, reusing its open descriptors.
func TestDelegatedSlotGroup(t *testing.T) {
	if os.Getenv("ORBIPIN_TEST_SLOT_CGROUPS") != "1" {
		t.Skip("requires a private delegated Linux test unit")
	}
	group, err := newSlotGroup()
	if err != nil {
		t.Fatal(err)
	}
	defer group.close()
	for range 2 {
		cmd := exec.CommandContext(t.Context(), "sleep", "15")
		group.assign(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		pid := cmd.Process.Pid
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
	}
}
