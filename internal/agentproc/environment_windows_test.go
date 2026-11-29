package agentproc

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestChildEnvironmentIdentity(t *testing.T) {
	for _, system := range []string{"System32", "SysWOW64"} {
		t.Run(system, func(t *testing.T) {
			path := filepath.Join(os.Getenv("SystemRoot"), system, "cmd.exe")
			if _, err := os.Stat(path); err != nil {
				t.Skip("architecture unavailable")
			}
			cmd := exec.Command(path, "/d", "/c", "set /p CARREL_WAIT=")
			cmd.Env = append(os.Environ(), "CARREL_TEST_IDENTITY=会话-123")
			input, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = cmd.Start(); err != nil {
				input.Close()
				t.Fatal(err)
			}
			defer func() { input.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() }()
			var got string
			for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
				got = EnvironmentValue(cmd.Process.Pid, "carrel_test_identity")
				if got != "" {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if got != "会话-123" {
				t.Fatalf("identity unavailable: %q", got)
			}
			if EnvironmentValue(cmd.Process.Pid, "CARREL_MISSING_IDENTITY") != "" {
				t.Fatal("missing identity was fabricated")
			}
		})
	}
	if EnvironmentValue(0, "CARREL_TEST_IDENTITY") != "" {
		t.Fatal("invalid process returned identity")
	}
}
