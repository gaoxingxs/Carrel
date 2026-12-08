package desktop

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// testPNG is a w×h picture: a diagonal gradient, so that a screenshot shows
// where it lies and how it is scaled.
func testPNG(t testing.TB, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(60 + 140*x/w), uint8(90 + 100*y/h), 220, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// quietTerminal is a terminal with nothing behind it.
func quietTerminal(t testing.TB) *terminal.Terminal {
	t.Helper()
	term, err := terminal.New(terminal.Options{Conn: &historyConn{done: make(chan struct{})}, NoBlink: true, Theme: terminalTheme()})
	if err != nil {
		t.Fatal(err)
	}
	return term
}

func saveShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	path := filepath.Join("..", "..", "artifacts", name)
	_ = os.MkdirAll(filepath.Dir(path), 0700)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestPictureLinkOpensInTheViewerAndZooms(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: "p", Name: "carrel", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	path := filepath.Join(p.Root, "shot.png")
	if err := os.WriteFile(path, testPNG(t, 1600, 1000), 0600); err != nil {
		t.Fatal(err)
	}
	var opened []string
	defer func(f func(string) error) { openSystem = f }(openSystem)
	openSystem = func(path string) error { opened = append(opened, path); return nil }

	tt := newTester(t, a.view, 1440, 900)
	a.openTarget(targetOf(path, 0, 0))
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview.Doc.pic != nil })
	if len(opened) > 0 {
		t.Fatal("the picture opened with the system", opened)
	}
	if len(a.fileTabs) != 1 {
		t.Fatal("the picture has no tab")
	}
	pic := a.preview.Doc.pic
	for range 3 {
		publishFrame(tt)
	}
	if pic.zoom.fit <= 0 || pic.zoom.fit >= 1 || pic.zoom.scale != 0 {
		t.Fatalf("not fitted: fit %v scale %v", pic.zoom.fit, pic.zoom.scale)
	}
	if !tt.HasText("1600 × 1000 · ") {
		t.Error("the header does not say the picture's size")
	}
	if !pic.released {
		t.Error("the decoded pixels stayed after the picture showed")
	}
	tt.Advance(time.Second)
	saveShot(t, tt, "image-viewer.png")

	click(t, tt, T("Actual size"))
	if pic.zoom.shown() != 1 {
		t.Fatalf("actual size shows at %v", pic.zoom.shown())
	}
	tt.Advance(time.Second)
	click(t, tt, T("Fit"))
	if pic.zoom.scale != 0 {
		t.Fatal("fit kept the zoom")
	}
	stage, _ := tt.Find(T("Zoom in"))
	tt.Wheel(ui.Point{X: stage.X, Y: stage.Y - 200}, 0, -1, false, 0)
	publishFrame(tt)
	if pic.zoom.scale <= pic.zoom.fit {
		t.Fatal("the wheel did not zoom in")
	}
	tt.Advance(time.Second)
	saveShot(t, tt, "image-viewer-zoomed.png")
}

