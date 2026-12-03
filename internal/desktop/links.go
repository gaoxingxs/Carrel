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

// fragmentPlace is a Markdown/GitHub line anchor such as L42, L42-L50, or L42C5.
var fragmentPlace = regexp.MustCompile(`^L(\d+)(?:C(\d+))?(?:-L\d+(?:C\d+)?)?$`)

// drivePath finds the paths that start at a drive, as D:\dev\main.go or
// D:/dev/main.go, which the terminal's links cut down to their end.
var drivePath = regexp.MustCompile(`[A-Za-z]:[\\/][^\s"'<>|*?:` + "`" + `]*(?::\d+(?::\d+)?)?`)

// wrappedRelPath finds relative or Unix-style paths that contain at least one
// separator, optionally ending with :line or :line:col.
var wrappedRelPath = regexp.MustCompile(`(?:~|\.{1,2})?[\\/]?[^\s"'<>|*?:` + "`" + `()\[\]{},;]+[\\/][^\s"'<>|*?:` + "`" + `()\[\]{},;]+(?::\d+(?::\d+)?)?`)

// systemOpens are the files a link opens with the system's application:
// pages, and pictures Carrel cannot decode (isPicture shows the rest).
var systemOpens = map[string]bool{
	".html": true, ".htm": true, ".xhtml": true,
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

func parseFragmentPlace(frag string) (line, col int) {
	m := fragmentPlace.FindStringSubmatch(frag)
	if m == nil {
		return 0, 0
	}
	line, _ = strconv.Atoi(m[1])
	if m[2] != "" {
		col, _ = strconv.Atoi(m[2])
	}
	return line, col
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
	if p, err := neturl.PathUnescape(link); err == nil {
		link = p
	}
	if runtime.GOOS == "windows" && len(link) > 2 && link[0] == '/' && link[2] == ':' {
		link = link[1:]
	}
	return link, true
}

// resolveLink finds the file name stands for: itself when absolute, else
// the first of bases that has it, else, for a path the terminal cut short or
// wrapped across lines, the last whole path in text that matches it.
func resolveLink(name string, bases []string, text func() string) string {
	p, _, _ := resolveLinkPlace(name, 0, 0, bases, text)
	return p
}

// resolveLinkPlace resolves name like resolveLink and, when a wrapped path is
// reconstructed from text, also recovers a :line:col suffix if line is 0.
func resolveLinkPlace(name string, line, col int, bases []string, text func() string) (string, int, int) {
	if p := resolveDirect(name, bases); p != "" {
		return p, line, col
	}
	if text == nil {
		return "", line, col
	}
	return resolveFromText(name, line, col, bases, text())
}

func resolveDirect(name string, bases []string) string {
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
		return ""
	}
	for _, base := range bases {
		if base == "" {
			continue
		}
		if p := filepath.Join(base, name); exists(p) {
			return p
		}
	}
	return ""
}

func resolveFromText(name string, line, col int, bases []string, raw string) (string, int, int) {
	frag := normalizeFragment(name)
	if frag == "" || frag == "." || frag == ".." {
		return "", line, col
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	if len(lines) > 250 {
		lines = lines[len(lines)-250:]
	}
	seen := make(map[string]bool)
	tryCandidate := func(tok string) (string, int, int, bool) {
		tok = strings.TrimRight(tok, ".,;)]}")
		cand, cLine, cCol := splitPlace(tok)
		if cand == "" {
			return "", 0, 0, false
		}
		candClean := filepath.Clean(filepath.FromSlash(cand))
		if seen[candClean] {
			return "", 0, 0, false
		}
		seen[candClean] = true
		if !fragmentMatches(candClean, frag) {
			return "", 0, 0, false
		}
		resolved := resolveDirect(candClean, bases)
		if resolved == "" {
			return "", 0, 0, false
		}
		if line == 0 && cLine > 0 {
			return resolved, cLine, cCol, true
		}
		return resolved, line, col, true
	}

	// Scan from the bottom so the most recently printed path wins. For each
	// line, also join up to 3 continuation lines to reconstruct paths that a
	// TUI or ConPTY wrapped across hard line breaks.
	for i := len(lines) - 1; i >= 0; i-- {
		base := strings.TrimRight(lines[i], " \t\r")
		if base == "" {
			continue
		}
		joined := base
		for span := 0; span <= 3 && i+span < len(lines); span++ {
			if span > 0 {
				cont := stripContinuation(lines[i+span])
				if cont == "" {
					break
				}
				joined += cont
			}
			if runtime.GOOS == "windows" {
				found := drivePath.FindAllString(joined, -1)
				for j := len(found) - 1; j >= 0; j-- {
					if p, l, c, ok := tryCandidate(found[j]); ok {
						return p, l, c
					}
				}
			}
			found := wrappedRelPath.FindAllString(joined, -1)
			for j := len(found) - 1; j >= 0; j-- {
				if p, l, c, ok := tryCandidate(found[j]); ok {
					return p, l, c
				}
			}
		}
	}
	return "", line, col
}

func stripContinuation(line string) string {
	s := strings.TrimLeft(line, " \t")
	for _, prefix := range []string{"│", "┃", "|", "┆", "┇", "┊", "┋"} {
		if rest, ok := strings.CutPrefix(s, prefix); ok {
			s = strings.TrimLeft(rest, " \t")
			break
		}
	}
	return strings.TrimRight(s, " \t\r")
}

func normalizeFragment(s string) string {
	s = filepath.ToSlash(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "./")
	s = strings.TrimLeft(s, "/")
	if runtime.GOOS == "windows" {
		s = strings.ToLower(s)
	}
	return s
}

func fragmentMatches(candidate, frag string) bool {
	c := filepath.ToSlash(candidate)
	if runtime.GOOS == "windows" {
		c = strings.ToLower(c)
	}
	if c == frag || strings.HasPrefix(c, frag) || strings.HasSuffix(c, "/"+frag) || strings.HasSuffix(c, frag) {
		return true
	}
	return len(frag) >= 4 && strings.Contains(c, frag)
}

// targetOf is how a resolved path opens: a folder or a page with the
// system, as is a file Carrel cannot show; a picture in its viewer; text in
// the editor.
func targetOf(path string, line, col int) linkTarget {
	t := linkTarget{Path: path, Line: line, Col: col}
	info, err := os.Stat(path)
	switch {
	case err != nil:
	case info.IsDir():
		t.Dir, t.System = true, true
	case isPicture(path) && info.Size() <= maxPictureSize:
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
		path, line, col := resolveLinkPlace(name, line, col, bases, text)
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
