package agentproc

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestOpenRolloutsOnlyWritableFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout-owned.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ro, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if paths := openRollouts(context.Background(), os.Getpid()); !slices.Contains(paths, path) {
		t.Fatalf("open writer missing: %v", paths)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if paths := openRollouts(context.Background(), os.Getpid()); slices.Contains(paths, path) {
		t.Fatalf("read-only handle treated as owner: %v", paths)
	}
}

func TestRolloutWriterProcess(t *testing.T) {
	path := os.Getenv("CARREL_TEST_ROLLOUT_WRITER")
	if path == "" {
		return
	}
	f, err := os.Create(path)
	if err != nil {
		os.Exit(2)
	}
	defer f.Close()
	if err := os.WriteFile(path+".ready", nil, 0600); err != nil {
		os.Exit(3)
	}
	_, _ = os.Stdin.Read(make([]byte, 1))
}

func TestCodexNativeChildRolloutOwnership(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout-child.jsonl")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestRolloutWriterProcess$")
	cmd.Env = append(os.Environ(), "CARREL_TEST_ROLLOUT_WRITER="+path)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}()
	for {
		if _, err := os.Stat(path + ".ready"); err == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(10 * time.Millisecond)
	}
	processes := []Process{{PID: cmd.Process.Pid, Parent: -1, Name: "codex.exe"}}
	if paths := CodexTranscripts(ctx, -1, processes); !slices.Contains(paths, path) {
		t.Fatalf("native child rollout missing: %v", paths)
	}
	processes[0].Name = "tool.exe"
	if paths := CodexTranscripts(ctx, -1, processes); len(paths) != 0 {
		t.Fatalf("walked a tool process: %v", paths)
	}
}

func BenchmarkOpenRollouts(b *testing.B) {
	f, err := os.Create(filepath.Join(b.TempDir(), "rollout-benchmark.jsonl"))
	if err != nil {
		b.Fatal(err)
	}
	defer f.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		openRollouts(context.Background(), os.Getpid())
	}
}
