package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The interface's text size moves every role together, keeps the roles
// apart, and leaves the terminal's size alone.
func TestTextSizeScalesEveryRole(t *testing.T) {
	ui.TakeTurn(t)
	t.Cleanup(func() { useTextSize(defaultTextSize); usePalette(true) })
	useTextSize(13)
	if textMicro != 10 || textBody != 12 || textLabel != 13 || textHeading != 16 || textHero != 38 {
		t.Fatal("13 is the nominal scale", textMicro, textBody, textLabel, textHeading, textHero)
	}
	useTextSize(14)
	if textSmall != 12 || textBody != 13 || textLabel != 14 || textTitle != 15 {
		t.Fatal("14 is Lody's footnote, subheadline and body", textSmall, textBody, textLabel, textTitle)
	}
	for _, in := range []struct{ size, want float32 }{{0, 14}, {11, 12}, {14.5, 15}, {40, 16}} {
		if got := snapTextSize(in.size); got != in.want {
			t.Fatalf("snapTextSize(%v) = %v, want %v", in.size, got, in.want)
		}
	}

	a := testApp(t)
	terminal := a.state.FontSize
	tt := newTester(t, a.view, 1200, 800)
	publishFrame(tt)
	a.setTextSize(16)
	publishFrame(tt)
	if textBase != 16 || a.state.UIFontSize != 16 || a.theme.FontSize != textLabel || textLabel <= 15 {
		t.Fatal("text size not applied", textBase, a.state.UIFontSize, a.theme.FontSize, textLabel)
	}
	if a.state.FontSize != terminal {
		t.Fatal("the terminal's size changed with the interface's")
	}
}
