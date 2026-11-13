package desktop

import (
	"bytes"
	"io"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/editor"
)

// linkPlace is the place in the file a link ends with, :line or :line:col.
var linkPlace = regexp.MustCompile(`:(\d+)(?::(\d+))?$`)

// drivePath finds the paths that start at a drive, as D:\dev\main.go or
// D:/dev/main.go, which the terminal's links cut down to their end.
var drivePath = regexp.MustCompile(`[A-Za-z]:[\\/][^\s"'<>|*?:` + "`" + `]*`)

// systemOpens are the files a link opens with the system's application:
// pages and pictures, which the editor would show as text.
var systemOpens = map[string]bool{
	".html": true, ".htm": true, ".xhtml": true, ".svg": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true,
	".ico": true, ".tif": true, ".tiff": true, ".avif": true, ".heic": true,
}

// openSystem opens a file or folder with the system's application.
var openSystem = func(path string) error { return mygo.Shell.OpenPath(path) }

// linkTarget is a file a link names, and the place in it.
type linkTarget struct {
	Path      string
	Line, Col int
	Dir       bool
	// System: the system's application opens it, not the editor.
	System bool
}

// splitPlace takes the :line:col off a link.
func splitPlace(link string) (name string, line, col int) {
	m := linkPlace.FindStringSubmatchIndex(link)
	if m == nil {
		return link, 0, 0
	}
	line, _ = strconv.Atoi(link[m[2]:m[3]])
	if m[4] >= 0 {
		col, _ = strconv.Atoi(link[m[4]:m[5]])
	}
	return link[:m[0]], line, col
}

// linkName is the path a link names, or false for a link that is not a
// file's: a web page, a mail.
func linkName(link string) (string, bool) {
	lower := strings.ToLower(link)
	if strings.HasPrefix(lower, "file://") {
		u, err := neturl.Parse(link)
		if err != nil {
			return "", false
		}
		p := u.Path
		if runtime.GOOS == "windows" {
			// file:///D:/dev is /D:/dev.
			if len(p) > 2 && p[0] == '/' && p[2] == ':' {
				p = p[1:]
			}
			if u.Host != "" && u.Host != "localhost" {
				p = `\\` + u.Host + p
			}
		}
		return filepath.FromSlash(p), true
	}
	if strings.Contains(link, "://") || strings.HasPrefix(lower, "mailto:") {
		return "", false
	}
	return link, true
}

// resolveLink finds the file name stands for: itself when absolute, else
// the first of bases that has it, else, for a path the terminal cut short,
// the last whole path in text that ends with it. It returns "" for none.
func resolveLink(name string, bases []string, text func() string) string {
	if rest, ok := strings.CutPrefix(name, "~"); ok && (rest == "" || rest[0] == '/' || rest[0] == '\\') {
		if home, err := os.UserHomeDir(); err == nil {
			name = home + rest
		}
	}
	name = filepath.FromSlash(name)
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if filepath.IsAbs(name) {
		if exists(name) {
			return name
		}
	} else {
		for _, base := range bases {
			if base == "" {
				continue
			}
			if p := filepath.Join(base, name); exists(p) {
				return p
			}
		}
	}
	if text == nil || runtime.GOOS != "windows" {
		return ""
	}
	tail := strings.ToLower(strings.TrimLeft(name, `\`))
	if tail == "" || strings.HasPrefix(tail, ".") {
		return ""
	}
	found := drivePath.FindAllString(text(), -1)
	for i := len(found) - 1; i >= 0; i-- {
		p := filepath.Clean(strings.TrimRight(found[i], ".,;)]}"))
		if lower := strings.ToLower(p); lower != tail && !strings.HasSuffix(lower, `\`+tail) {
			continue
		}
		if exists(p) {
			return p
		}
	}
	return ""
}

// targetOf is how a resolved path opens: a folder or a page or a picture
// with the system, as is a file the editor cannot show; text in the editor.
func targetOf(path string, line, col int) linkTarget {
	t := linkTarget{Path: path, Line: line, Col: col}
	info, err := os.Stat(path)
	switch {
	case err != nil:
	case info.IsDir():
		t.Dir, t.System = true, true
	case systemOpens[strings.ToLower(filepath.Ext(path))], info.Size() > maxEditSize, !looksText(path):
		t.System = true
	}
	return t
}

// maxEditSize is the largest file the editor opens, as workspace.ReadFile.
const maxEditSize = 8 << 20

// looksText reports whether a file starts as text: no NUL in its first
// bytes, as Git judges.
func looksText(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return true // the editor says why
	}
	defer f.Close()
	head := make([]byte, 8000)
	n, _ := io.ReadFull(f, head)
	return bytes.IndexByte(head[:n], 0) < 0
}

// linkBases are the folders a relative path in terminal id's output may be
// in: where its program is, then its project's.
func (a *App) linkBases(id string) []string {
	var bases []string
	if l := a.live[id]; l != nil {
		if l.Term != nil {
			bases = append(bases, l.Term.Dir())
		}
		bases = append(bases, l.ShellCwd)
	}
	if s := a.terminalInfo(id); s != nil {
		bases = append(bases, s.Cwd)
		if p := a.state.Project(s.ProjectID); p != nil {
			bases = append(bases, p.Root)
			bases = append(bases, p.Extra...)
		}
	}
	return bases
}

// openTerminalLink opens what a Control+click in terminal id points at: a
// file its program printed, or a file: link. It leaves web links to the
// system.
func (a *App) openTerminalLink(id, link string) bool {
	name, ok := linkName(link)
	if !ok {
		return false
	}
	name, line, col := splitPlace(name)
	bases := a.linkBases(id)
	var text func() string
	if l := a.live[id]; l != nil && l.Term != nil {
		text = l.Term.Text
	}
	go func() {
		path := resolveLink(name, bases, text)
		if path == "" {
			a.post(func() { a.notify(Tf("Couldn't find %s", name)) })
			return
		}
		t := targetOf(path, line, col)
		a.post(func() { a.openTarget(t) })
	}()
	return true
}

// openTarget opens a file a link named, in the editor or with the system.
func (a *App) openTarget(t linkTarget) {
	if t.System {
		go func() {
			if err := openSystem(t.Path); err != nil {
				a.post(func() { a.notify(err.Error()) })
			}
		}()
		return
	}
	var at *editor.Pos
	if t.Line > 0 {
		at = &editor.Pos{Line: t.Line - 1, Col: max(t.Col-1, 0)}
	}
	a.openDocumentAt(t.Path, filepath.Base(t.Path), nil, at)
}