func TestChatShowsImagesInlineAndInALightbox(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: "p", Name: "Carrel", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	if err := os.WriteFile(filepath.Join(p.Root, "after.png"), testPNG(t, 1280, 720), 0600); err != nil {
		t.Fatal(err)
	}
	pasted := base64.StdEncoding.EncodeToString(testPNG(t, 900, 600))
	var data strings.Builder
	for _, m := range []map[string]any{
		{"type": "user", "uuid": "u1", "message": map[string]any{"role": "user", "content": []map[string]any{
			{"type": "text", "text": "The sidebar looks off here"},
			{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": pasted}},
		}}},
		{"type": "assistant", "uuid": "a1", "message": map[string]any{"content": []map[string]any{{"type": "text", "text": "Fixed the spacing. The new screenshot is `after.png`, and https://example.com/remote.png is not local."}}}},
		{"type": "user", "uuid": "u2", "message": map[string]any{"content": "Thanks"}},
	} {
		b, _ := json.Marshal(m)
		data.Write(b)
		data.WriteByte('\n')
	}
	transcript := filepath.Join(t.TempDir(), "conversation.jsonl")
	if err := os.WriteFile(transcript, []byte(data.String()), 0600); err != nil {
		t.Fatal(err)
	}
	s := workspace.Session{ID: "session", ProjectID: p.ID, Agent: "Claude Code", Name: "Screenshots", SourcePath: transcript, Cwd: p.Root}
	a.state.Sessions = []workspace.Session{s}
	s.ID = "terminal"
	a.terminals = []workspace.Session{s}
	a.state.ActiveSession = s.ID
	a.live[s.ID] = &liveSession{Term: quietTerminal(t), Running: true, History: true, SessionID: "session"}

	tt := newTester(t, a.view, 1440, 900)
	waitUI(t, tt, func() bool {
		_, pasted := tt.Find(T("Image"))
		_, named := tt.Find("after.png")
		v := a.chats[s.ID]
		return pasted && named && v != nil && len(v.thumbs) == 2 && v.thumbs["u1:1"] != nil && v.thumbs["u1:1"].src != nil
	})
	v := a.chats[s.ID]
	for _, k := range []string{"u1:1", filepath.Join(p.Root, "after.png")} {
		th := v.thumbs[k]
		if th == nil {
			t.Fatalf("thumbnail missing for %q: %v", k, v.thumbs)
		}
		waitUI(t, tt, func() bool { return th.src != nil })
		if w, h := ui.ImageSize(th.src); max(w, h) > thumbEdge {
			t.Errorf("%s: thumbnail kept %v×%v", k, w, h)
		}
	}
	if len(v.thumbs) != 2 {
		t.Fatal("a remote image was taken for a file", len(v.thumbs))
	}
	tt.Advance(time.Second)
	saveShot(t, tt, "chat-images.png")

	click(t, tt, "after.png")
	if a.lightbox == nil {
		t.Fatal("the image did not open over the window")
	}
	waitUI(t, tt, func() bool { return a.lightbox.full != nil })
	if a.lightbox.w != 1280 || a.lightbox.h != 720 {
		t.Fatalf("the lightbox shows %v×%v", a.lightbox.w, a.lightbox.h)
	}
	tt.Advance(time.Second)
	saveShot(t, tt, "chat-lightbox.png")
	click(t, tt, T("Close"))
	tt.Advance(time.Second)
	if a.lightbox != nil {
		t.Fatal("the lightbox stayed")
	}
	// A click beside the picture closes it too.
	click(t, tt, "after.png")
	tt.Advance(time.Second)
	tt.ClickAt(ui.Point{X: 20, Y: 450})
	tt.Advance(time.Second)
	if a.lightbox != nil {
		t.Fatal("a click beside the picture left it open")
	}
}

func TestFoldedWorktreeShowsWhatItsAgentsDo(t *testing.T) {
	ui.TakeTurn(t)
	a, p, w := navigationFixture(t)
	a.open[p.ID] = true
	a.state.Sessions = []workspace.Session{{ID: "linked-session", ProjectID: p.ID, Cwd: w.Path, Agent: "Claude Code", Name: "调整工作树导航", Updated: time.Now()}}
	a.terminals = []workspace.Session{{ID: "t1", ProjectID: p.ID, Cwd: w.Path, Agent: "Claude Code", Name: "调整工作树导航"}}
	l := &liveSession{Term: quietTerminal(t), Running: true, SessionID: "linked-session"}
	a.live["t1"] = l
	a.setStatus("t1", l, agentStatus{State: "working"})
	tt := newTester(t, a.view, 1440, 900)
	working := Tf("%d working", 1)
	if _, ok := tt.Find(working); ok {
		t.Fatal("an open worktree repeats its sessions' state")
	}
	click(t, tt, Tf("Collapse worktree %s", w.Branch))
	tt.Advance(time.Second)
	if _, ok := tt.Find(working); !ok {
		t.Fatal("the folded worktree hides that its agent works")
	}
	a.setStatus("t1", l, agentStatus{State: "blocked", Kind: "question"})
	publishFrame(tt)
	if _, ok := tt.Find(Tf("%d waiting", 1)); !ok {
		t.Fatal("the folded worktree hides that its agent waits")
	}
	tt.Advance(time.Second)
	saveShot(t, tt, "worktree-folded-activity.png")
}

func TestChatPicturesFindsLocalImageNames(t *testing.T) {
	ui.TakeTurn(t)
	dir := t.TempDir()
	for _, name := range []string{"a.png", "b.JPG", "c d.png", "x.svg"} {
		_ = os.WriteFile(filepath.Join(dir, name), testPNG(t, 4, 3), 0600)
	}
	_ = os.WriteFile(filepath.Join(dir, "x.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"/>`), 0600)
	text := "See `a.png`, [b](b.JPG) and " + filepath.Join(dir, "a.png") + ". ![inline](x.svg) is Markdown's; " +
		"x.svg. https://example.com/a.png, missing.png, .png, a.pngs, file:///" + filepath.ToSlash(filepath.Join(dir, "b.JPG"))
	got := chatPictures(text, []string{dir})
	var names []string
	for _, p := range got {
		names = append(names, filepath.Base(p.path))
	}
	if strings.Join(names, ",") != "a.png,b.JPG,x.svg" {
		t.Fatalf("found %v", names)
	}
	if got[0].w != 4 || got[0].h != 3 || got[2].w != 40 || got[2].h != 20 {
		t.Errorf("sizes %v×%v, %v×%v", got[0].w, got[0].h, got[2].w, got[2].h)
	}
}
