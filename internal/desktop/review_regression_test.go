package desktop

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/gitrepo"
	"carrel/internal/hc"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestRemoveCoreChildStopsRealProcess(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires core and native terminals")
	}
	previous := hc.Session
	hc.Session = coreSession
	defer func() { hc.Session = previous }()
	a, c := coreApp(t, t.TempDir())
	p := workspace.Project{ID: workspace.ID(), Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	id := workspace.ID()
	labels := a.coreLabels()
	labels[labelID], labels[labelSession], labels[labelProject], labels[labelParent], labels[labelAgent] = id, id, p.ID, "missing-parent", "Shell"
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	child, err := c.Run(ctx, hc.RunOptions{Cwd: p.Root, Argv: []string{"powershell.exe", "-NoProfile", "-Command", "Write-Output REVIEW_CHILD_READY; [Console]::ReadLine()"}, Labels: labels, NoNotify: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.discard(c, child.Address, true) })
	a.coreReady(c, []hc.Terminal{child})
	tt := newTester(t, a.view, 1200, 700)
	waitUI(t, tt, func() bool {
		return a.live[id] != nil && strings.Contains(a.live[id].Term.Text(), "REVIEW_CHILD_READY")
	})
	a.removeSession(id)
	waitUI(t, tt, func() bool { _, err := c.Get(ctx, child.Address); return err != nil })
	a.coreReady(c, []hc.Terminal{child}) // stale in-flight list
	if a.live[id] != nil || a.state.Session(id) != nil || slices.ContainsFunc(a.terminals, func(s workspace.Session) bool { return s.ID == id }) {
		t.Fatal("removed child returned")
	}
}

func TestRemoveCoreSessionWithSameTerminalID(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: "p", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	id := fixtureTerminal(t, a, p)
	l := a.live[id]
	l.Conn, l.Address, l.SessionID = newCoreConn(80, 24), "child-address", id
	a.state.Sessions = []workspace.Session{{ID: id, ProjectID: p.ID, Origin: "herdr", ParentID: "parent"}}
	a.removeSession(id)
	if a.live[id] != nil || a.state.Session(id) != nil || slices.ContainsFunc(a.terminals, func(s workspace.Session) bool { return s.ID == id }) || !a.coreRetiring[l.Address] {
		t.Fatal("remove did not retire the process and terminal tab")
	}
	delete(a.coreRetiring, l.Address) // simulate a late stale list after retirement
	a.linkCoreSessions([]hc.Terminal{{Address: l.Address, State: "live", Labels: map[string]string{labelID: id, labelSession: id, labelParent: "parent", labelProject: p.ID}}})
	if a.state.Session(id) != nil {
		t.Fatal("stale core labels resurrected removed child")
	}
}

func TestSessionTreeCollapsedChildrenDoNotConsumeRows(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.Sessions = []workspace.Session{{ID: "parent", Name: "parent"}, {ID: "child", ParentID: "parent"}, {ID: "grandchild", ParentID: "child"}}
	for i := 0; i < 5; i++ {
		a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: string(rune('a' + i))})
	}
	indices := make([]int, len(a.state.Sessions))
	for i := range indices {
		indices[i] = i
	}
	a.sessionCollapsed = map[string]bool{"parent": true}
	a.sessionBranches = map[string]bool{}
	rows, count, hidden := a.sessionTreeRows(nil, indices, "", true, true, true, 0)
	if len(rows) != 5 || count != 8 || hidden != 1 {
		t.Fatalf("rows=%d count=%d hidden=%d", len(rows), count, hidden)
	}
	for _, row := range rows {
		if row.Session.ID == "child" || row.Session.ID == "grandchild" {
			t.Fatal("collapsed child shown")
		}
	}
}

func TestSessionTreeCycleCutsOnlyOneEdge(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.Sessions = []workspace.Session{{ID: "a", ParentID: "b"}, {ID: "b", ParentID: "c"}, {ID: "c", ParentID: "a"}}
	a.sessionBranches = map[string]bool{}
	rows, _, _ := a.sessionTreeRows(nil, []int{0, 1, 2}, "", true, true, false, 0)
	if len(rows) != 3 {
		t.Fatal("cycle hid sessions")
	}
	for i, row := range rows {
		if row.Depth != i {
			t.Fatalf("cycle flattened: %+v", rows)
		}
	}
}

func TestChatBranchBlockedSiblingIsBusy(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	a.state.Sessions = []workspace.Session{{ID: "approval", Cwd: root, Agent: "Codex"}}
	a.live["approval"] = &liveSession{Running: true, SessionID: "approval", Status: agentStatus{State: "blocked"}}
	t.Cleanup(func() { clear(a.live) })
	if !a.chatBranchBusy(root) {
		t.Fatal("permission wait allowed branch switch")
	}
	if a.chatBranchBusy(filepath.Join(root, "other-checkout")) {
		t.Fatal("unrelated checkout blocked")
	}
}

