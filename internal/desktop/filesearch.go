package desktop

import (
	"context"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/search"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// fileSearch finds text in the project's files, in the file panel: a
// search runs off the UI thread as the query changes, the one before it
// cancelled, and its results come in batches as they are found.
type fileSearch struct {
	Query       string
	Case, Regex bool
	focus       bool
	// ran is what the results are for, and stale asks for them again;
	// gen tells a search's results from a later one's.
	ran    searchFor
	stale  bool
	gen    int
	cancel context.CancelFunc
	busy   bool
	res    search.Result
	err    string
	folded map[string]bool
	// rows are the result list's rows, made again when version moves.
	rows        []searchRow
	version     int
	rowsVersion int
	list        ui.ListState
}

// searchFor is a search's roots, query and options.
type searchFor struct {
	roots       []string
	query       string
	cases, expr bool
}

// searchRow is a file's heading (match -1) or one of its lines.
type searchRow struct{ file, match int }

// searchDelay lets a few more keys come before a search starts.
const searchDelay = 120 * time.Millisecond

func (s *fileSearch) options() search.Options {
	return search.Options{Query: s.Query, CaseSensitive: s.Case, Regex: s.Regex}
}

// openFileSearch shows the file panel with its search field focused.
func (a *App) openFileSearch() {
	a.showRight, a.focusMode = true, false
	a.panel = panelFiles
	a.fsearch.focus = true
}

// syncFileSearch starts a search when what it is for changed.
func (a *App) syncFileSearch(roots []string) {
	s := &a.fsearch
	if !s.stale && s.ran.query == s.Query && s.ran.cases == s.Case && s.ran.expr == s.Regex && slices.Equal(s.ran.roots, roots) {
		return
	}
	s.stale = false
	s.ran = searchFor{slices.Clone(roots), s.Query, s.Case, s.Regex}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.gen++
	gen := s.gen
	s.err = ""
	if s.Query == "" {
		s.busy, s.res = false, search.Result{}
		s.version++
		return
	}
	o := s.options()
	if err := search.Valid(o); err != nil {
		s.busy, s.res, s.err = false, search.Result{}, T("Invalid regular expression")
		s.version++
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	s.cancel, s.busy = cancel, true
	roots = s.ran.roots
	go func() {
		select {
		case <-time.After(searchDelay):
		case <-ctx.Done():
			return
		}
		res, err := search.Run(ctx, roots, o, gitrepo.ListFiles, 80*time.Millisecond, func(r search.Result) {
			a.post(func() {
				if s.gen == gen {
					s.res = r
					s.version++
				}
			})
		})
		a.post(func() {
			if s.gen != gen {
				return
			}
			s.busy = false
			if err != nil {
				if ctx.Err() == nil {
					s.err = err.Error()
				}
				return
			}
			s.res = res
			s.version++
		})
	}()
}

// searchRows lists the files found, each with its lines unless folded.
func (a *App) searchRows() []searchRow {
	s := &a.fsearch
	if s.rows != nil && s.rowsVersion == s.version {
		return s.rows
	}
	s.rows, s.rowsVersion = s.rows[:0], s.version
	for i, f := range s.res.Files {
		s.rows = append(s.rows, searchRow{i, -1})
		if s.folded[f.Root+"\x00"+f.Path] {
			continue
		}
		for j := range f.Matches {
			s.rows = append(s.rows, searchRow{i, j})
		}
	}
	return s.rows
}

// fileSearchBox is the field atop the file panel, with its options.
func (a *App) fileSearchBox(c *ui.Context) {
	s := &a.fsearch
	box := ui.Row(c.Key("file-search-box")).Height(heightControl).Margin(2, 6, 6, 6).Padding(0, 2, 0, 9).Gap(4).Radius(radiusControl).
		Background(fg.Alpha(.04)).Border(1, ui.Transparent).Shrink(0)
	if box.FocusWithin() {
		box.Border(1, accent).Background(controlFace)
	}
	box.Transition(fade).Children(func() {
		if s.busy {
			spinner(c, 12)
		} else {
			icon(c, "search").Size(14, 14).TextColor(faint)
		}
		input := ui.TextInputBase(c.Key("file-search"), &s.Query).Label(T("Search in files")).Placeholder(T("Search in files")).Grow(1).MinWidth(0).FontSize(textBody)
		if s.focus {
			input.Focus()
			s.focus = false
		}
		if s.Query != "" {
			toneButton(c, "clear-file-search", T("Clear"), faint, func() { icon(c, "close").Size(12, 12) }).Size(22, 22).OnClick(func() { s.Query = ""; s.focus = true })
		}
		option := func(key, label, glyph string, on *bool) {
			b := toneButton(c, key, label, faint, func() { ui.Text(c, glyph).FontSize(textSmall).FontWeight(600) }).Size(24, 22)
			if *on {
				b.Background(fillActive).TextColor(accentInk)
			}
			b.OnClick(func() { *on = !*on })
		}
		option("search-case", T("Match case"), "Aa", &s.Case)
		option("search-regex", T("Regular expression"), ".*", &s.Regex)
	})
}

// fileSearchResults lists what the search found: each file, then its
// lines with the match marked.
func (a *App) fileSearchResults(c *ui.Context, p workspace.Project) {
	s := &a.fsearch
	res := s.res
	switch {
	case s.err != "":
		ui.Text(c, s.err).TextColor(red).FontSize(textSmall).Padding(0, 12).MaxLines(3)
		return
	case len(res.Files) == 0:
		if !s.busy {
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Text(c, T("No results")).FontSize(textBody).TextColor(faint)
			})
		}
		return
	}
	summary := Tf("%d results in %d files", res.Matches, len(res.Files))
	if res.Truncated {
		summary = Tf("First %d results", res.Matches)
	}
	ui.Text(c, summary).FontSize(textSmall).TextColor(faint).Padding(0, 12, 4, 12).SingleLine().Shrink(0)
	rows := a.searchRows()
	many := len(p.Roots()) > 1
	s.list.Key = func(i int) any { return rows[i] }
	ui.List(c.Key("file-search-results"), &s.list, len(rows), func(i int) {
		r := rows[i]
		f := res.Files[r.file]
		if r.match < 0 {
			a.searchFileRow(c.Key(rows[i]), f, many)
		} else {
			a.searchMatchRow(c.Key(rows[i]), f, f.Matches[r.match])
		}
	}).Grow(1).MinHeight(0).Padding(0, barRoom, 4, 0)
}

