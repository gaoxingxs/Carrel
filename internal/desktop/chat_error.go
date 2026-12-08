package desktop

import (
	"strings"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agentregistry"

	"github.com/egoist/mygo/style"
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

func (a *App) chatErrorText(id string, v *chatView) string {
	text := a.chatLiveError(id, v)
	if text == "" {
		return ""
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
				return ""
			}
		}
	}
	return text
}

func (a *App) chatErrorNotice(id string, v *chatView) {
	modelDynamic(func() string { return a.chatErrorText(id, v) }, func(text string) {
		if text == "" {
			return
		}
		ui.Row().Key("chat-cli-error").Style(style.Width(style.Fill), style.Justify(style.Center), style.Padding(8, 20, 0, 20), style.NoShrink(true)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.MaxWidth(820), style.MinWidth(0), style.Gap(8), style.Padding(10, 12), style.Radius(radiusControl), themeStyle(func() style.Attr {
				return style.Background(red.Alpha(.06))
			}), style.BorderWidth(1), themeStyle(func() style.Attr {
				return style.BorderColor(red.Alpha(.25))
			})).Children(func() {
				icon("alert").Style(style.Width(16), style.Height(16), themeStyle(func() style.Attr {
					return style.TextColor(red)
				}), style.NoShrink(true))
				ui.Text(text).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(red)
				}), style.Grow(1), style.MinWidth(0), style.MaxLines(8)).Selectable().Tooltip(text)
				iconButton("error-terminal", "terminal", T("Open terminal")).Style(style.Width(28), style.Height(28)).OnClick(modelAction(func() { v.terminal = true }))
			})
		})
	})
}
