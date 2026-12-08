package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"carrel/internal/agents"
	"carrel/internal/hc"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestCoreDescendantsOwnershipAndRecovery(t *testing.T) {
	ui.TakeTurn(t)
	rootID := strings.Repeat("1", 32)
	terms := []hc.Terminal{
		{Address: "t3", Parent: "t2", CreatedMs: 3, Argv: []string{"cbc"}},
		{Address: "t4", Parent: "t1", Labels: map[string]string{labelApp: "foreign"}},
		{Address: "t5", Parent: "t4"},
		{Address: "t2", Parent: "t1", CreatedMs: 2, Name: "review", Argv: []string{"codex"}},
		{Address: "t1", Labels: map[string]string{labelApp: "ours", labelID: rootID, labelProject: "p", labelSession: "parent-chat"}},
		{Address: "t6", Cwd: "same-directory"},
	}
	owned, writes := ownedCoreTree(terms, "ours")
	if len(owned) != 3 || len(writes) != 2 {
		t.Fatalf("wrong ownership: %+v", owned)
	}
	if owned[1].Address != "t2" || owned[1].Labels[labelParent] != "parent-chat" || owned[2].Labels[labelParent] != owned[1].Labels[labelID] {
		t.Fatalf("ancestry: %+v", owned)
	}
	if owned[2].Labels[labelAgent] != "CodeBuddy Code" {
		t.Fatal("CBC not identified")
	}
	again, updates := ownedCoreTree(owned, "ours")
	if len(again) != 3 || len(updates) != 0 {
		t.Fatal("recovery relabelled known children")
	}
	// The parent may already be gone when an outliving worker is restored.
	orphan, _ := ownedCoreTree(owned[1:], "ours")
	if len(orphan) != 2 {
		t.Fatal("lost owned descendants after parent removal")
	}
}

func TestCoreLineageSurvivesTranscriptBinding(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.Projects = []workspace.Project{{ID: "p", Root: t.TempDir()}}
	parentID, childID := strings.Repeat("1", 32), strings.Repeat("2", 32)
	terms := []hc.Terminal{
		{Address: "t2", Parent: "t1", State: "finished", Labels: map[string]string{labelID: childID, labelProject: "p", labelParent: parentID, labelAgent: "CodeBuddy Code"}},
		{Address: "t1", State: "live", Labels: map[string]string{labelID: parentID, labelProject: "p", labelAgent: "CodeBuddy Code"}},
	}
	a.linkCoreSessions(terms)
	if s := a.state.Session(childID); s == nil || s.ParentID != parentID {
		t.Fatal("missing finished child")
	}
	a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: "chat-parent", ProjectID: "p", ExternalID: "provider-parent"}, workspace.Session{ID: "chat-child", ProjectID: "p", ExternalID: "provider-child"})
	a.rebindSessionTree(parentID, "chat-parent")
	a.rebindSessionTree(childID, "chat-child")
	if a.state.Session("chat-child").ParentID != "chat-parent" {
		t.Fatal("transcript rebind lost ancestry")
	}
	terms[0].Labels[labelSession] = "chat-child"
	terms[1].Labels[labelSession] = "another-conversation"
	a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: "another-conversation", ProjectID: "p"})
	a.linkCoreSessions(terms)
	if a.state.Session("chat-child").ParentID != "chat-parent" {
		t.Fatal("terminal reuse reparented existing worker")
	}
	a.catalogLoaded = true
	a.dropVanished()
	if a.state.Session("chat-parent") == nil {
		t.Fatal("missing provider transcript erased the lineage parent")
	}
}

