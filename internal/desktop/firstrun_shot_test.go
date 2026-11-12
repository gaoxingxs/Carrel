package desktop

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestScreenshotFirstRun(t *testing.T) {
	out := os.Getenv("AGENTDESK_SCREENSHOT_FIRSTRUN") // a PNG path, for reviewing the layout
	if out == "" {
		t.Skip()
	}
	t.Cleanup(func() { usePalette(true) })
	a := testApp(t)
	a.state.Theme = "dark"
	a.agentsFound = map[string]bool{"Claude Code": true, "Codex": true, "Gemini CLI": false, "OpenCode": false}
	tt := ui.NewTester(a.view, 1440, 860)
	tt.Frame()
	tt.Advance(time.Second) // past every animation
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_ = png.Encode(f, tt.Image())
}
