package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestFoldingRowsCollapseAndReverse(t *testing.T) {
	ui.TakeTurn(t)
	rows := []string{"folder", "file", "next"}
	var state listView
	var model *viewModel
	tt := newTester(t, func() {
		model = currentModel()
		foldingList("tree", &state, func() []string { return rows }, func(s string) any { return s }, func(string) float32 { return 30 }, func(s string) { ui.Text(s).Label(s) })
	}, 300, 300)
	before, _ := tt.Find("next")
	rows = []string{"folder", "next"}
	model.publish()
	publishFrame(tt)
	tt.Advance(90 * time.Millisecond)
	middle, _ := tt.Find("next")
	if middle.Y >= before.Y || middle.Y <= before.Y-30 {
		t.Fatalf("no intermediate collapse: %v -> %v", before, middle)
	}
	rows = []string{"folder", "file", "next"}
	model.publish()
	publishFrame(tt)
	tt.Advance(time.Second)
	after, _ := tt.Find("next")
	if after.Y != before.Y {
		t.Fatalf("reopening did not restore rows: %v", after)
	}
	rows = []string{"folder", "next"}
	model.publish()
	publishFrame(tt)
	tt.Advance(time.Second)
	if tt.HasText("file") {
		t.Fatal("closed row retained")
	}
	if tt.FrameRequested() {
		t.Fatal("idle folding list keeps redrawing")
	}
}

func TestRenameMouseSelectionPaint(t *testing.T) {
	ui.TakeTurn(t)
	for _, theme := range []string{"dark", "light"} {
		for _, file := range []bool{false, true} {
			t.Run(theme+map[bool]string{true: "/file", false: "/session"}[file], func(t *testing.T) {
				a := testApp(t)
				a.state.Theme = theme
				label := T("New name")
				if file {
					a.fileForm = fileForm{Open: true, Mode: entryRename, Name: "remote.go"}
					label = T("Name")
				} else {
					a.renameOpen = true
					a.renameText = "remote session"
				}
				tt := newTester(t, a.view, 900, 700)
				tt.Advance(time.Second)
				r, ok := tt.Find(label)
				if !ok {
					t.Fatal("input missing")
				}
				// Collapse autofocus selection, then let focus/hover paint settle.
				tt.ClickAt(ui.Point{X: r.X + 9, Y: r.Y + r.H/2})
				tt.Advance(time.Second)
				before := tt.Image()
				tt.Press(ui.Point{X: r.X + 9, Y: r.Y + r.H/2}, 0)
				tt.MoveTo(ui.Point{X: r.X + r.W - 10, Y: r.Y + r.H/2})
				tt.Release(ui.Point{X: r.X + r.W - 10, Y: r.Y + r.H/2})
				tt.Key(ui.Cmd, ui.KeyC)
				want := a.renameText
				if file {
					want = a.fileForm.Name
				}
				if got := tt.Clipboard(); got != want {
					t.Fatalf("mouse selection copied %q, want %q", got, want)
				}
				img := tt.Image()
				pixels := 0
				for y := int(r.Y) + 4; y < int(r.Y+r.H)-4; y++ {
					for x := int(r.X) + 4; x < int(r.X+r.W)-4; x++ {
						p := img.RGBAAt(x, y)
						q := before.RGBAAt(x, y)
						// A visible fill must change more than a caret's pixels.
						// Its hue depends on the palette and native theme.
						dr, dg, db := int(p.R)-int(q.R), int(p.G)-int(q.G), int(p.B)-int(q.B)
						if max(dr, -dr, dg, -dg, db, -db) > 12 {
							pixels++
						}
					}
				}
				if pixels < 100 {
					saveShot(t, tt, "selection-"+theme+map[bool]string{true: "-file", false: "-session"}[file]+".png")
					t.Fatalf("mouse selection has no visible highlight: %d", pixels)
				}
			})
		}
	}
}

