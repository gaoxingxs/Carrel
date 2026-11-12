//go:build windows

package procjob

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// TestChildrenEndWithTheProcess runs a helper that joins a job and starts
// two programs, one detached, then exits without ending them.
func TestChildrenEndWithTheProcess(t *testing.T) {
	if os.Getenv("PROCJOB_HELPER") != "" {
		Contain()
		kept := exec.Command("ping", "-n", "30", "127.0.0.1")
		detached := exec.Command("ping", "-n", "30", "127.0.0.1")
		Detach(detached)
		if kept.Start() != nil || detached.Start() != nil {
			os.Exit(2)
		}
		fmt.Println(kept.Process.Pid, detached.Process.Pid)
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run", "^TestChildrenEndWithTheProcess$")
	cmd.Env = append(os.Environ(), "PROCJOB_HELPER=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err, string(out))
	}
	var kept, detached int
	if _, err = fmt.Sscan(string(out), &kept, &detached); err != nil {
		t.Fatalf("helper said %q", out)
	}
	time.Sleep(500 * time.Millisecond)
	if alive(kept) {
		t.Error("a program the process started outlived it")
	}
	if !alive(detached) {
		t.Error("a detached program ended with the process")
	}
	if p, err := os.FindProcess(detached); err == nil {
		_ = p.Kill()
	}
}

func alive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, _ := windows.WaitForSingleObject(h, 0)
	return ev == uint32(windows.WAIT_TIMEOUT)
}
