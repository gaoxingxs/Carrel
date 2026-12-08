package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestAgentCardOmitsWorkingDirectorySuffix(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	usePalette(false)
	t.Cleanup(func() { usePalette(true) })
	theme := makeTheme(uiFont)
	const topic = "查找会话内容的搜索方法"
	cwd := filepath.Join(t.TempDir(), "f120084d8b8bc65d55ba5e69b4015cbc")
	a.state.Projects = []workspace.Project{{ID: "p", Name: "agentdesk", Root: cwd}}
	a.state.Sessions = []workspace.Session{{ID: "s", ProjectID: "p", Name: topic, Agent: "Codex", Cwd: cwd}}
	a.terminals = []workspace.Session{{ID: "t", ProjectID: "p", Agent: "Codex", Cwd: cwd}}
	a.live["t"] = &liveSession{Running: true, SessionID: "s", title: topic + " | " + filepath.Base(cwd), Status: agentStatus{State: "working"}, Created: time.Now().Add(-21 * time.Minute)}
	t.Cleanup(func() { clear(a.live) })
	cards := a.agentCards()
	if len(cards) != 1 || cards[0].Name != topic || cards[0].Title != "" {
		t.Fatalf("directory suffix became a duplicate preview: %+v", cards)
	}
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(theme)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(bg)).Children(func() { a.overviewView() })
	}, 430, 240)
	tt.Advance(time.Second)
	if tt.HasText(filepath.Base(cwd)) || !tt.HasText(T("Working")) {
		t.Fatal("board shows directory metadata instead of status")
	}
	if dir := os.Getenv("CARREL_CARD_SHOTS"); dir != "" {
		shot(t, tt, filepath.Join(dir, "board-title.png"))
	}
	// Terminal titles never substitute for observed work; requests for
	// attention still appear even before a transcript is available.
	a.live["t"].title = "检查搜索索引 | " + filepath.Base(cwd)
	if got := a.agentCards()[0].Title; got != "" {
		t.Fatalf("terminal title used as activity: %q", got)
	}
	a.live["t"].Status = agentStatus{State: "blocked", Kind: "permission", Msg: "允许更新索引？"}
	publishFrame(tt)
	if !tt.HasText("允许更新索引？") || tt.HasText("检查搜索索引") {
		t.Fatal("title replaced a request for attention")
	}
}

func TestAgentCardsFollowTheirOwnCheckout(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	t.Cleanup(func() { clear(a.live) })
	root, linked, extra := t.TempDir(), t.TempDir(), t.TempDir()
	p := workspace.Project{ID: "p", Name: "agentdesk", Root: root, Extra: []string{extra}, Worktree: linked}
	a.state.Projects = []workspace.Project{p}
	a.state.Worktrees = []workspace.Worktree{{ProjectID: p.ID, Path: linked, Branch: "fix/chat"}}
	a.mainBranches = map[string]string{p.ID: "main"}
	for _, test := range []struct{ name, cwd, branch string }{
		{"main", filepath.Join(root, "internal"), "main"},
		{"linked", filepath.Join(linked, "internal"), "fix/chat"},
		{"extra", extra, ""},
	} {
		a.terminals = append(a.terminals, workspace.Session{ID: test.name, ProjectID: p.ID, Agent: "Codex", Cwd: root})
		a.live[test.name] = &liveSession{Running: true, Detected: agentproc.Agent{Name: "Codex", Cwd: test.cwd}}
		for _, card := range a.agentCards() {
			if card.ID == test.name && (card.Project != p.Name || card.Branch != test.branch) {
				t.Fatalf("%s: project=%q branch=%q, want %q", test.name, card.Project, card.Branch, test.branch)
			}
		}
	}
}

