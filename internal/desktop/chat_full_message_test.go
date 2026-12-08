package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/agents"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestChatFullMessageMarkdownPreview(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 1)
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 1)
	text := "# 全文预览\n\n**完整的 Markdown 内容**，支持列表、表格与代码。\n\n- 默认渲染\n- 可切换源码\n\n| 功能 | 状态 |\n| --- | --- |\n| 预览 | 已启用 |\n\n```go\nfmt.Println(\"hello\")\n```\n\n" + strings.Repeat("后续段落保留完整内容。\n\n", 400)
	r := agents.ChatRef{ID: "markdown-detail", Kind: "agent", Preview: "全文预览"}
	v.append([]agents.ChatRef{r})
	v.cache(r.ID, text, false)
	v.list.ScrollToEnd()
	publishFrame(tt)
	tt.Advance(time.Second)
	click(t, tt, T("Read full message"))
	waitUI(t, tt, func() bool { return v.detailOpen && v.detail != nil })
	d := v.detail
	if !d.preview || d.Buffer.String() != text || d.rendered != text {
		t.Fatal("Markdown did not open intact in preview mode")
	}
	if !tt.HasText("全文预览") || tt.HasText("# 全文预览") || !tt.HasText("fmt.Println(\"hello\")") {
		t.Fatal("Markdown syntax was not rendered", tt.Texts())
	}
	shotTo(t, tt, "CARREL_SCREENSHOT_CHAT_DETAIL")
	click(t, tt, T("Show source"))
	if d.preview || !d.ReadOnly || d.Buffer.String() != text {
		t.Fatal("source switch altered original message")
	}
	click(t, tt, T("Show preview"))
	if !d.preview || !tt.HasText("全文预览") {
		t.Fatal("preview did not return")
	}
	click(t, tt, T("Close"))
	publishFrame(tt)
	if v.detailOpen || v.detail != nil {
		t.Fatal("closed detail retained content")
	}
	a.openChatDetail(v, text)
	waitUI(t, tt, func() bool { return v.detail != nil })
	if !v.detail.preview {
		t.Fatal("reopening did not default to preview")
	}
}

func TestChatFullMessageFormats(t *testing.T) {
	ui.TakeTurn(t)
	for _, tc := range []struct {
		name, text string
		want       bool
	}{
		{"heading", "# Heading\n\nBody", true},
		{"table", "| A | B |\n| --- | --- |\n| x | y |", true},
		{"inline", "Read **this** and [the guide](guide.md).", true},
		{"code", "```go\nfunc main() {}\n```", true},
		{"log", "Connecting…\nRequest completed\nExit code 0", false},
		{"json", `{"content":"# Heading\n**bold**"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := chatHasMarkdown(tc.text); got != tc.want {
				t.Fatalf("preview=%v", got)
			}
		})
	}
	for _, tc := range []struct{ in, want string }{
		{"  1→# Heading\n  2→\n  3→    code\n", "# Heading\n\n    code\n"},
		{"1\t# Heading\n2\t- item\n", "# Heading\n- item\n"},
		{"# Heading\n1\tdata", "# Heading\n1\tdata"},
	} {
		if got := chatMarkdownLines(tc.in); got != tc.want {
			t.Fatalf("numbered preview %q", got)
		}
	}
}

func TestChatFullMessageFileOutputAndRawInput(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	v := &chatView{cwd: t.TempDir(), bodies: map[string]chatBody{}}
	call := agents.ChatRef{ID: "read", Kind: "tool", Tool: "Read", Target: "docs/guide.MD", CallID: "read-md"}
	result := agents.ChatRef{ID: "result", Kind: "result", CallID: call.CallID}
	v.refs = []agents.ChatRef{call}
	text := "1→# File heading\n" + strings.Repeat("2→Markdown paragraph\n", 50)
	tt := newTester(t, func() {
		c := ui.Current()
		mountTestApp(a)
		c.SetTheme(a.theme)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.chatCode(v, text, true, result) })
		a.chatDetail(v)
	}, 1100, 850)
	click(t, tt, T("Read full message"))
	waitUI(t, tt, func() bool { return v.detail != nil })
	if !v.detail.preview || !tt.HasText("File heading") || v.detail.Buffer.String() != text {
		t.Fatal("Markdown file output did not preview with original source retained")
	}
	if err := os.Mkdir(filepath.Join(v.cwd, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(v.cwd, "docs", "next.md")
	if err := os.WriteFile(next, []byte("# Next"), 0600); err != nil {
		t.Fatal(err)
	}
	v.detail.md.OnLink("next.md")
	waitUI(t, tt, func() bool { return a.preview != nil })
	if a.preview.Doc.Path != next {
		t.Fatal("relative link used the conversation directory", a.preview.Doc.Path)
	}
	click(t, tt, T("Close"))
	publishFrame(tt)
	// A Markdown-looking comment in a known source file remains literal.
	v.refs[0].Target = "script.py"
	a.openChatRefDetail(v, result, "# comment\nprint('hello')")
	waitUI(t, tt, func() bool { return v.detail != nil })
	if v.detail.preview {
		t.Fatal("source file was rendered as Markdown")
	}
	click(t, tt, T("Close"))
	publishFrame(tt)
	a.openChatSource(v, "*** Begin Patch\n*** End Patch")
	waitUI(t, tt, func() bool { return v.detail != nil })
	if v.detail.preview {
		t.Fatal("raw tool input was rendered")
	}
}
