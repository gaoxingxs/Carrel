package desktop

import (
	"strings"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agentregistry"

	"github.com/egoist/mygo/ui"
)

type chatTerminalError struct {
	text string
	key  [32]byte
}

type chatErrorState struct {
	shown   chatTerminalError
	ignored [32]byte
	input   time.Time
	agent   agentproc.Agent
	gen     int
}

func (s *chatErrorState) dismiss() {
	if s.shown.text != "" {
		s.ignored = s.shown.key
		s.shown = chatTerminalError{}
	}
}

// This is a current terminal diagnostic, not a fabricated transcript entry.
// Only the visible Chat's existing screen probe reads it. New input dismisses
// the old error even when the CLI keeps that line in scrollback.
func (s *chatErrorState) observe(next chatTerminalError, input time.Time, agent agentproc.Agent, gen int) {
	if s.agent != agent || s.gen != gen {
		*s = chatErrorState{agent: agent, gen: gen, input: input}
	}
	if s.input != input {
		s.dismiss()
		s.input = input
	}
	if next.text == "" {
		s.shown, s.ignored = chatTerminalError{}, [32]byte{}
	} else if next.key != s.ignored {
		s.shown = next
	}
}

// Match CLI diagnostic layouts, never the word "error" inside ordinary prose
// or a pasted prompt. Bound parsing and retained text independently of terminal
// scrollback. Wrapped error details follow their marked first line.
func parseChatTerminalError(agent, screen string) chatTerminalError {
	if a := agentregistry.Get(agent); a != nil && a.Diagnostic != nil {
		d := a.Diagnostic(screen)
		return chatTerminalError{d.Text, d.Key}
	}
	return chatTerminalError{}
}

func (a *App) chatLiveError(id string, v *chatView) string {
	l := a.live[id]
	if l == nil || l.Lost || l.History || v.child != nil {
		return ""
	}
	if l.Status.State == "error" && l.Status.Msg != "" {
		return l.Status.Msg
	}
	st := &v.cliError
	if st.agent != l.Detected || st.gen != l.gen || st.input != l.lastInput {
		return ""
	}
	return st.shown.text
}

func (a *App) chatErrorNotice(c *ui.Context, id string, v *chatView) {
	text := a.chatLiveError(id, v)
	if text == "" {
		return
	}
	// If the current turn saved the same diagnostic, its error row is the
	// durable version. Do not show a second copy above the composer.
	for i := len(v.refs) - 1; i >= max(0, len(v.refs)-16); i-- {
		r := v.refs[i]
		if r.Kind == "user" || r.Kind == "agent" {
			break
		}
		if r.Kind == "error" {
			body, ready := v.body(r)
			// The row already paints its preview while the body loads. A
			// complete matching preview must suppress the duplicate too.
			if (ready || !strings.HasSuffix(body, "…")) && strings.Join(strings.Fields(body), " ") == strings.Join(strings.Fields(text), " ") {
				return
			}
		}
	}
	ui.Row(c.Key("chat-cli-error")).FillWidth().Justify(ui.Center).Padding(8, 20, 0, 20).Shrink(0).Children(func() {
		ui.Row(c).FillWidth().MaxWidth(820).MinWidth(0).Gap(8).Padding(10, 12).Radius(radiusControl).Background(red.Alpha(.06)).Border(1, red.Alpha(.25)).Children(func() {
			icon(c, "alert").Size(16, 16).TextColor(red).Shrink(0)
			ui.Text(c, text).FontSize(textSmall).TextColor(red).Selectable().Grow(1).MinWidth(0).MaxLines(8).Tooltip(text)
			iconButton(c, "error-terminal", "terminal", T("Open terminal")).Size(28, 28).OnClick(func() { v.terminal = true })
		})
	})
}