func (a *App) searchFileRow(c *ui.Context, f search.File, many bool) {
	s := &a.fsearch
	k := f.Root + "\x00" + f.Path
	open := !s.folded[k]
	dir := path.Dir(f.Path)
	if dir == "." {
		dir = ""
	}
	if many {
		dir = strings.TrimSuffix(filepath.Base(f.Root)+"/"+dir, "/")
	}
	e := ui.ButtonBase(c.Key("file")).Label(f.Path).Tooltip(filepath.Join(f.Root, filepath.FromSlash(f.Path))).Height(24).Margin(0, 2).Padding(0, 8, 0, 6).Gap(6).
		Radius(radiusControl).Background(fillHover.Alpha(0))
	if e.Hovered() {
		e.Background(fillHover)
	}
	e.Transition(fade).Children(func() {
		chev := icon(c, "chevron").Size(11, 11).TextColor(faint)
		turn := float32(0)
		if open {
			turn = 90
		}
		chev.Rotate(chev.AnimateTo("turn", turn, ui.Snappy))
		fileGlyph(c, path.Base(f.Path), 15)
		ui.Text(c, path.Base(f.Path)).FontSize(textBody).SingleLine().Shrink(0).MaxWidth(220)
		ui.Text(c, dir).FontSize(textSmall).TextColor(faint).SingleLine().Grow(1).MinWidth(0)
		ui.Textf(c, "%d", len(f.Matches)).FontSize(textMicro).TextColor(muted).Padding(0, 5).Radius(radiusSmall).Background(fg.Alpha(.06))
	}).OnClick(func() {
		if s.folded == nil {
			s.folded = map[string]bool{}
		}
		s.folded[k] = open
		s.version++
	})
}

func (a *App) searchMatchRow(c *ui.Context, f search.File, m search.Match) {
	full := filepath.Join(f.Root, filepath.FromSlash(f.Path))
	e := ui.ButtonBase(c.Key("line")).Label(Tf("Line %d: %s", m.Line, m.Text)).Tooltip(Tf("%s, line %d", f.Path, m.Line)).Height(22).Margin(0, 2).
		Padding(0, 8, 0, 34).Radius(radiusControl).Background(fillHover.Alpha(0))
	if e.Hovered() {
		e.Background(fillHover)
	}
	e.Transition(fade).Children(func() {
		ui.RichText(c,
			ui.Span{Text: m.Text[:m.Start], Color: muted},
			ui.Span{Text: m.Text[m.Start:m.End], Color: fg, Background: accent.Alpha(.22), Radius: 2},
			ui.Span{Text: m.Text[m.End:], Color: muted},
		).FontSize(textBody).SingleLine().Grow(1).MinWidth(0)
	}).OnClick(func() {
		a.openDocumentRange(full, filepath.Base(full), nil, &editor.Pos{Line: m.Line - 1, Col: m.Col}, m.End-m.Start)
	})
}
