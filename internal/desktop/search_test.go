package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/conversationsearch"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func writeSearchMessage(t testing.TB, path, id, role, text string) {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": role, "uuid": id, "message": map[string]any{"content": text}})
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write(append(b, '\n'))
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
}

func TestChatFullSearchInlineHighlightAndTools(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 2)
	path := a.state.Sessions[0].SourcePath
	writeSearchMessage(t, path, "deep", "assistant", strings.Repeat("长正文。", 4000)+"针尖一处，再来针尖二处。")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"type":"assistant","uuid":"call","message":{"content":[{"type":"tool_use","id":"tool-id","name":"exec","input":{"cmd":"read"}}]}}` + "\n" + `{"type":"user","uuid":"result","message":{"content":[{"type":"tool_result","tool_use_id":"tool-id","content":"工具针尖结果"}]}}` + "\n")
	f.Close()
	tt := newTester(t, a.view, 1440, 900)
	v := waitChat(t, a, id, tt, 2)
	tt.Key(ui.Cmd, ui.KeyF)
	publishFrame(tt)
	field, ok := tt.AccessByRole(ui.RoleTextField, T("Search messages"))
	if !ok || field.Bounds.Y > 240 {
		t.Fatalf("search not inline at top: %+v", field)
	}
	tt.Type("针尖")
	publishFrame(tt)
	waitUI(t, tt, func() bool {
		return !v.find.search.busy && len(v.find.search.result.Hits) == 3 && v.find.focusHit != nil
	})
	waitUI(t, tt, func() bool { _, ok := v.bodies["deep:0"]; return ok })
	tt.Advance(time.Second)
	if !tt.HasText("针尖一处") {
		t.Fatal("deep match still hidden")
	}
	image := tt.Image()
	pixels := 0
	for y := 120; y < 700; y++ {
		for x := 350; x < 1100; x++ {
			r, g, b, _ := image.At(x, y).RGBA()
			if r > g && g > b*12/10 {
				pixels++
			}
		}
	}
	if pixels < 10 {
		t.Fatal("no painted highlight", pixels)
	}
	saveShot(t, tt, "search-chat.png")
	tt.Key(0, ui.KeyEnter)
	publishFrame(tt)
	if v.find.selected != 1 {
		t.Fatal("Enter did not move to next occurrence")
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	if v.find.selected != 0 {
		t.Fatal("Shift Enter did not move back")
	}
	click(t, tt, T("Next match"))
	click(t, tt, T("Next match"))
	tt.Advance(time.Second)
	waitUI(t, tt, func() bool { _, ok := v.bodies["result:0"]; return ok })
	if !v.open["call:0"] || !v.open["out:call:0"] {
		t.Fatal("tool output remained folded")
	}
	if typedInput(conn) != "" {
		t.Fatal("search sent bytes to agent")
	}
	tt.Key(0, ui.KeyEscape)
	publishFrame(tt)
	if v.outline || v.find.search.busy {
		t.Fatal("search did not close")
	}
}

func TestGlobalContentSearchScopeAndJump(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 1)
	p := workspace.Project{ID: "other", Name: "另一个项目", Root: t.TempDir()}
	a.state.Projects = append(a.state.Projects, p)
	path := filepath.Join(p.Root, "history.jsonl")
	writeSearchMessage(t, path, "historical", "assistant", strings.Repeat("上下文", 700)+"跨项目唯一内容")
	a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: "other-session", ProjectID: p.ID, Name: "历史记录", Agent: "Claude Code", SourcePath: path, Cwd: p.Root})
	tt := newTester(t, a.view, 1440, 900)
	waitChat(t, a, id, tt, 1)
	a.searchOpen = true
	a.search = "跨项目唯一内容"
	publishFrame(tt)
	waitUI(t, tt, func() bool { return !a.sideSearch.busy && len(a.sideSearch.result.Hits) == 1 })
	saveShot(t, tt, "search-sidebar.png")
	click(t, tt, T("Current project"))
	publishFrame(tt)
	waitUI(t, tt, func() bool { return !a.sideSearch.busy && len(a.sideSearch.result.Hits) == 0 })
	click(t, tt, T("All projects"))
	publishFrame(tt)
	waitUI(t, tt, func() bool { return !a.sideSearch.busy && len(a.sideSearch.result.Hits) == 1 })
	click(t, tt, "历史记录")
	waitUI(t, tt, func() bool {
		v := a.chats["other-session"]
		return v != nil && len(v.refs) > 0 && v.find.focusHit != nil && !v.find.reveal
	})
	v := a.chats["other-session"]
	waitUI(t, tt, func() bool { return tt.HasText("跨项目唯一内容") })
	if v.terminal || v.query != "跨项目唯一内容" || v.find.focusHit.Start < 320 || a.state.ActiveProject != p.ID {
		t.Fatal("content jump lost target")
	}
	for _, l := range a.live {
		if l.Running && l.SessionID == "other-session" {
			t.Fatal("search started an agent")
		}
	}
	a.search = ""
	publishFrame(tt)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("跨项目唯一内容")
	publishFrame(tt)
	waitUI(t, tt, func() bool { return !a.palette.search.busy && len(a.palette.search.result.Hits) == 1 })
	if len(a.paletteRows()) != 1 || a.paletteRows()[0].Hit == nil {
		t.Fatal("palette omitted content")
	}
	tt.Advance(6 * time.Second)
	saveShot(t, tt, "search-palette.png")
	tt.Key(0, ui.KeyEnter)
	publishFrame(tt)
	if a.palette.Open || a.state.ActiveSession != "other-session" {
		t.Fatal("palette failed to open match")
	}
}

func TestSearchCancelsStaleQueriesAndRefreshes(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 1)
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 1)
	v.showAnchors()
	v.query = "Navigation"
	publishFrame(tt)
	for _, q := range []string{"stale", "不存在", "position"} {
		v.query = q
		v.find.dirty = true
		publishFrame(tt)
	}
	waitUI(t, tt, func() bool { return !v.find.search.busy && len(v.find.search.result.Hits) == 1 })
	if v.find.search.query != "position" {
		t.Fatal("stale query replaced current result")
	}
	before := a.searchIndex.BytesRead.Load()
	writeSearchMessage(t, v.path, "append-search", "assistant", "position appended")
	waitUI(t, tt, func() bool { return !v.find.search.busy && len(v.find.search.result.Hits) == 2 })
	if a.searchIndex.BytesRead.Load()-before > 300 {
		t.Fatal("append reread history")
	}
	v.closeSearch()
	publishFrame(tt)
	serial := v.find.search.serial
	writeSearchMessage(t, v.path, "idle-search", "assistant", "position after close")
	waitUI(t, tt, func() bool { return len(v.refs) == 4 })
	if v.find.search.serial != serial {
		t.Fatal("closed search still runs")
	}
}

func TestSidebarSearchProjectsFirstAndBrowse(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.Projects = []workspace.Project{
		{ID: "first", Name: "Carrel 主项目", Root: t.TempDir()},
		{ID: "second", Name: "Carrel 空项目", Root: t.TempDir()},
		{ID: "other", Name: "其他项目", Root: t.TempDir()},
	}
	a.state.ActiveProject = "first"
	for i := range 12 {
		a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: fmt.Sprint(i), ProjectID: "first", Name: fmt.Sprintf("会话 %02d", i), Agent: "Codex", Updated: time.Now().Add(-time.Duration(i) * time.Minute)})
	}
	a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: "other-session", ProjectID: "other", Name: "检查 Carrel", Agent: "Codex"})
	a.search, a.searchOpen = "carrel", true
	tt := newTester(t, a.view, 1440, 900)
	publishFrame(tt)
	a.sideSearch.result.Hits = []conversationsearch.Hit{{Source: "0", Snippet: "正文中提到了 Carrel"}}
	a.sideSearch.version++
	publishFrame(tt)
	items := a.sidebarSearchItems()
	if len(items) != 10 || items[0].Title != "Carrel 主项目" || items[1].Title != "Carrel 空项目" || items[8].Icon != "down" || items[9].Hit == nil {
		t.Fatalf("projects must precede bounded sessions and content: %+v", items)
	}
	if _, ok := tt.Find(Tf("Project %s", "Carrel 空项目")); !ok {
		t.Fatal("matching empty project is not visible before session/content results")
	}
	if _, ok := tt.Find(Tf("Project %s", "其他项目")); ok {
		t.Fatal("a session match was misrepresented as a matching project")
	}
	if allocs := testing.AllocsPerRun(100, func() { a.sidebarSearchItems() }); allocs != 0 {
		t.Fatalf("unchanged search rows allocate per frame: %g", allocs)
	}
	saveShot(t, tt, "search-projects-first.png")
	click(t, tt, Tf("Show more · %d", 7))
	items = a.sidebarSearchItems()
	if len(items) != 16 || items[len(items)-1].Hit == nil {
		t.Fatal("expanding sessions lost or mixed result groups")
	}
	click(t, tt, T("Current project"))
	publishFrame(tt)
	if !a.sideSearch.currentProject || a.sidebarSearchItems()[0].Title != "Carrel 主项目" {
		t.Fatal("current-project scope not applied")
	}
	for _, it := range a.sidebarSearchItems() {
		if it.Title == "Carrel 空项目" || it.Title == "检查 Carrel" {
			t.Fatal("scope leaked another project")
		}
	}
	click(t, tt, T("All projects"))
	publishFrame(tt)
	if a.sideSearch.currentProject || a.sideSearch.showNames {
		t.Fatal("scope switch did not reset bounded results")
	}
	click(t, tt, Tf("Project %s", "Carrel 空项目"))
	publishFrame(tt)
	if a.state.ActiveProject != "second" || a.search != "" || a.searchOpen || !a.open["second"] {
		t.Fatal("choosing a project did not return to its normal navigation")
	}
	// Keyboard selection uses the same project-first order and browse action.
	click(t, tt, T("Search projects and conversations"))
	tt.Type("carrel")
	publishFrame(tt)
	tt.Key(0, ui.KeyEnter)
	publishFrame(tt)
	if a.state.ActiveProject != "first" || a.search != "" || a.searchOpen {
		t.Fatal("Enter did not open the first matching project")
	}
}

func BenchmarkSidebarSearchFrame(b *testing.B) {
	a := testApp(b)
	root := b.TempDir()
	now := time.Now()
	for i := range 100 {
		p := workspace.Project{ID: fmt.Sprint(i), Name: fmt.Sprintf("Carrel %03d", i), Root: root}
		a.state.Projects = append(a.state.Projects, p)
		for j := range 100 {
			a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: fmt.Sprintf("%d-%d", i, j), ProjectID: p.ID, Name: fmt.Sprintf("会话 %03d", j), Agent: "Codex", Updated: now})
		}
	}
	a.search, a.searchOpen = "carrel", true
	tt := newTester(b, a.view, 1440, 900)
	tt.Advance(time.Second)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tt.Frame()
	}
}

func BenchmarkSearchResultsFrame(b *testing.B) {
	a, id, _ := chatFixture(b, 10000)
	tt := newTester(b, a.view, 1440, 900)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		v := a.chats[id]
		if v != nil && len(v.users) == 10000 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	v := a.chats[id]
	if v == nil || len(v.users) != 10000 {
		b.Fatal("chat not indexed")
	}
	v.showAnchors()
	v.query = "Navigation"
	tt.Frame()
	deadline = time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !v.find.search.busy && len(v.find.search.result.Hits) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(v.find.search.result.Hits) == 0 {
		b.Fatal(fmt.Sprint(v.find.search.err))
	}
	tt.Advance(time.Second)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tt.Frame()
	}
}