func TestChatBranchPendingInteractionIsBusy(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	a.state.Sessions = []workspace.Session{{ID: "question", Cwd: root, Agent: "Codex"}}
	a.live["question"] = &liveSession{Running: true, SessionID: "question", Status: agentStatus{State: "idle"}}
	t.Cleanup(func() { clear(a.live) })
	v := &chatView{}
	a.chats = map[string]*chatView{"question": v}
	for _, command := range []bool{false, true} {
		v.question, v.commandWaiting = parseChatQuestion(claudeModelPicker), command
		if command {
			v.question = nil
		} else if v.question == nil {
			t.Fatal("question fixture not recognized")
		}
		if !a.chatBranchBusy(root) {
			t.Errorf("pending interaction allowed branch switch (command=%v)", command)
		}
		if a.chatBranchBusy(filepath.Join(root, "other-checkout")) {
			t.Fatal("unrelated checkout blocked")
		}
	}
	v.question, v.commandWaiting = nil, false
	if a.chatBranchBusy(root) {
		t.Fatal("finished interaction still blocked branch switch")
	}
}

func TestChatCommandWithoutPickerReturnsToChat(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 1)
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 1)
	a.live[id].Term.Feed([]byte("\x1b[2J\x1b[HContext cleared\r\n> "))
	v.commandWaiting = true
	go a.followCommand(id, a.live[id], func() bool { return true })
	waitUI(t, tt, func() bool { return v.terminal })
	if !v.pickerTerminal {
		t.Fatal("fallback terminal has no return tracking")
	}
	waitUI(t, tt, func() bool { return !v.terminal && !v.commandWaiting })
}

func TestPhoneNewActivityStartsWithoutPaint(t *testing.T) {
	ui.TakeTurn(t)
	a, id, phone := phoneStatusApp(t)
	msgs := phone.listen()
	path := filepath.Join(t.TempDir(), "activity.jsonl")
	line := `{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"Finished while minimized"}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	a.post(func() {
		a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: "new", ProjectID: "p", Agent: "Codex", SourcePath: path})
		a.live[id].SessionID = "new"
		a.live[id].Detected = agentproc.Agent{Name: "Codex", PID: 123}
	})
	waitTitle := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			board := awaitPhoneWithoutPaint(t, a, msgs, "board")
			for _, item := range board["agents"].([]any) {
				title, _ := item.(map[string]any)["title"].(string)
				if want == "" && title == "" || want != "" && strings.Contains(title, want) {
					return
				}
			}
		}
		t.Fatalf("activity %q never reached phone without painting", want)
	}
	waitTitle("Finished while minimized")
	// The terminal status stays unchanged as the same source gains a new
	// summary. The cached phone board must still publish that summary.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	nextTurn := `{"type":"event_msg","payload":{"type":"task_started"}}` + "\n"
	_, err = f.WriteString(nextTurn + strings.ReplaceAll(line, "Finished while minimized", "Second reply while minimized"))
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("append activity: %v, close: %v", err, closeErr)
	}
	waitTitle("Second reply while minimized")
	// Losing the source clears the last summary even without a status change.
	a.post(func() { a.state.Session("new").SourcePath = "" })
	waitTitle("")
}

func TestRemoveManagedWorktreePreservesSwitchedUserBranch(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	if _, err := gitrepo.Run(a.ctx, p.Root, "branch", "user-branch"); err != nil {
		t.Fatal(err)
	}
	parent, err := prepareWorktreeParent(a.store.Dir, p.Root)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, workspace.ID())
	if _, err := gitrepo.AddWorktree(a.ctx, p.Root, path, "carrel-task", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	_, common, err := gitrepo.GitDirs(a.ctx, p.Root)
	if err != nil {
		t.Fatal(err)
	}
	w := workspace.Worktree{ProjectID: p.ID, Source: p.Root, Path: path, Common: common, Managed: true, ManagedParent: parent, Branch: "carrel-task", CreatedBranch: "carrel-task"}
	a.state.Worktrees = append(a.state.Worktrees, w)
	if err := gitrepo.SwitchBranch(a.ctx, path, "carrel-task", "user-branch"); err != nil {
		t.Fatal(err)
	}
	a.state.Worktree(p.ID, path).Branch = "user-branch"
	a.askRemoveWorktree(p.ID, path)
	if !a.confirmOpen || strings.Contains(a.confirmText, "delete branch") {
		t.Fatalf("unsafe confirmation: %q", a.confirmText)
	}
	a.confirmAction()
	waitUI(t, tt, func() bool { return !a.worktrees.Busy })
	if a.worktrees.Error != "" {
		t.Fatal(a.worktrees.Error)
	}
	if _, err := gitrepo.Run(a.ctx, p.Root, "rev-parse", "--verify", "refs/heads/user-branch"); err != nil {
		t.Fatal("user branch removed", err)
	}
}
