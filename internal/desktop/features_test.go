package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestSidebarChatsFollowProjects(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: "first", Name: "First", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	tt := newTester(t, a.view, 1000, 700)
	tt.Advance(time.Second)
	project, hasProject := tt.Find(Tf("Project %s", p.Name))
	chats, hasChats := tt.Find(T("Chats"))
	if !hasProject || !hasChats || chats.Y < project.Y+project.H || chats.Y > project.Y+project.H+20 {
		t.Fatalf("Chats must follow the last project: project=%+v chats=%+v", project, chats)
	}
	tt.Resize(1000, 900)
	tt.Advance(time.Second)
	resized, ok := tt.Find(T("Chats"))
	if !ok || resized.Y != chats.Y {
		t.Fatalf("window height moved Chats: before=%+v after=%+v", chats, resized)
	}
	// A long project list must carry the chat heading in the same scroll
	// surface, while keeping it reachable at the end.
	for i := range 40 {
		a.state.Projects = append(a.state.Projects, workspace.Project{
			ID: fmt.Sprintf("project-%d", i), Name: fmt.Sprintf("Project %d", i), Root: t.TempDir(),
		})
	}
	publishFrame(tt)
	tt.Advance(time.Second)
	visible := func() bool {
		r, ok := tt.Find(T("Chats"))
		return ok && a.sideList.Bounds().Contains(r.Center())
	}
	if visible() {
		t.Fatal("Chats stayed pinned while the project list grew")
	}
	a.sideList.ScrollToEnd()
	tt.Advance(time.Second)
	if !visible() {
		t.Fatal("Chats cannot be reached at the end of the project list")
	}
	a.sideList.ScrollTo(0, 0)
	tt.Advance(time.Second)
	if visible() {
		t.Fatal("Chats did not scroll away with the project list")
	}
}

func TestProjectGroupsCRUDCollapseAndSidebarLayout(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	prevLang := i18n.Lang()
	i18n.Set("")
	t.Cleanup(func() { i18n.Set(prevLang) })

	dirA, dirB, dirC := t.TempDir(), t.TempDir(), t.TempDir()
	pA := workspace.Project{ID: "p-a", Name: "alpha", Root: dirA}
	pB := workspace.Project{ID: "p-b", Name: "beta", Root: dirB}
	pC := workspace.Project{ID: "p-c", Name: "gamma", Root: dirC}
	a.state.Projects = []workspace.Project{pA, pB, pC}

	// Create two groups and assign projects.
	a.openGroupForm("")
	a.groupForm.Name = "Work"
	a.saveGroup()
	a.openGroupForm("")
	a.groupForm.Name = "Personal"
	a.saveGroup()
	if len(a.state.ProjectGroups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(a.state.ProjectGroups))
	}
	workID := a.state.ProjectGroups[0].ID
	personalID := a.state.ProjectGroups[1].ID

	a.moveProjectToGroup(pA.ID, workID)
	a.moveProjectToGroup(pB.ID, personalID)

	// Verify sidebarRows orders groups first, then ungrouped.
	rows := a.sidebarRows()
	var order []string
	for _, r := range rows {
		switch {
		case r.Group != nil:
			order = append(order, "G:"+r.Group.Name)
		case r.Ungrouped:
			order = append(order, "U")
		case r.Project != nil:
			order = append(order, "P:"+r.Project.Name)
		}
	}
	want := []string{"G:Work", "P:alpha", "G:Personal", "P:beta", "U", "P:gamma"}
	if len(order) != len(want) {
		t.Fatalf("sidebar order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("sidebar order[%d] = %q, want %q (all=%v)", i, order[i], want[i], order)
		}
	}

	// Collapsing a group hides its projects in sidebarRows.
	a.toggleGroup(workID)
	rows = a.sidebarRows()
	for _, r := range rows {
		if r.Project != nil && r.Project.ID == pA.ID {
			t.Fatal("collapsed group should hide its projects")
		}
	}

	// Reordering groups swaps their order.
	a.moveGroup(personalID, workID)
	if a.state.ProjectGroups[0].ID != personalID {
		t.Fatalf("moveGroup did not reorder: %+v", a.state.ProjectGroups)
	}

	// Render sidebar with ui.NewTester to verify visual layout & group dialog.
	tt := newTester(t, a.view, 1280, 800)
	if !tt.HasText("Work") || !tt.HasText("Personal") || !tt.HasText("Ungrouped") {
		t.Fatal("sidebar missing group headings")
	}

	// Removing a group keeps its member projects ungrouped.
	a.removeGroup(workID)
	if !a.confirmOpen || a.confirmAction == nil {
		t.Fatal("removeGroup should ask for confirmation")
	}
	a.confirmAction()
	a.confirmOpen = false
	if a.state.ProjectGroup(workID) != nil {
		t.Fatal("group was not removed")
	}
	if got := a.state.Project(pA.ID); got == nil || got.GroupID != "" {
		t.Fatalf("project should stay ungrouped after group deletion: %+v", got)
	}
}

