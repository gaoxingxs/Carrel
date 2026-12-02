package desktop

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"carrel/internal/agents"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type chatDetailView struct {
	*editor.State
	text, rendered string
	preview        bool
	md             markdown.Options
}

func (a *App) openChatDetail(v *chatView, text string) {
	a.prepareChatDetail(v, text, "", false)
}

func (a *App) openChatSource(v *chatView, text string) {
	a.prepareChatDetail(v, text, "", true)
}

// Retain the source format for tool input and known files, including results
// opened through search. This runs on click, not during row rendering.
func (a *App) openChatRefDetail(v *chatView, r agents.ChatRef, text string) {
	if r.Kind == "tool" || r.Kind == "error" {
		a.openChatSource(v, text)
		return
	}
	file := ""
	if r.Kind == "result" && r.CallID != "" {
		for _, call := range v.refs {
			if call.Kind == "tool" && call.CallID == r.CallID && toolKindOf(call.Tool) == kindRead {
				file = toolFile(call)
				break
			}
		}
	}
	a.prepareChatDetail(v, text, file, file != "" && !isMarkdown(file))
}

func (a *App) prepareChatDetail(v *chatView, text, file string, source bool) {
	base := v.cwd
	if file != "" {
		if !filepath.IsAbs(file) {
			file = filepath.Join(base, filepath.FromSlash(file))
		}
		base = filepath.Dir(file)
	}
	go func() {
		d := &chatDetailView{State: &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, SoftWrap: true, Label: T("Full message")}, text: text, rendered: text}
		d.preview = !source && (isMarkdown(file) || chatHasMarkdown(text))
		if isMarkdown(file) {
			d.rendered = chatMarkdownLines(text)
		}
		a.post(func() {
			d.md.LoadImage = markdown.FileImages(base)
			d.md.OnLink = func(url string) {
				a.followLink(&document{Path: filepath.Join(base, "conversation.md"), md: &d.md}, url)
			}
			if isMarkdown(file) {
				d.md.EnableFrontmatter()
			}
			v.detail, v.detailOpen = d, true
		})
	}()
}

// Decide from Markdown syntax once, off the UI thread. JSON and plain logs
// retain their literal layout; rendered content can always switch to source.
func chatHasMarkdown(text string) bool {
	if json.Valid([]byte(text)) {
		return false
	}
	d := parser.Parse(text)
	for i := 1; i < d.Len(); i++ {
		switch d.Block(i).Kind {
		case parser.Heading, parser.List, parser.Quote, parser.Table, parser.CodeBlock, parser.MathBlock:
			return true
		case parser.Paragraph:
			for _, in := range d.Inlines(i) {
				switch in.Kind {
				case parser.Emphasis, parser.Strong, parser.Strikethrough, parser.Code, parser.Link, parser.Image:
					return true
				}
			}
		}
	}
	return false
}

// Read tools may prefix every line with its source number ("12\t" or
// "12→"). Strip only a consistent numbered result for the preview. Copy
// and source mode always retain the exact original response.
func chatMarkdownLines(text string) string {
	lines := strings.Split(text, "\n")
	marked := 0
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		s := strings.TrimLeft(line, " \t")
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		if n == 0 {
			return text
		}
		rest, ok := strings.CutPrefix(s[n:], "\t")
		if !ok {
			rest, ok = strings.CutPrefix(s[n:], "→")
		}
		if !ok {
			return text
		}
		lines[i] = rest
		marked++
	}
	if marked == 0 {
		return text
	}
	return strings.Join(lines, "\n")
}
