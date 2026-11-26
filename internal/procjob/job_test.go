//go:build windows

package procjob

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// TestChildrenEndWithTheProcess runs a helper that joins a job and starts
// two programs, one detached, then exits without ending them.
func TestChildrenEndWithTheProcess(t *testing.T) {
	if os.Getenv("PROCJOB_HELPER") != "" {
		if os.Getenv("PROCJOB_RESTRICTED") == "1" {
			outer, err := windows.CreateJobObject(nil, nil)
			if err != nil {
				os.Exit(3)
			}
			// Match a CI/launcher job which permits neither breakaway flag.
			var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
			if _, err := windows.SetInformationJobObject(outer, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
				os.Exit(4)
			}
			if windows.AssignProcessToJobObject(outer, windows.CurrentProcess()) != nil {
				os.Exit(5)
			}
		}
		Contain()
		if job == 0 {
			os.Exit(6)
		}
		kept := exec.Command("ping", "-n", "30", "127.0.0.1")
		detached := exec.Command("ping", "-n", "30", "127.0.0.1")
		Detach(detached)
		if kept.Start() != nil || detached.Start() != nil {
			os.Exit(2)
		}
		fmt.Println(kept.Process.Pid, detached.Process.Pid)
		os.Exit(0)
	}
	for _, outer := range []string{"0", "1"} {
		t.Run("restricted="+outer, func(t *testing.T) { testContainedChildren(t, outer) })
	}
}

func testContainedChildren(t *testing.T, outer string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run", "^TestChildrenEndWithTheProcess$")
	cmd.Env = append(os.Environ(), "PROCJOB_HELPER=1", "PROCJOB_RESTRICTED="+outer)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err, string(out))
	}
	var kept, detached int
	if _, err = fmt.Sscan(string(out), &kept, &detached); err != nil {
		t.Fatalf("helper said %q", out)
	}
	t.Cleanup(func() {
		for _, pid := range []int{kept, detached} {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
		}
	})
	deadline := time.Now().Add(5 * time.Second)
	for alive(kept) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if alive(kept) {
		t.Error("a program the process started outlived it")
	}
	if !alive(detached) {
		t.Error("a detached program ended with the process")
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
