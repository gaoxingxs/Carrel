package desktop

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestLargeDiffComparesOffTheFirstFrame(t *testing.T) {
	ui.
		// Keep the worker from finishing while the first UI build is sampled.
		// This checks behavior, rather than a machine-dependent time limit.
		TakeTurn(t)

	previous := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(previous)
	var old, next strings.Builder
	const lines = 60000
	for i := range lines {
		fmt.Fprintf(&old, "item %06d: original content\n", i)
		fmt.Fprintf(&next, "item %06d: changed content\n", i)
	}
	a := testApp(t)
	d := a.newDocument(workspace.File{Path: "large.txt", Text: next.String()})
	p := &preview{Doc: d, Changes: &editor.DiffState{Old: editor.NewBuffer(old.String()), New: d.state.Buffer}}
	first, async := true, false
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(a.theme)
		a.documentView(p)
		if first {
			async, first = p.Changes.Comparing(), false
		}
	}, 1000, 650)
	if !async {
		t.Fatal("the first frame compared the large diff synchronously")
	}
	deadline := time.Now().Add(15 * time.Second)
	for p.Changes.Comparing() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		publishFrame(tt)
	}
	if p.Changes.Comparing() {
		t.Fatal("background comparison did not finish")
	}
	publishFrame(tt)
	if add, del := p.Changes.Stats(); add != lines || del != lines {
		t.Fatalf("lost changes: +%d -%d", add, del)
	}
	if !tt.HasText("+60000") || !tt.HasText("-60000") {
		t.Fatal("header did not show completed statistics")
	}
	if r, ok := tt.Find("large.txt"); !ok || r.Y > 34 {
		t.Fatalf("header moved below the diff: %v %v", r, ok)
	}
}
