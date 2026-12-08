package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/agents"
	"carrel/internal/gitrepo"
	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestEnglishByDefaultAndChosenInSettings(t *testing.T) {
	ui.TakeTurn(t)
	i18n.Set("")
	t.Cleanup(func() { i18n.Set("zh") })
	a := testApp(t)
	tt := newTester(t, a.view, 1300, 820)
	for _, want := range []string{"Every agent in its place.", "Local terminals"} {
		if !tt.HasText(want) {
			t.Fatalf("English screen lacks %q", want)
		}
	}
	a.openSettings()
	publishFrame(tt)
	click(t, tt, "简体中文")
	if a.state.Language != "zh" || i18n.Lang() != "zh" || !tt.HasText("语言") {
		t.Fatalf("language not switched: %q", a.state.Language)
	}
	click(t, tt, "English")
	if a.state.Language != "" || !tt.HasText("Language") {
		t.Fatalf("English not chosen again: %q", a.state.Language)
	}
}

func TestRemovedSessionStaysAwayUntilItsAgentWritesAgain(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject, a.open[p.ID] = p.ID, true
	at := time.Now().Add(-time.Hour)
	rec := agents.Record{Agent: "Codex", ID: "c1", Cwd: p.Root, Title: "修复登录", Created: at, Updated: at, Path: filepath.Join(p.Root, "c1.jsonl")}
	a.catalogRecords, a.catalogLoaded = []agents.Record{rec}, true
	a.mergeCatalog()
	tt := newTester(t, a.view, 1300, 820)
	if err := tt.RightClick("会话 修复登录"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "从列表移除"); err != nil {
		t.Fatal(err)
	}
	publishFrame(tt)
	click(t, tt, "确认")
	tt.Advance(foldDuration)
	if a.state.Session(rec.Key()) != nil || tt.HasText("修复登录") {
		t.Fatal("session still listed")
	}
	a.mergeCatalog()
	if a.state.Session(rec.Key()) != nil {
		t.Fatal("the catalog brought it back unchanged")
	}
	rec.Updated = time.Now()
	a.catalogRecords = []agents.Record{rec}
	a.mergeCatalog()
	if a.state.Session(rec.Key()) == nil || len(a.state.Removed) != 0 {
		t.Fatal("a conversation written to again stays away")
	}
	// A removed conversation whose transcript is deleted is forgotten.
	a.removeSession(rec.Key())
	a.catalogRecords = nil
	a.mergeCatalog()
	if len(a.state.Removed) != 0 {
		t.Fatalf("removed entries kept: %v", a.state.Removed)
	}
}