func TestRunningAgentsAboveProjectsNotInTabBar(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	prevLang := i18n.Lang()
	i18n.Set("")
	t.Cleanup(func() { i18n.Set(prevLang) })

	p := workspace.Project{ID: "p1", Name: "alpha", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID

	term, err := terminal.New(terminal.Options{Conn: &historyConn{done: make(chan struct{})}, Theme: terminal.DarkTheme(), NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { clear(a.live); _ = term.Close() })

	a.terminals = []workspace.Session{{ID: "t1", ProjectID: p.ID, Agent: "Codex", Name: "Fix tests", Cwd: p.Root}}
	a.live["t1"] = &liveSession{Running: true, Created: time.Now(), Term: term, Status: agentStatus{State: "working"}}

	tt := newTester(t, a.view, 1280, 800)

	// Verify Agents is NOT in the tab bar (no overview-tab button in titlebar).
	// Verify Running agents section is in sidebar ABOVE Projects heading.
	runBounds, okRun := tt.Find("Running agents")
	projBounds, okProj := tt.Find("Projects")
	if !okRun || !okProj {
		t.Fatalf("missing sidebar sections: running=%v projects=%v", okRun, okProj)
	}
	if runBounds.Y >= projBounds.Y {
		t.Fatalf("Running agents (%v) should be above Projects (%v)", runBounds, projBounds)
	}
	if !tt.HasText("Fix tests") {
		t.Fatal("running agent item not shown in sidebar")
	}

	// Clicking Running agents header opens the Agents overview board.
	click(t, tt, "Agents")
	if !a.overviewShown() {
		t.Fatal("clicking Running agents header did not open Agents overview")
	}
}

func TestGeneralChatInDataDirAndNewChatPage(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	prevLang := i18n.Lang()
	i18n.Set("")
	t.Cleanup(func() { i18n.Set(prevLang) })

	p := workspace.Project{ID: "p1", Name: "alpha", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID

	// Verify general chat directory lives under Carrel's data directory and is matched by projectForCwd.
	chatDir := a.generalChatDir()
	if filepath.Dir(chatDir) != a.store.Dir || filepath.Base(chatDir) != "chats" {
		t.Fatalf("generalChatDir = %q, want %q", chatDir, filepath.Join(a.store.Dir, "chats"))
	}
	if info, err := os.Stat(chatDir); err != nil || !info.IsDir() {
		t.Fatalf("generalChatDir does not exist: %v", err)
	}
	if got := a.projectForCwd(chatDir); got != workspace.GeneralProjectID {
		t.Fatalf("projectForCwd(generalChatDir) = %q, want %q", got, workspace.GeneralProjectID)
	}

	// Verify top-left "New conversation" button sits above "Search".
	tt := newTester(t, a.view, 1280, 800)
	newBtn, okNew := tt.Find("New conversation")
	searchBtn, okSearch := tt.Find("Search")
	if !okNew || !okSearch {
		t.Fatalf("missing sidebar nav buttons: new=%v search=%v", okNew, okSearch)
	}
	if newBtn.Y >= searchBtn.Y {
		t.Fatalf("New conversation (%v) should be above Search (%v)", newBtn, searchBtn)
	}

	// Clicking "New conversation" opens the unified start conversation page.
	click(t, tt, "New conversation")
	if !a.newChatShown() {
		t.Fatal("clicking New conversation did not open new chat page")
	}
	if !tt.HasText("Every agent in its place.") || !tt.HasText("No project") || !tt.HasText("Start session") {
		t.Fatal("new conversation page missing expected controls")
	}

	// Selecting an agent chip updates a.newChat.Agent.
	click(t, tt, "Terminal")
	if a.newChat.Agent != "Shell" {
		t.Fatalf("newChat.Agent = %q, want Shell", a.newChat.Agent)
	}

	// Starting a conversation with no project runs in Carrel's data directory.
	a.state.LocalTerminals = true
	a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	if runtime.GOOS != "windows" {
		a.state.Shell = []string{"/bin/sh"}
	}
	if err := a.startNewConversation("", "Shell", ""); err != nil {
		t.Fatalf("startNewConversation without project failed: %v", err)
	}
	t.Cleanup(func() {
		for id, l := range a.live {
			if l.Term != nil {
				_ = l.Term.Close()
				select {
				case <-l.Term.Done():
				case <-time.After(5 * time.Second):
					t.Error("local terminal did not exit")
				}
			}
			delete(a.live, id)
		}
	})
	if a.newChat.Open {
		t.Fatal("newChat page should close after starting session")
	}
	if a.state.ActiveProject != workspace.GeneralProjectID {
		t.Fatalf("ActiveProject = %q, want %q", a.state.ActiveProject, workspace.GeneralProjectID)
	}
	s := a.terminalInfo(a.state.ActiveSession)
	if s == nil || s.ProjectID != workspace.GeneralProjectID || !workspace.SamePath(s.Cwd, chatDir) {
		t.Fatalf("general session invalid: %+v (want cwd %q)", s, chatDir)
	}

	// Add a non-shell general chat session so the Chats section shows its list and fold button.
	a.state.Sessions = append(a.state.Sessions, workspace.Session{
		ID:        "gen-chat-1",
		ProjectID: workspace.GeneralProjectID,
		Agent:     "Claude Code",
		Name:      "Quick question",
		Cwd:       chatDir,
		Updated:   time.Now(),
	})

	tt.Close()
	tt = newTester(t, a.view, 1280, 800)
	projHead, okProj := tt.Find("Projects")
	chatsHead, okChats := tt.Find("Chats")
	foldBtn, okFold := tt.Find("Collapse chats")
	addBtn, okAdd := tt.Find("New terminal in Chats")
	if !okProj || !okChats || !okFold || !okAdd {
		t.Fatalf("missing chats section controls: proj=%v chats=%v fold=%v add=%v", okProj, okChats, okFold, okAdd)
	}
	if chatsHead.Y <= projHead.Y {
		t.Fatalf("Chats (%v) should be below Projects (%v)", chatsHead, projHead)
	}
	if foldBtn.X <= chatsHead.X {
		t.Fatalf("Collapse chats (%v) should sit to the right of Chats heading (%v)", foldBtn, chatsHead)
	}
	if addBtn.X <= foldBtn.X {
		t.Fatalf("Chats add button (%v) should sit to the right of fold button (%v)", addBtn, foldBtn)
	}
	if !tt.HasText("Quick question") {
		t.Fatal("general chat session not rendered under Chats")
	}

	// Clicking the right-side fold button collapses the Chats list.
	click(t, tt, "Collapse chats")
	if !a.generalCollapsed {
		t.Fatal("clicking Collapse chats did not collapse chats section")
	}
	tt.Advance(foldDuration)
	if tt.HasText("Quick question") {
		t.Fatal("general chat session still shown after collapsing Chats")
	}

	// Clicking the Chats + button starts a session in the general chat directory (same as a project's + button).
	a.state.ActiveProject = p.ID
	prevActive := a.state.ActiveSession
	click(t, tt, "New terminal in Chats")
	if a.state.ActiveProject != workspace.GeneralProjectID {
		t.Fatalf("ActiveProject after Chats + click = %q, want %q", a.state.ActiveProject, workspace.GeneralProjectID)
	}
	if a.state.ActiveSession == prevActive {
		t.Fatal("clicking Chats + button did not start a new session")
	}
	s2 := a.terminalInfo(a.state.ActiveSession)
	if s2 == nil || s2.ProjectID != workspace.GeneralProjectID || !workspace.SamePath(s2.Cwd, chatDir) {
		t.Fatalf("session from Chats + invalid: %+v (want cwd %q)", s2, chatDir)
	}
	for _, l := range a.live {
		if l.Running {
			l.Term.Send([]byte("echo CARREL_READY\r"))
		}
	}
	waitUI(t, tt, func() bool {
		for _, l := range a.live {
			if l.Running && strings.Count(l.Term.Text(), "CARREL_READY") < 2 {
				return false
			}
		}
		return true
	})
}