func TestGraphMergeCurvePaint(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.graph = gitrepo.Layout([]gitrepo.Commit{
		{Hash: "merge", Short: "a1b2c3d", Subject: "Merge feature/remote", Refs: "HEAD -> main", Parents: []string{"main", "feature"}},
		{Hash: "main", Short: "b2c3d4e", Subject: "Main branch work", Parents: []string{"base"}},
		{Hash: "feature", Short: "c3d4e5f", Subject: "Remote access", Refs: "feature/remote", Parents: []string{"base"}},
		{Hash: "base", Short: "d4e5f6a", Subject: "Initial commit"},
	})
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(a.theme)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(bgSide)).Children(func() { a.graphView() })
	}, 400, 360)
	tt.Advance(time.Second)
	img := tt.Image()
	row, ok := tt.AccessByRole(ui.RoleButton, Tf("Commit %s", "Merge feature/remote"))
	if !ok {
		t.Fatal("merge row missing")
	}
	var curve style.Color
	for _, edge := range a.graph[0].Edges {
		if edge.From != edge.To {
			curve = graphColor(edge.Color)
			break
		}
	}
	if curve.A == 0 {
		t.Fatal("merge fixture has no branch curve")
	}
	colored := 0
	// Locate the curve relative to its row, below the toolbar, and use
	// the active lane color so theme changes do not invalidate the check.
	for y := int(row.Bounds.Y) + 34; y < int(row.Bounds.Y+row.Bounds.H)-4; y++ {
		for x := int(row.Bounds.X) + 16; x < int(row.Bounds.X)+31; x++ {
			p := img.RGBAAt(x, y)
			dr, dg, db := int(p.R)-int(curve.R), int(p.G)-int(curve.G), int(p.B)-int(curve.B)
			if max(dr, -dr, dg, -dg, db, -db) < 24 {
				colored++
			}
		}
	}
	if colored < 12 {
		t.Fatalf("branch curve not painted: %d pixels", colored)
	}
	dir := filepath.Join("..", "..", "artifacts")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "graph-curves.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestFilePopupCloseNoFlash(t *testing.T) {
	ui.TakeTurn(t)
	for _, theme := range []string{"light", "dark"} {
		for _, how := range []string{"escape", "backdrop", "button"} {
			t.Run(theme+"/"+how, func(t *testing.T) {
				a := testApp(t)
				a.state.Theme = theme
				a.state.FilePopup = true
				path := filepath.Join(t.TempDir(), "notes.txt")
				if err := os.WriteFile(path, []byte("hello world\n"), 0600); err != nil {
					t.Fatal(err)
				}
				tt := newTester(t, a.view, 1200, 780)
				tt.Advance(time.Second)
				base := tt.Image().RGBAAt(12, 12)

				a.openDocument(path, "notes.txt", nil)
				waitUI(t, tt, func() bool { return a.popup != nil })
				tt.Advance(time.Second)
				openBg := tt.Image().RGBAAt(12, 12)

				switch how {
				case "escape":
					tt.Key(0, ui.KeyEscape)
				case "backdrop":
					tt.ClickAt(ui.Point{X: 12, Y: 12})
				case "button":
					click(t, tt, Tf("Close %s", "notes.txt"))
				}

				luma := func(c uint8) int { return int(c) }
				prev := luma(openBg.R) + luma(openBg.G) + luma(openBg.B)
				target := luma(base.R) + luma(base.G) + luma(base.B)
				// Every frame of the exit must move monotonically from the open scrim
				// toward the base window without a 1-frame bright flash or darker jump.
				check := func(step int) {
					px := tt.Image().RGBAAt(12, 12)
					cur := luma(px.R) + luma(px.G) + luma(px.B)
					if cur < prev-2 {
						t.Fatalf("step %d: scrim flashed darker: prev=%d cur=%d (open=%v base=%v got=%v)", step, prev, cur, openBg, base, px)
					}
					if cur > target+2 {
						t.Fatalf("step %d: scrim overshot base: cur=%d target=%d (got=%v base=%v)", step, cur, target, px, base)
					}
					prev = cur
				}
				check(0)
				for step := 1; step <= 14; step++ {
					tt.Advance(16 * time.Millisecond)
					check(step)
				}
				if a.popup != nil || a.popupLeaving != nil {
					t.Fatalf("popup not cleared after exit: popup=%v leaving=%v", a.popup != nil, a.popupLeaving != nil)
				}
				if final := tt.Image().RGBAAt(12, 12); final != base {
					t.Fatalf("final background %v != base %v", final, base)
				}
			})
		}
	}
}