func TestSessionTreeNavigationSearchAndCycles(t *testing.T) {
	ui.TakeTurn(t)
	a, p, w := navigationFixture(t)
	now := time.Now()
	a.state.Sessions = []workspace.Session{
		{ID: "parent", ProjectID: p.ID, Cwd: w.Path, Name: "实现协作", Agent: "CodeBuddy Code", Updated: now.Add(-time.Minute)},
		{ID: "child", ParentID: "parent", ProjectID: p.ID, Cwd: w.Path, Name: "检查会话树", Agent: "Codex", Updated: now},
		{ID: "grandchild", ParentID: "child", ProjectID: p.ID, Cwd: w.Path, Name: "检查恢复", Agent: "Claude Code", Updated: now.Add(time.Second)},
	}
	tt := newTester(t, a.view, 1440, 900)
	rows := a.sidebarRows()
	var ids []string
	for _, r := range rows {
		if r.Session != nil {
			ids = append(ids, r.Session.ID)
			if r.Depth != len(ids) {
				t.Fatalf("depth: %+v", r)
			}
		}
	}
	if !slices.Equal(ids, []string{"parent", "child", "grandchild"}) {
		t.Fatalf("tree order: %v", ids)
	}
	click(t, tt, "收起 实现协作 的子会话")
	tt.Advance(time.Second)
	if _, ok := tt.Find("会话 检查会话树"); ok {
		t.Fatal("collapsed child still visible")
	}
	a.search = "检查恢复"
	publishFrame(tt)
	for _, name := range []string{"实现协作", "检查会话树", "检查恢复"} {
		if _, ok := tt.Find("会话 " + name); !ok {
			t.Fatal("search lost ancestor", name)
		}
	}
	items := a.sidebarSearchItems()
	for _, it := range items {
		if it.Title == "检查恢复" && it.Depth != 2 {
			t.Fatal("full-text search flattened the session ancestry")
		}
	}
	a.search = ""
	a.sessionCollapsed = nil
	publishFrame(tt)
	click(t, tt, "会话 检查会话树")
	if a.state.ActiveSession != "child" {
		t.Fatal("child cannot be selected independently")
	}
	path := filepath.Join("..", "..", "artifacts", "subagent-tree.png")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
	// Invalid persisted ancestry is repaired for display, with every row once.
	a.state.Sessions[0].ParentID = "grandchild"
	rows = a.sidebarRows()
	ids = nil
	for _, r := range rows {
		if r.Session != nil {
			ids = append(ids, r.Session.ID)
		}
	}
	if len(ids) != 3 {
		t.Fatalf("cycle hid sessions: %v", ids)
	}
}

func TestSessionTreeIconHoverAndAlignment(t *testing.T) {
	ui.TakeTurn(t)
	a, p, _ := navigationFixture(t)
	a.state.Theme = "light"
	now := time.Now()
	a.state.Sessions = []workspace.Session{
		{ID: "parent", ProjectID: p.ID, Cwd: p.Root, Name: "Parent", Agent: "CodeBuddy Code", Updated: now},
		{ID: "child", ParentID: "parent", ProjectID: p.ID, Cwd: p.Root, Name: "Child", Agent: "Codex", Updated: now},
		{ID: "leaf", ProjectID: p.ID, Cwd: p.Root, Name: "Leaf", Agent: "CodeBuddy Code", Updated: now.Add(-time.Minute)},
	}
	a.state.ActiveSession = "parent"
	tt := newTester(t, a.view, 1200, 800)
	tt.Advance(time.Second)
	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r
	}
	parent, leaf := bounds("Parent"), bounds("Leaf")
	if parent.X != leaf.X {
		t.Fatalf("branch and leaf names are misaligned: %v / %v", parent, leaf)
	}
	fold := bounds(Tf("Collapse subagents of %s", "Parent"))
	row := bounds(Tf("Session %s", "Parent"))
	if fold.X < row.X || fold.X+fold.W > parent.X {
		t.Fatalf("fold control is outside the row's icon slot: %v / %v", fold, row)
	}
	pixels := func() []byte {
		img := tt.Image()
		var out []byte
		for y := int(fold.Y); y < int(fold.Y+fold.H); y++ {
			for x := int(fold.X); x < int(fold.X+fold.W); x++ {
				p := img.RGBAAt(x, y)
				out = append(out, p.R, p.G, p.B, p.A)
			}
		}
		return out
	}
	idle := pixels()
	saveShot(t, tt, "session-icon-idle.png")
	// Hovering the title also reveals the fold control without moving text.
	tt.MoveTo(ui.Point{X: parent.X + parent.W/2, Y: parent.Y + parent.H/2})
	tt.Advance(time.Second)
	if bounds("Parent") != parent || bytes.Equal(idle, pixels()) {
		t.Fatal("row hover must replace the icon without shifting the title")
	}
	saveShot(t, tt, "session-icon-hover.png")
	tt.MoveTo(ui.Point{X: 1100, Y: 750})
	tt.Advance(time.Second)
	if !bytes.Equal(idle, pixels()) {
		t.Fatal("leaving the row did not restore the agent icon")
	}
	click(t, tt, Tf("Session %s", "Leaf"))
	click(t, tt, Tf("Collapse subagents of %s", "Parent"))
	tt.Advance(time.Second)
	if !a.sessionCollapsed["parent"] || a.state.ActiveSession != "leaf" {
		t.Fatal("clicking the icon must fold without selecting the parent")
	}
	if _, ok := tt.Find(Tf("Session %s", "Child")); ok {
		t.Fatal("collapsed child still visible")
	}
	saveShot(t, tt, "session-icon-collapsed.png")
	click(t, tt, Tf("Expand subagents of %s", "Parent"))
	tt.Advance(time.Second)
	if _, ok := tt.Find(Tf("Session %s", "Child")); !ok || a.state.ActiveSession != "leaf" {
		t.Fatal("expanding should restore the child and preserve selection")
	}
	click(t, tt, Tf("Session %s", "Parent"))
	if a.state.ActiveSession != "parent" || a.sessionCollapsed["parent"] {
		t.Fatal("clicking the title must select without folding")
	}
}

