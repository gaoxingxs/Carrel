package desktop

import (
	"slices"
	"testing"
	"time"

	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestDeviceSidebarMergesMainCheckoutSortsByUpdatedAndSeparatesGeneral(t *testing.T) {
	mainKey := workspace.CheckoutKey("p1", "")
	wtKey := workspace.CheckoutKey("p1", "/repo-wt")
	genKey := workspace.CheckoutKey(workspace.GeneralProjectID, "")

	v := &deviceView{folded: map[string]bool{}, showAll: map[string]bool{}}
	v.applyDirectory(remote.DirectoryPage{
		Reset: true,
		Entries: []remote.DirectoryEntry{
			{Kind: "project", ID: "p1", Name: "Alpha", Path: "/repo"},
			{Kind: "checkout", ID: mainKey, Project: "p1", Name: "Alpha", Path: "/repo", Branch: "main"},
			{Kind: "checkout", ID: wtKey, Project: "p1", Name: "feat/x", Path: "/repo-wt", Branch: "feat/x"},
			{Kind: "session", ID: "s-old", Project: "p1", Checkout: mainKey, Name: "A older", State: "stopped", Updated: 100},
			{Kind: "session", ID: "s-new", Project: "p1", Checkout: mainKey, Name: "Z newer", State: "running", Updated: 300},
			{Kind: "session", ID: "s-wt", Project: "p1", Checkout: wtKey, Name: "Worktree session", State: "stopped", Updated: 200},
			{Kind: "project", ID: workspace.GeneralProjectID, Name: "General"},
			{Kind: "checkout", ID: genKey, Project: workspace.GeneralProjectID, Name: "General"},
			{Kind: "session", ID: "g-1", Project: workspace.GeneralProjectID, Checkout: genKey, Name: "Quick chat", State: "stopped", Updated: 400},
		},
	})

	// Main checkout must be merged into project row, not emitted as a duplicate row.
	for _, r := range v.rows {
		if r.entry.Kind == "checkout" && r.entry.ID == mainKey {
			t.Fatalf("main checkout was not merged into project row: %+v", v.rows)
		}
		if r.entry.Project == workspace.GeneralProjectID || r.entry.ID == workspace.GeneralProjectID {
			t.Fatalf("general project leaked into project rows: %+v", r)
		}
	}
	if v.projectCount != 1 {
		t.Fatalf("projectCount = %d, want 1", v.projectCount)
	}
	if len(v.rows) < 5 {
		t.Fatalf("unexpected row count: %+v", v.rows)
	}
	if v.rows[0].entry.Kind != "project" || v.rows[0].branch != "main" || !v.rows[0].active {
		t.Fatalf("project row missing merged branch/activity: %+v", v.rows[0])
	}

	// Sessions under main checkout must be sorted by Updated descending ("Z newer" before "A older").
	var mainSessionIDs []string
	for _, r := range v.rows {
		if r.entry.Kind == "session" && r.entry.Checkout == mainKey {
			mainSessionIDs = append(mainSessionIDs, r.entry.ID)
			if r.depth != 1 {
				t.Fatalf("main checkout session %s depth = %d, want 1", r.entry.ID, r.depth)
			}
		}
	}
	if !slices.Equal(mainSessionIDs, []string{"s-new", "s-old"}) {
		t.Fatalf("main sessions order = %v, want [s-new s-old]", mainSessionIDs)
	}

	// Running and General sections must be populated.
	if len(v.runningRows) != 1 || v.runningRows[0].ID != "s-new" {
		t.Fatalf("runningRows = %+v, want [s-new]", v.runningRows)
	}
	if len(v.generalRows) != 1 || v.generalRows[0].ID != "g-1" {
		t.Fatalf("generalRows = %+v, want [g-1]", v.generalRows)
	}

	// Client-side search filters both project rows and general rows.
	v.search = "quick"
	v.rebuildRows()
	if len(v.rows) != 0 || len(v.generalRows) != 1 || v.generalRows[0].ID != "g-1" {
		t.Fatalf("search filter mismatch: rows=%d general=%d", len(v.rows), len(v.generalRows))
	}
}

func TestSessionOperationResolvesGeneralProjectAndPrompt(t *testing.T) {
	a := testApp(t)
	op := remote.Operation{
		Action:   "create",
		Project:  workspace.GeneralProjectID,
		Checkout: workspace.CheckoutKey(workspace.GeneralProjectID, ""),
		Agent:    "Shell",
		Prompt:   "hello remote",
	}
	p, err := a.operationProject(op, workspace.Session{})
	if err != nil {
		t.Fatalf("operationProject(General) failed: %v", err)
	}
	if !workspace.IsGeneralProject(p.ID) || p.Root == "" {
		t.Fatalf("unexpected general project: %+v", p)
	}
	// Empty project on create should also default to General.
	p2, err := a.operationProject(remote.Operation{Action: "create", Agent: "Shell"}, workspace.Session{})
	if err != nil || !workspace.IsGeneralProject(p2.ID) {
		t.Fatalf("operationProject(empty) = %+v, %v", p2, err)
	}
	// Digest must stay unchanged when Prompt is omitted, and change when Prompt is set.
	base := remote.Operation{Action: "create", Project: "p", Checkout: "c", Agent: "Codex"}
	withPrompt := base
	withPrompt.Prompt = "fix tests"
	if base.Digest() == withPrompt.Digest() {
		t.Fatal("operation digest ignored prompt")
	}
}

func TestDeviceNewChatPromptAutoOpenAndReadinessReasons(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1100, 780)
	s, h := operationDeviceServer(t, "Alpha")
	pairDeviceUI(t, a, tt, s)
	v := a.deviceView()
	waitUI(t, tt, func() bool { return a.deviceCanOperate(v) })

	// Default landing when nothing is selected is the unified Remote New Conversation view.
	if !tt.HasText(Tf("Start a session on %s", "Alpha")) {
		t.Fatal("remote new conversation view missing on initial landing")
	}
	// Submit with an initial prompt.
	v.createPrompt = "inspect logs"
	publishFrame(tt)
	click(t, tt, T("Send"))
	waitUI(t, tt, func() bool { return h.count() == 1 && v.operation != nil && v.operation.state == "succeeded" })

	h.mu.Lock()
	got := h.ops[0]
	h.mu.Unlock()
	if got.Prompt != "inspect logs" || got.Agent != "Codex" {
		t.Fatalf("remote new chat op = %+v, want Prompt='inspect logs' Agent='Codex'", got)
	}
	if v.pendingOpenSession != "result" {
		t.Fatalf("pendingOpenSession = %q, want result", v.pendingOpenSession)
	}
	// When the created session arrives in the directory, it auto-opens immediately.
	v.applyDirectory(remote.DirectoryPage{
		Entries: []remote.DirectoryEntry{{Kind: "session", ID: "result", Project: "project", Checkout: "checkout", Name: "New Codex", Agent: "Codex", State: "running"}},
	})
	a.tryOpenPendingDeviceSession(v)
	if v.session != "result" || v.newChatOpen || v.pendingOpenSession != "" {
		t.Fatalf("auto-open failed: session=%q newChat=%v pending=%q", v.session, v.newChatOpen, v.pendingOpenSession)
	}

	// Verify explicit block reason when watch-only.
	s.SetRole(s.Devices()[0].ID, remote.RoleWatch)
	waitUI(t, tt, func() bool { return v.role == remote.RoleWatch })
	if reason := a.deviceOperateBlockReason(v); reason != T("Watch only") {
		t.Fatalf("block reason = %q, want %q", reason, T("Watch only"))
	}
	// Suppress unused import warning on time if needed.
	_ = time.Second
}