func TestChangesFindRepositoriesOneLevelDown(t *testing.T) {
	ui.TakeTurn(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	if _, err := gitrepo.Toplevel(context.Background(), root); err == nil {
		t.Skip("the temporary folder is inside a repository")
	}
	for _, name := range []string{"web", "api"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := gitrepo.Run(context.Background(), dir, "init", "-q"); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "web", "a.txt"), []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	a := testApp(t)
	p, err := workspace.NormalizeProject(workspace.Project{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	a.state.Projects = []workspace.Project{p}
	tt := newTester(t, a.view, 1300, 820)
	a.selectProject(p.ID)
	a.panel = panelChanges
	waitUI(t, tt, func() bool { return !a.loading && len(a.gitRoots) == 2 })
	if a.root != filepath.Join(p.Root, "api") || a.gitError != "" {
		t.Fatalf("shows %q (%s), want the first repository", a.root, a.gitError)
	}
	if _, ok := tt.Find("Git 目录"); !ok {
		t.Fatal("no choice of repository")
	}
	a.root = filepath.Join(p.Root, "web")
	a.loadGit()
	waitUI(t, tt, func() bool { return !a.loading })
	if a.root != filepath.Join(p.Root, "web") || len(a.git.Changes) != 1 {
		t.Fatalf("the repository chosen did not stay: %q %v", a.root, a.git.Changes)
	}
	// Chosen, it comes back after another project showed, and from the
	// saved workspace.
	a.rememberRepo(p, a.root)
	other, err := workspace.NormalizeProject(workspace.Project{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a.state.Projects = append(a.state.Projects, other)
	a.selectProject(other.ID)
	waitUI(t, tt, func() bool { return !a.loading })
	a.selectProject(p.ID)
	waitUI(t, tt, func() bool { return !a.loading })
	if a.root != filepath.Join(p.Root, "web") || len(a.git.Changes) != 1 {
		t.Fatalf("switching projects lost the repository chosen: %q", a.root)
	}
	if got := a.state.GitRepos[p.ID]; got != filepath.Join(p.Root, "web") {
		t.Fatalf("not kept in the workspace: %q", got)
	}
	// One gone falls back to the first found.
	a.state.GitRepos[p.ID] = filepath.Join(p.Root, "gone")
	a.selectProject(other.ID)
	a.selectProject(p.ID)
	waitUI(t, tt, func() bool { return !a.loading })
	if a.root != filepath.Join(p.Root, "api") {
		t.Fatalf("a repository gone shows %q", a.root)
	}
}

func TestFilesShowTheMainFolderFirst(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	main, extra := t.TempDir(), t.TempDir()
	for _, f := range []string{filepath.Join(main, "main.txt"), filepath.Join(extra, "extra.txt")} {
		if err := os.WriteFile(f, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := workspace.NormalizeProject(workspace.Project{Root: main, Extra: []string{extra}})
	if err != nil {
		t.Fatal(err)
	}
	a.state.Projects = []workspace.Project{p}
	tt := newTester(t, a.view, 1300, 820)
	a.selectProject(p.ID)
	waitUI(t, tt, func() bool { return len(a.fileLoading) == 0 && tt.HasText("main.txt") })
	if tt.HasText("extra.txt") {
		t.Fatal("an extra folder is unfolded at first")
	}
	click(t, tt, "文件 "+p.Extra[0]+"/")
	waitUI(t, tt, func() bool { return tt.HasText("extra.txt") })
	a.refresh()
	waitUI(t, tt, func() bool { return len(a.fileLoading) == 0 })
	if !tt.HasText("extra.txt") {
		t.Fatal("a refresh folded the extra folder again")
	}
}

func TestSplitWithOneTerminalOpensANewOneBeside(t *testing.T) {
	ui.TakeTurn(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: shellDir(t)}
	a := testApp(t)
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	first := fixtureTerminal(t, a, p)
	tt := newTester(t, a.view, 1440, 900)
	click(t, tt, "分屏 · "+shortcut("\\"))
	beside, l := a.besideTerminal()
	if a.state.ActiveSession != first || beside == "" || beside == first || l == nil {
		t.Fatalf("front %q beside %q", a.state.ActiveSession, beside)
	}
}

func TestWelcomeAgentsStartAtAClick(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	a.agentsFound = map[string]bool{"Claude Code": true}
	tt := newTester(t, a.view, 1300, 820)
	e, ok := tt.AccessNamed("启动 Claude Code")
	if !ok {
		t.Fatal("an installed agent cannot be started from the first screen")
	}
	if e.Disabled {
		t.Fatal("installed agent disabled")
	}
	a.agentsFound["Codex"] = false
	publishFrame(tt)
	if e, ok = tt.AccessNamed("Codex · 未安装"); !ok || !e.Disabled {
		t.Fatal("an agent not installed should be shown, and not start")
	}
}

// Agents choose light or dark colors by what the terminal says of its
// background: the core is told the theme's, and COLORFGBG says it where a
// query goes unanswered.
func TestTerminalsTellAgentsTheTheme(t *testing.T) {
	ui.TakeTurn(t)
	defer usePalette(dark)
	a := &App{}
	for _, d := range []bool{false, true} {
		usePalette(d)
		bg := terminalTheme().Background
		if got, want := coreDisplay().Bg, fmt.Sprintf("#%02x%02x%02x", bg.R, bg.G, bg.B); got != want {
			t.Fatalf("dark=%v: the core is told %s, the terminal is %s", d, got, want)
		}
		if got := colorFgBg(); got != map[bool]string{false: "0;15", true: "15;0"}[d] {
			t.Fatalf("dark=%v: COLORFGBG %q", d, got)
		}
		phone, core := a.phoneTerminalTheme(), coreDisplay()
		if phone.Background != core.Bg || phone.Foreground != core.Fg || phone.Cursor != core.Cursor {
			t.Fatalf("phone and agent see different defaults: %+v vs %+v", phone, core)
		}
		for i, c := range terminalTheme().Palette {
			if phone.Palette[i] != fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) {
				t.Fatalf("phone palette entry %d differs from desktop", i)
			}
		}
		if n := testing.AllocsPerRun(100, func() { a.phoneTerminalTheme() }); n != 0 {
			t.Fatalf("unchanged phone theme allocated %v times", n)
		}
	}
}

func TestLetterSpacingWidensOrNarrowsTheCells(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	if f := a.terminalFont(); f.CellWidth != 0 || a.letterSpacing() != 100 {
		t.Fatalf("default spacing: %v", f.CellWidth)
	}
	a.openSettingsAt(settingsAppearance)
	a.settings.spacing = 90
	tt := newTester(t, a.view, 1300, 900)
	if _, ok := tt.Find("字间距"); !ok {
		t.Fatal("no letter spacing setting")
	}
	a.state.LetterSpacing = 90
	if f := a.terminalFont(); f.CellWidth != .9 {
		t.Fatalf("cell width %v", f.CellWidth)
	}
}