func TestSubagentFormRejectsStoppedParent(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.core = &hc.Client{}
	err := a.startSubagent(sessionForm{ParentID: "missing", Agent: "CodeBuddy Code", Prompt: "check"})
	a.core = nil
	if err == nil {
		t.Fatal("started an orphan")
	}
}

func TestCoreSubagentsAppearWithoutLabels(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires core and native terminals")
	}
	a, c := coreApp(t, t.TempDir())
	p := workspace.Project{ID: workspace.ID(), Name: "Subagents", Root: shellDir(t)}
	a.state.Projects, a.state.ActiveProject = []workspace.Project{p}, p.ID
	a.open[p.ID] = true
	go a.watchCore(c, a.coreLabels()[labelApp])
	tt := newTester(t, a.view, 1200, 700)
	a.createTerminal()
	root := a.state.ActiveSession
	waitUI(t, tt, func() bool { return a.live[root].Address != "" })
	parent := a.live[root].Address
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// The same CLI an agent calls: parentage comes from its environment,
	// without any Carrel labels or an explicit --parent flag.
	cmd := hc.Command(ctx, findHC(), "run", "--bg", "--json", "--no-notify", "--cwd", p.Root, "powershell.exe", "-NoProfile", "-Command", "Write-Output CARREL_CHILD_READY; [Console]::ReadLine()")
	cmd.Env = append(cmd.Environ(), "HC_TERMINAL_ID="+parent)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var child hc.Terminal
	if err := json.Unmarshal(out, &child); err != nil {
		t.Fatalf("hc run: %s: %v", out, err)
	}
	if child.Parent != parent {
		t.Fatalf("hc did not inherit caller: %+v", child)
	}
	t.Cleanup(func() { a.discard(c, child.Address, true) })
	var sid, tid string
	waitUI(t, tt, func() bool {
		for id, l := range a.live {
			if l.Address == child.Address {
				tid, sid = id, l.SessionID
				return sid != ""
			}
		}
		return false
	})
	if s := a.state.Session(sid); s == nil || s.ParentID != a.live[root].SessionID {
		t.Fatalf("child not linked: %+v", s)
	}
	waitUI(t, tt, func() bool { return strings.Contains(a.live[tid].Term.Text(), "CARREL_CHILD_READY") })
	a.selectSession(sid)
	if a.state.ActiveSession != tid {
		t.Fatal("child view failed")
	}
	finished, err := c.Run(ctx, hc.RunOptions{Parent: parent, NoNotify: true, Cwd: p.Root, Argv: []string{"cmd.exe", "/d", "/c", "echo CARREL_FINISHED_CHILD"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.discard(c, finished.Address, true) })
	var finishedID string
	waitUI(t, tt, func() bool {
		for id, l := range a.live {
			if l.Address == finished.Address && !l.Running {
				finishedID = id
				return true
			}
		}
		for id, tm := range a.coreFinished {
			if tm.Address == finished.Address {
				finishedID = id
				return true
			}
		}
		return false
	})
	a.selectSession(finishedID)
	t.Cleanup(func() {
		if t.Failed() {
			if l := a.live[finishedID]; l != nil {
				t.Logf("finished terminal running=%v lost=%v error=%s text=%q", l.Running, l.Lost, l.StartErr, l.Term.Text())
			}
		}
	})
	waitUI(t, tt, func() bool {
		l := a.live[finishedID]
		return l != nil && !l.Running && strings.Contains(l.Term.Text(), "CARREL_FINISHED_CHILD")
	})
	// Close/reopen the actual views while core keeps both programs running.
	a.shutdown()
	b, _ := coreApp(t, a.store.Dir)
	tt2 := newTester(t, b.view, 1200, 700)
	waitUI(t, tt2, func() bool {
		_, l := b.sessionTerminal(sid)
		return l != nil && l.Running && strings.Contains(l.Term.Text(), "CARREL_CHILD_READY")
	})
	if b.state.Session(sid).ParentID == "" {
		t.Fatal("restart lost lineage")
	}
	// Core owns the parent/child lifetime; no process-tree guessing in Carrel.
	if err := c.Kill(ctx, parent); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt2, func() bool { term, e := c.Get(ctx, child.Address); return e != nil || term.State != "live" })
}