func TestAgentCardKeepsTwoLinePreviewAboveFooter(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	t.Cleanup(func() { useTextSize(defaultTextSize); usePalette(true) })
	usePalette(false)
	for _, size := range uiTextSizes {
		for _, width := range []float32{260, 320} {
			t.Run(fmt.Sprintf("size%g/width%g", size, width), func(t *testing.T) {
				useTextSize(size)
				theme := makeTheme(uiFont)
				card := agentCard{ID: "preview", Name: "查找会话内容的搜索方法", Agent: "Codex", Project: "agentdesk",
					Branch: "fix/codex-chat-session-discovery", Title: "检查多终端的会话关联，定位消息来源并更新聊天视图显示", Since: time.Now().Add(-21 * time.Minute), Status: agentStatus{State: "working"}}
				tt := newTester(t, func() {
					c := ui.Current()
					c.SetTheme(theme)
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(bg), s.Gap(16)).Children(func() {
						ui.Box().Style(s.Columns(s.Repeat(1, s.Fr(1))), s.Width(width)).Children(func() { modelSection(func() agentCard { return card }, func() { a.agentCardView(card) }) })
						// Measure the same two lines without the card's vertical constraint.
						ui.Text(card.Title).Label("unconstrained-preview").Style(s.FontSize(textBody), s.MaxLines(2), s.Width(width-30))
					})
				}, float32(int(width)), 260)
				tt.Advance(time.Second)
				if dir := os.Getenv("CARREL_CARD_SHOTS"); dir != "" && size == 14 && width == 260 {
					shot(t, tt, filepath.Join(dir, "card-two-lines.png"))
				}
				preview, ok := tt.Find(card.Title)
				natural, naturalOK := tt.Find("unconstrained-preview")
				foot, footOK := tt.Find(humanTime(card.Since))
				bounds, cardOK := tt.Find(Tf("Agent %s", card.Name))
				if !ok || !naturalOK || !footOK || !cardOK {
					t.Fatal("card content missing")
				}
				if preview.H+.5 < natural.H || preview.Y+natural.H+6 > foot.Y || foot.Y+foot.H > bounds.Y+bounds.H-10 {
					t.Fatalf("preview crowds footer: preview=%+v natural=%+v foot=%+v card=%+v", preview, natural, foot, bounds)
				}
				project, projectOK := tt.Find(card.Project)
				branch, branchOK := tt.Find(card.Branch)
				if tt.HasText(card.Agent) || !projectOK || !branchOK || branch.X < project.X+project.W || branch.X+branch.W > bounds.X+bounds.W-10 {
					t.Fatalf("card metadata missing or overlapping: project=%+v branch=%+v card=%+v", project, branch, bounds)
				}
				// No activity, one line and two lines occupy the same space,
				// including a lone card with no taller neighbor to stretch it.
				originalTitle := card.Title
				for _, title := range []string{"", "正在检查", originalTitle} {
					card.Title = title
					publishFrame(tt)
					tt.Advance(time.Second)
					nextFoot, footOK := tt.Find(humanTime(card.Since))
					nextCard, cardOK := tt.Find(Tf("Agent %s", card.Name))
					if !footOK || !cardOK || nextFoot.Y != foot.Y || nextCard.H != bounds.H {
						t.Fatalf("footer moved for activity %q: before=%+v after=%+v card=%+v", title, foot, nextFoot, nextCard)
					}
					if tt.HasText(T("No activity yet")) != (title == "") {
						t.Fatalf("empty activity placeholder incorrect for %q", title)
					}
					if dir := os.Getenv("CARREL_CARD_SHOTS"); dir != "" && title == "" && size == 14 && width == 260 {
						shot(t, tt, filepath.Join(dir, "card-empty.png"))
					}
				}
				// A quiet or acknowledged status has no mark; its time starts
				// at the preview's left edge instead of an empty icon column.
				for _, state := range []agentStatus{{}, {State: "done", Seen: true}} {
					card.Status = state
					publishFrame(tt)
					tt.Advance(time.Second)
					foot, _ := tt.Find(humanTime(card.Since))
					if foot.X != preview.X {
						t.Fatalf("time is indented without a status mark: time=%+v preview=%+v", foot, preview)
					}
				}
				if dir := os.Getenv("CARREL_CARD_SHOTS"); dir != "" && size == 14 && width == 260 {
					shot(t, tt, filepath.Join(dir, "card-no-indicator.png"))
				}
			})
		}
	}
}
