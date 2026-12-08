package desktop

import (
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// TestScreenshotBoardFilesSettings draws the Agents board, the file panel
// and the agents' commands in Settings, in English, for reviewing them:
// CARREL_SHOTS is the folder the pictures go to.
func TestScreenshotBoardFilesSettings(t *testing.T) {
	ui.TakeTurn(t)
	dir := os.Getenv("CARREL_SHOTS")
	if dir == "" {
		t.Skip()
	}
	i18n.Set("")
	t.Cleanup(func() { i18n.Set("zh"); usePalette(true) })
	for _, theme := range []string{"dark", "light"} {
		a := testApp(t)
		a.alertFn = func(string, string, string) {}
		a.state.Theme = theme
		root := t.TempDir()
		for _, f := range []string{"README.md", "go.mod", "go.sum", "main.go", "Dockerfile", ".gitignore", "LICENSE", "logo.png", "notes.txt",
			"package.json", "app.tsx", "style.css", "build.ps1", "schema.sql", "config.yaml", "dist.zip", "AGENTS.md"} {
			_ = os.WriteFile(filepath.Join(root, f), []byte("x\n"), 0644)
		}
		_ = os.MkdirAll(filepath.Join(root, "internal", "desktop"), 0755)
		_ = os.MkdirAll(filepath.Join(root, ".github"), 0755)
		// A repository with more changes than the panel shows at once.
		git := func(args ...string) {
			cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.autocrlf=false"}, args...)...)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
		for i := range 30 {
			_ = os.WriteFile(filepath.Join(root, "internal", "desktop", fmt.Sprintf("part%02d.go", i)), []byte("package desktop\n"), 0644)
		}
		git("init", "-q")
		git("add", ".")
		git("commit", "-qm", "start")
		for i := range 30 {
			_ = os.WriteFile(filepath.Join(root, "internal", "desktop", fmt.Sprintf("part%02d.go", i)), []byte("package desktop\n\n// changed\n"), 0644)
		}
		p := workspace.Project{ID: workspace.ID(), Name: "carrel", Root: root}
		q := workspace.Project{ID: workspace.ID(), Name: "herdr-app", Root: t.TempDir()}
		a.state.Projects = []workspace.Project{p, q}
		a.selectProject(p.ID)
		a.expanded[treeKey(root, "internal")] = true
		var terms []*terminal.Terminal
		add := func(pr workspace.Project, agent, name string, age time.Duration) string {
			term, err := terminal.New(terminal.Options{Conn: &historyConn{done: make(chan struct{})}, NoBlink: true})
			if err != nil {
				t.Fatal(err)
			}
			terms = append(terms, term)
			id := workspace.ID()
			a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: pr.ID, Agent: agent, Name: name})
			a.live[id] = &liveSession{Running: true, Created: time.Now().Add(-age), Term: term}
			return id
		}
		w1 := add(q, "Claude Code", "Fix the sign-in redirect", 40*time.Minute)
		w2 := add(p, "Codex", "Snapshot tests for Git", 12*time.Minute)
		k1 := add(p, "Antigravity CLI", "Port the settings page", 30*time.Minute)
		k2 := add(q, "Claude Code", "Refactor session restore", 5*time.Minute)
		d1 := add(p, "Pi", "Release notes", 2*time.Hour)
		add(p, "CodeBuddy Code", "Translate the docs", 25*time.Minute)
		t.Cleanup(func() {
			clear(a.live)
			for _, term := range terms {
				_ = term.Close()
			}
		})
		a.setStatus(w1, a.live[w1], agentStatus{State: "blocked", Kind: "permission", Msg: "Allow writing src/auth/redirect.ts?"})
		a.setStatus(w2, a.live[w2], agentStatus{State: "blocked", Kind: "question"})
		a.setStatus(k1, a.live[k1], agentStatus{State: "working"})
		a.setStatus(k2, a.live[k2], agentStatus{State: "working"})
		a.setStatus(d1, a.live[d1], agentStatus{State: "done"})
		a.live[k2].title = "✳ Reading internal/desktop/sessions.go"
		tt := newTester(t, a.view, 1440, 900)
		waitFor(t, tt, func() bool { return len(a.fileRows) > 10 })
		a.fileSel = treeKey(root, "main.go")
		a.showOverview()
		publishFrame(tt)
		tt.Advance(time.Second)
		shot(t, tt, filepath.Join(dir, "board-"+theme+".png"))

		a.panel = panelChanges
		publishFrame(tt)
		waitFor(t, tt, func() bool { return len(a.git.Changes) >= 30 })
		a.overview = false
		a.panel = panelChanges
		publishFrame(tt)
		tt.Advance(time.Second)
		if r, ok := tt.Find("part05.go"); ok {
			tt.MoveTo(ui.Point{X: r.X, Y: r.Y}) // the bars show under the pointer
			tt.Wheel(ui.Point{X: r.X, Y: r.Y}, 0, -40, true, 0)
		}
		publishFrame(tt)
		tt.Advance(300 * time.Millisecond)
		shot(t, tt, filepath.Join(dir, "changes-"+theme+".png"))

		a.panel = panelFiles
		publishFrame(tt)
		tt.Advance(time.Second)
		shot(t, tt, filepath.Join(dir, "files-"+theme+".png"))

		tt.Key(ui.Cmd, ui.KeyComma)
		a.settings.commands["Codex"] = ptr("codex --yolo")
		publishFrame(tt)
		tt.Advance(time.Second)
		tt.MoveTo(ui.Point{X: 720, Y: 400})
		tt.Wheel(ui.Point{X: 720, Y: 400}, 0, 900, true, 0)
		publishFrame(tt)
		tt.Advance(300 * time.Millisecond)
		shot(t, tt, filepath.Join(dir, "settings-"+theme+".png"))
		a.settingsOpen = false
		publishFrame(tt)
		tt.Advance(time.Second)

		a.newSessionForm()
		publishFrame(tt)
		tt.Advance(time.Second)
		shot(t, tt, filepath.Join(dir, "new-session-"+theme+".png"))
	}
}

func ptr(s string) *string { return &s }

func shot(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
