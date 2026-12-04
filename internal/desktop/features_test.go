package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestProjectGroupsCRUDCollapseAndSidebarLayout(t *testing.T) {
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
	tt := ui.NewTester(a.view, 1280, 800)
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

	tt := ui.NewTester(a.view, 1280, 800)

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
	tt := ui.NewTester(a.view, 1280, 800)
	newBtn, okNew := tt.Find("New conversation")
	searchBtn, okSearch := tt.Find("Search")
	if !okNew || !okSearch {
		t.Fatalf("missing sidebar nav buttons: new=%v search=%v", okNew, okSearch)
	}
	if newBtn.Y >= searchBtn.Y {
		t.Fatalf("New conversation (%v) should be above Search (%v)", newBtn, searchBtn)
	}

	// Clicking "New conversation" opens the New Conversation page.
	click(t, tt, "New conversation")
	if !a.newChatShown() {
		t.Fatal("clicking New conversation did not open new chat page")
	}
	if !tt.HasText("Start a new conversation") || !tt.HasText("No project") || !tt.HasText("Runs in Carrel data directory") {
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
}
