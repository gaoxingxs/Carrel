package desktop

import (
	"slices"
	"strings"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestClosingTerminalTabsRemovesRetainedViews(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.ActiveProject = "project"
	a.state.Projects = []workspace.Project{{ID: "project", Name: "Project", Root: t.TempDir()}}
	for _, id := range []string{"first", "middle", "last"} {
		a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: "project", Agent: "Shell", Name: id})
	}
	// Closed terminals may still have a saved history record.
	a.state.Sessions = slices.Clone(a.terminals)
	a.state.ActiveSession = "middle"
	tt := newTester(t, func() { ui.Row().Children(a.tabs) }, 900, 100)
	tt.Advance(time.Second)
	for _, id := range []string{"first", "middle", "last"} {
		index := slices.Index(a.projectTabs(), id) + 1
		click(t, tt, Tf("Close terminal %s", Tf("Terminal %d", index)))
		for range 4 {
			tt.Advance(16 * time.Millisecond)
			publishFrame(tt)
		}
		tt.Advance(time.Second)
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleButton && strings.HasPrefix(node.Name, Tf("Terminal tab %s", "")) && !slices.ContainsFunc(a.projectTabs(), func(id string) bool {
				return node.Name == Tf("Terminal tab %s", Tf("Terminal %d", slices.Index(a.projectTabs(), id)+1))
			}) {
				t.Fatalf("orphan tab after closing %s: %s; remaining %v", id, node.Name, a.projectTabs())
			}
		}
		if slices.Contains(a.projectTabs(), id) {
			t.Fatalf("close acted on the wrong terminal: %s remains", id)
		}
	}
	if len(tt.Texts()) != 0 {
		t.Fatalf("closed tab text remains: %v", tt.Texts())
	}
}

func TestProjectAddMenuSurvivesHoverAndPublication(t *testing.T) {
	ui.TakeTurn(t)
	for _, checkout := range []bool{false, true} {
		t.Run(map[bool]string{false: "project", true: "worktree"}[checkout], func(t *testing.T) {
			testAddMenuHover(t, checkout)
		})
	}
}

func testAddMenuHover(t *testing.T, checkout bool) {
	a := testApp(t)
	p := workspace.Project{ID: "project", Name: "Menu", Root: t.TempDir()}
	a.agentsFound = map[string]bool{"Codex": true}
	a.state.Projects, a.state.ActiveProject = []workspace.Project{p}, p.ID
	rowLabel, plusLabel := Tf("Project %s", p.Name), Tf("New terminal in %s", p.Name)
	if checkout {
		w := workspace.Worktree{ProjectID: p.ID, Source: p.Root, Path: t.TempDir(), Branch: "feat/menu"}
		a.state.Worktrees = []workspace.Worktree{w}
		a.open[p.ID] = true
		a.mainBranches = map[string]string{p.ID: "main"}
		a.branchChecks = map[string]branchCheck{p.ID: {p.Root, time.Now()}}
		a.worktreeDiscovery = map[string]string{p.ID: p.Root}
		rowLabel, plusLabel = Tf("Switch to worktree %s", w.Branch), Tf("New terminal in %s", w.Branch)
	}
	tt := newTester(t, a.view, 1300, 820)
	tt.Advance(time.Second)
	row, ok := tt.Find(rowLabel)
	if !ok {
		t.Fatal("project missing")
	}
	tt.MoveTo(row.Center())
	tt.Frame()
	plus, ok := tt.Find(plusLabel)
	if !ok {
		t.Fatal("plus missing")
	}
	tt.RightClickAt(plus.Center())
	tt.Advance(time.Second)
	first, ok := tt.AccessByRole(ui.RoleMenuItem, T("New terminal"))
	if !ok {
		t.Fatal("menu missing")
	}
	for _, label := range []string{T("New terminal"), "Claude Code", "Codex"} {
		item, ok := tt.AccessByRole(ui.RoleMenuItem, label)
		if !ok {
			t.Fatalf("menu item %s missing", label)
		}
		tt.MoveTo(item.Bounds.Center())
		tt.Frame()
		a.post(func() { a.message = "background update" })
		tt.Frame()
		after, ok := tt.AccessByRole(ui.RoleMenuItem, T("New terminal"))
		if !ok || after.Bounds != first.Bounds {
			t.Fatalf("entering %s remounted/moved menu: before=%+v after=%+v", label, first, after)
		}
	}
	closeMenu(tt)
	tt.Advance(time.Second)
	if a.addMenu.open || len(a.terminals) != 0 {
		t.Fatal("dismissal did not close menu or started a terminal")
	}
}

