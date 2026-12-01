//go:build darwin || linux

package agentproc

import (
	"bufio"
	"os"
	"os/exec"
	"testing"
)

func TestChildEnvironmentIdentity(t *testing.T) {
	// Two same-named children must retain distinct identities even when their
	// launch order differs from the order of the terminal tabs.
	for _, id := range []string{"terminal-two", "terminal-one"} {
		cmd := exec.Command("/bin/sh", "-c", "echo ready; read reply")
		cmd.Env = append(os.Environ(), "CARREL_TERMINAL_ID="+id)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			stdin.Close()
			t.Fatal(err)
		}
		t.Cleanup(func() { stdin.Close(); _ = cmd.Wait() })
		// Wait until the shell has finished exec/startup before inspecting its
		// environment; the production monitor observes it on a later tick.
		if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "ready\n" {
			t.Fatalf("child startup: %q, %v", line, err)
		}
		if got := EnvironmentValue(cmd.Process.Pid, "CARREL_TERMINAL_ID"); got != id {
			t.Fatalf("child %d identity = %q, want %q", cmd.Process.Pid, got, id)
		}
		if got := EnvironmentValue(cmd.Process.Pid, "CARREL_MISSING_VALUE"); got != "" {
			t.Fatalf("unexpected missing value %q", got)
		}
	}
}