func TestCoreBriefKeepsUserInstructions(t *testing.T) {
	ui.TakeTurn(t)
	d, _ := findAgentDef("CodeBuddy Code")
	got := launchBrief(d, []string{"cbc"}, "", nil, true)
	if len(got) != 2 || !strings.Contains(got[1], "hc --skill") || !strings.Contains(got[1], "Don't write memories") {
		t.Fatalf("brief: %q", got)
	}
	if got := launchBrief(d, []string{"cbc", "--append-system-prompt", "mine"}, "", nil, true); got != nil {
		t.Fatal("overrode user instructions")
	}
}

func BenchmarkSubagentTree1000Sessions(b *testing.B) {
	a := testApp(b)
	a.state.Projects = []workspace.Project{{ID: "p", Name: "tree"}}
	a.open["p"], a.showAll["p"] = true, true
	for i := range 1000 {
		parent := ""
		if i%10 != 0 {
			parent = fmt.Sprint(i / 10 * 10)
		}
		a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: fmt.Sprint(i), ParentID: parent, ProjectID: "p", Name: "worker", Agent: "CodeBuddy Code"})
	}
	a.sidebarRows()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		a.sidebarRows()
	}
}

// CBC smoke is opt-in: two real interactive CLI sessions, no changes to code
// or user configuration. Use the installed account and its default model.
func TestCBCSubagentInteractive(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_CBC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("set CARREL_TEST_CBC=1 and MYGO_GHOSTTY_VT")
	}
	a, c := coreApp(t, t.TempDir())
	p := workspace.Project{ID: workspace.ID(), Name: "CBC smoke", Root: shellDir(t)}
	// The real project dialog resolves Windows 8.3 aliases. Node writes the
	// long path in its transcript, while os.TempDir may return GAOGUA~1.
	p.Root, _ = filepath.EvalSymlinks(p.Root)
	a.state.Projects, a.state.ActiveProject = []workspace.Project{p}, p.ID
	a.open[p.ID] = true
	go a.watchCore(c, a.coreLabels()[labelApp])
	tt := newTester(t, a.view, 1400, 900)
	args := "--strict-mcp-config\n--tools\nRead"
	s, err := a.spawnAgentChild(p, "CodeBuddy Code", "CBC parent", "", args, "", "You are testing a terminal UI. Do not use tools, edit files, or delegate. Reply only with CARREL_ immediately followed by CBC_PARENT_OK.")
	if err != nil {
		t.Fatal(err)
	}
	a.state.ActiveSession = s.ID
	until := time.Now().Add(90 * time.Second)
	phase := "parent reply"
	trusted := map[string]bool{}
	wait := func(done func() bool) {
		t.Helper()
		for !done() && time.Now().Before(until) {
			publishFrame(tt)
			time.Sleep(40 * time.Millisecond)
			if l := a.live[a.state.ActiveSession]; l != nil && !trusted[a.state.ActiveSession] && strings.Contains(l.Term.Text(), "trust") && strings.Contains(l.Term.Text(), "folder") {
				// Only this test's temporary folder is authorized.
				l.Term.Send([]byte("\r"))
				trusted[a.state.ActiveSession] = true
			}
		}
		if !done() {
			t.Logf("phase=%s catalog=%d core=%s", phase, len(a.catalogRecords), a.coreErr)
			for _, s := range a.state.Sessions {
				t.Logf("session id=%s parent=%s external=%s source=%s", s.ID, s.ParentID, s.ExternalID, s.SourcePath)
			}
			for id, l := range a.live {
				t.Logf("live id=%s session=%s agent=%+v", id, l.SessionID, l.Detected)
			}
			t.Fatal("CBC smoke timed out")
		}
	}
	wait(func() bool {
		return strings.Contains(a.live[s.ID].Term.Text(), "CARREL_CBC_PARENT_OK") && a.live[s.ID].SessionID != ""
	})
	parentID := a.live[s.ID].SessionID
	a.newSubagentForm(parentID)
	a.sessionForm.Name, a.sessionForm.Args = "CBC child", args
	a.sessionForm.Prompt = "You are testing a terminal UI. Do not use tools, edit files or contact the parent. Reply only with CARREL_ immediately followed by CBC_CHILD_OK."
	a.createSession()
	if a.sessionForm.Error != "" {
		t.Fatal(a.sessionForm.Error)
	}
	child := a.state.ActiveSession
	if child == s.ID {
		t.Fatal("child did not launch")
	}
	phase = "child reply"
	wait(func() bool { return strings.Contains(a.live[child].Term.Text(), "CARREL_CBC_CHILD_OK") })
	term, err := c.Get(context.Background(), a.live[child].Address)
	if err != nil || term.Parent != a.live[s.ID].Address {
		t.Fatalf("CBC ancestry: %+v %v", term, err)
	}
	if a.state.Session(a.live[child].SessionID).ParentID != parentID {
		t.Fatal("CBC session not nested")
	}
	phase = "child process detection"
	wait(func() bool { return a.live[child].Detected.Name == "CodeBuddy Code" })
	// Read the real provider transcripts, then verify the placeholders bind
	// without duplicating or flattening the sessions in the sidebar.
	roots := agents.Roots{CodeBuddy: agents.DefaultRoots().CodeBuddy, Codex: t.TempDir(), Claude: t.TempDir()}
	cat := agents.New(roots, filepath.Join(a.store.Dir, "cbc-catalog.json"))
	go cat.Run(a.ctx, a.catalogRefresh, func(records []agents.Record) {
		a.post(func() { a.catalogRecords, a.catalogLoaded = records, true; a.mergeCatalog() })
	})
	phase = "Chat binding"
	wait(func() bool {
		p, ch := a.chatSource(s.ID), a.chatSource(child)
		return p != nil && ch != nil && p.SourcePath != "" && ch.SourcePath != "" && ch.ParentID == p.ID
	})
	parentID, childID := a.live[s.ID].SessionID, a.live[child].SessionID
	if len(a.state.Sessions) != 2 {
		t.Fatalf("duplicate CBC conversations: %+v", a.state.Sessions)
	}
	phase = "core labels"
	wait(func() bool {
		tm, e := c.Get(context.Background(), a.live[child].Address)
		return e == nil && tm.Labels[labelSession] == childID && tm.Labels[labelParent] == parentID
	})
	phase = "Chat follow-up"
	v := a.chatFor(child)
	v.terminal = false
	publishFrame(tt)
	if !a.sendChat(child, v, "Do not use tools. Reply only with CARREL_ immediately followed by CBC_FOLLOWUP_OK.") {
		t.Fatal("CBC child Chat rejected input")
	}
	wait(func() bool {
		return !v.sending && strings.Contains(a.live[child].Term.Text(), "CARREL_CBC_FOLLOWUP_OK")
	})
	a.shutdown()
	b, _ := coreApp(t, a.store.Dir)
	tt2 := newTester(t, b.view, 1400, 900)
	waitUI(t, tt2, func() bool {
		_, live := b.sessionTerminal(childID)
		return live != nil && strings.Contains(live.Term.Text(), "CARREL_CBC_FOLLOWUP_OK")
	})
	if b.state.Session(childID).ParentID != parentID || len(b.state.Sessions) != 2 {
		t.Fatal("CBC restart lost hierarchy or duplicated conversations")
	}
	t.Log("Two interactive CBC sessions replied; provider Chat binding and window restart preserved the tree")
}