// Keep the custom menu content mounted while moving its highlight.
func TestAddMenuHighlightKeepsTextColor(t *testing.T) {
	ui.TakeTurn(t)
	for _, theme := range []string{"dark", "light"} {
		t.Run(theme, func(t *testing.T) { testMenuHighlight(t, theme) })
	}
}

func testMenuHighlight(t *testing.T, theme string) {
	a := testApp(t)
	a.state.Theme = theme
	a.followTheme()
	var opened *ui.Signal[bool]
	tt := newTester(t, func() {
		ui.Current().SetTheme(a.theme)
		opened = ui.NewSignal(true)
		ui.Button("menu").Style(style.Width(80)).PopoverMenuButton(func(m *ui.Menu) {
			a.addMenuItems(m, func(string) {})
		}, menuLook(ui.PopoverMenuButtonOptions{Open: opened}))
	}, 500, 600)
	tt.Advance(time.Second)
	item, ok := tt.AccessByRole(ui.RoleMenuItem, "Codex")
	if !ok {
		t.Fatal("Codex missing")
	}
	image := tt.Image()
	r := item.Bounds
	px, py, best := 0, 0, 1000
	for y := int(r.Y) + 5; y < int(r.Y+r.H)-5; y++ {
		for x := int(r.X) + 34; x < int(r.X)+70; x++ {
			c := image.RGBAAt(x, y)
			d := max(absInt(int(c.R)-int(fg.R)), absInt(int(c.G)-int(fg.G)), absInt(int(c.B)-int(fg.B)))
			if d < best {
				px, py, best = x, y, d
			}
		}
	}
	if best > 12 {
		t.Fatalf("no foreground glyph: distance %d", best)
	}
	tt.MoveTo(item.Bounds.Center())
	tt.Frame()
	for range 12 {
		tt.Advance(16 * time.Millisecond)
		c := tt.Image().RGBAAt(px, py)
		if d := max(absInt(int(c.R)-int(fg.R)), absInt(int(c.G)-int(fg.G)), absInt(int(c.B)-int(fg.B))); d > best+12 {
			t.Fatalf("menu glyph flashes during hover: %v, foreground %v, distance %d", c, fg, d)
		}
	}
	assertReactive(t, tt)
}

func absInt(n int) int { return max(n, -n) }

func TestTerminalRedrawDoesNotPublishUnchangedTitle(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	live := &liveSession{Running: true, title: "before reconnect"}
	term, err := a.newTerminal("typing", live, terminal.Options{Conn: &historyConn{done: make(chan struct{})}, NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	live.Term, a.live["typing"] = term, live
	tt := newTester(t, func() {
		mountTestApp(a)
		terminal.View(term).Style(style.Width(style.Fill), style.Height(style.Fill)).AutoFocus()
	}, 900, 500)
	term.Feed([]byte("\x1b]0;\x07"))
	tt.Frame()
	if live.title != "" {
		t.Fatal("first empty title did not clear the previous view's title")
	}
	term.Feed([]byte("\x1b]0;Codex\x07"))
	tt.Frame()
	version := a.uiModel.version.Peek()
	for range 10 {
		tt.Key(0, ui.KeyA)
		term.Feed([]byte("\x1b[?2026h\x1b]0;Codex\x07\r> typed text\x1b[?2026l"))
		tt.Frame()
	}
	if got := a.uiModel.version.Peek(); got != version {
		t.Fatalf("ordinary typing republished the workspace %d times", got-version)
	}
	if !strings.Contains(term.Text(), "typed text") {
		t.Fatal("terminal output was lost")
	}
	term.Feed([]byte("\x1b]0;New conversation\x07"))
	tt.Frame()
	if live.title != "New conversation" || a.uiModel.version.Peek() == version {
		t.Fatal("changed title was lost")
	}
	// A repeated spinner can confirm sustained work after CodeBuddy settles.
	term.Feed([]byte("\x1b]0;⠋ Working\x07"))
	tt.Frame()
	live.titleRestart = true
	live.Status = agentStatus{State: "done", Since: time.Now().Add(-codeBuddySettle - time.Second)}
	term.Feed([]byte("\x1b]0;⠋ Working\x07"))
	tt.Frame()
	if live.Status.State != "working" {
		t.Fatal("spinner status confirmation was suppressed")
	}
}
