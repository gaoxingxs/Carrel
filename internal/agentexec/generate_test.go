package agentexec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The test executable acts as the CLI. No test calls an actual model.
func TestMain(m *testing.M) {
	if os.Getenv("CARREL_AGENTEXEC_HELPER") == "1" {
		helper()
		return
	}
	os.Exit(m.Run())
}

func helper() {
	args := os.Args[1:]
	if slices.Contains(args, "--help") {
		for _, name := range Names {
			_, required, _ := arguments(name, nil, "")
			fmt.Println(strings.Join(required, " "))
		}
		return
	}
	if slices.Contains(args, "mcp") {
		fmt.Print(`[{"name":"server.with-dots","enabled":true}]`)
		return
	}
	if slices.Contains(args, "--child") {
		_ = os.WriteFile(os.Getenv("CARREL_AGENTEXEC_STARTED"), []byte("started"), 0600)
		time.Sleep(time.Second)
		_ = os.WriteFile(os.Getenv("CARREL_AGENTEXEC_FINISHED"), []byte("finished"), 0600)
		return
	}
	if slices.Contains(args, "--spawn") {
		child := exec.Command(os.Args[0], "--child")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			panic(err)
		}
		time.Sleep(30 * time.Second)
		return
	}
	input, _ := io.ReadAll(os.Stdin)
	record := struct {
		Args       []string
		Input, Cwd string
	}{Args: args, Input: string(input)}
	record.Cwd, _ = os.Getwd()
	b, _ := json.Marshal(record)
	_ = os.WriteFile(os.Getenv("CARREL_AGENTEXEC_RECORD"), b, 0600)
	if os.Getenv("CARREL_AGENTEXEC_FAIL") == "1" {
		fmt.Fprint(os.Stderr, "fixture authentication failed")
		os.Exit(1)
	}
	if os.Getenv("CARREL_AGENTEXEC_BAD_RESULT") == "1" {
		fmt.Print(`{"is_error":true,"result":"fixture rejected"}`)
		return
	}
	message := "feat: 生成提交信息\n\nKeep 'quotes', `ticks` and $(literal)."
	if i := slices.Index(args, "--output-last-message"); i >= 0 {
		_ = os.WriteFile(args[i+1], []byte(message), 0600)
		fmt.Print("progress excluded")
		return
	}
	if slices.Contains(args, "--output-format") {
		b, _ := json.Marshal(map[string]any{"result": message, "is_error": false, "subtype": "success"})
		fmt.Print(string(b))
		return
	}
	fmt.Print(message)
}

func TestGenerateCLIAdapters(t *testing.T) {
	exe, _ := os.Executable()
	t.Setenv("CARREL_AGENTEXEC_HELPER", "1")
	recordFile := filepath.Join(t.TempDir(), "record.json")
	t.Setenv("CARREL_AGENTEXEC_RECORD", recordFile)
	prompt := "暂存 diff\n'quote' `tick` $(never execute) & >\n"
	for _, name := range Names {
		t.Run(name, func(t *testing.T) {
			out, err := Generate(context.Background(), name, []string{exe, "--model", "test-model", "--dangerously-skip-permissions", "--resume", "unrelated"}, prompt)
			if err != nil || !strings.HasPrefix(out, "feat: 生成提交信息\n\n") || strings.Contains(out, "progress") {
				t.Fatalf("%q %v", out, err)
			}
			b, err := os.ReadFile(recordFile)
			if err != nil {
				t.Fatal(err)
			}
			var record struct {
				Args       []string
				Input, Cwd string
			}
			if err := json.Unmarshal(b, &record); err != nil {
				t.Fatal(err)
			}
			if record.Input != prompt || slices.Contains(record.Args, "--resume") || slices.Contains(record.Args, "--dangerously-skip-permissions") || !slices.Contains(record.Args, "test-model") {
				t.Fatal(record)
			}
			if !strings.Contains(filepath.Base(record.Cwd), "carrel-commit-") {
				t.Fatal("not isolated", record.Cwd)
			}
			if _, err := os.Stat(record.Cwd); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("temporary directory retained", err)
			}
			if name == "Claude Code" || name == "CodeBuddy Code" {
				i := slices.Index(record.Args, "--tools")
				if i < 0 || record.Args[i+1] != "" {
					t.Fatal("empty tools argument lost", record.Args)
				}
			}
			if name == "Codex" && !slices.Contains(record.Args, `mcp_servers={"server.with-dots"={enabled=false,required=false}}`) {
				t.Fatal("MCP not disabled", record.Args)
			}
		})
	}
	t.Setenv("CARREL_AGENTEXEC_FAIL", "1")
	if _, err := Generate(context.Background(), "Pi", []string{exe}, prompt); err == nil || !strings.Contains(err.Error(), "fixture authentication failed") {
		t.Fatal(err)
	}
	t.Setenv("CARREL_AGENTEXEC_FAIL", "0")
	t.Setenv("CARREL_AGENTEXEC_BAD_RESULT", "1")
	if _, err := Generate(context.Background(), "Claude Code", []string{exe}, prompt); err == nil || !strings.Contains(err.Error(), "fixture rejected") {
		t.Fatal(err)
	}
}

func TestCancellationEndsDescendants(t *testing.T) {
	t.Setenv("CARREL_AGENTEXEC_HELPER", "1")
	dir := t.TempDir()
	started, finished := filepath.Join(dir, "started"), filepath.Join(dir, "finished")
	t.Setenv("CARREL_AGENTEXEC_STARTED", started)
	t.Setenv("CARREL_AGENTEXEC_FINISHED", finished)
	exe, _ := os.Executable()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := run(ctx, dir, []string{exe}, []string{"--spawn"}, ""); done <- err }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("child not started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not finish")
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := os.Stat(finished); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("descendant survived cancellation", err)
	}
}

func TestMessageValidation(t *testing.T) {
	for _, bad := range []string{"", " \n", "bad\x1b[32m", strings.Repeat("x", messageLimit+1)} {
		if _, err := cleanMessage(bad); err == nil {
			t.Fatalf("accepted %q", bad[:min(20, len(bad))])
		}
	}
	if got, err := cleanMessage("```text\r\nfix: correct output\r\n```"); err != nil || got != "fix: correct output" {
		t.Fatal(got, err)
	}
	if _, err := codexMCPOverrides("not json"); err == nil {
		t.Fatal("invalid MCP config accepted")
	}
}

func TestOutputCopyIsBounded(t *testing.T) {
	// os/exec copies from an os.File, which exercises ReaderFrom fast paths.
	f, err := os.CreateTemp(t.TempDir(), "output-")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Repeat("x", 2<<20)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	b := cappedBuffer{limit: 1024}
	if n, err := io.Copy(&b, f); err != nil || n != 2<<20 || b.Len() != 1024 || !b.truncated {
		t.Fatal(n, err, b.Len(), b.truncated)
	}
}

func TestNPMEntrypointPreservesNativeArguments(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "node_modules", "@anthropic-ai", "claude-code", "bin", "claude.exe")
	if err := os.MkdirAll(filepath.Dir(entry), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry, nil, 0600); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(dir, "claude.cmd")
	if err := os.WriteFile(shim, []byte(`"%dp0%\node_modules\@anthropic-ai\claude-code\bin\claude.exe" %*`), 0600); err != nil {
		t.Fatal(err)
	}
	argv, err := npmCommand("Claude Code", shim)
	if err != nil || len(argv) != 1 || argv[0] != entry {
		t.Fatal(argv, err)
	}
	if _, err := npmCommand("Pi", shim); err == nil {
		t.Fatal("unrecognized wrapper accepted")
	}
}
