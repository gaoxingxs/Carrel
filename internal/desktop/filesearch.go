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
	"github.com/egoist/mygo/style"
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
	list        listView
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
func (a *App) fileSearchBox() {
	s := &a.fsearch
	box := panelSearchField().Style(style.Margin(2, 6, 6, 6))
	box.Children(func() {
		if s.busy {
			spinner(12)
		} else {
			icon("search").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}))
		}
		input := ui.TextInputBase(bindField(&s.Query)).Placeholder(T("Search in files")).Key("file-search").Label(T("Search in files")).Style(style.Grow(1), style.MinWidth(0), themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}))
		ui.Watch(modelValue(func() bool { return s.focus }).Get, func(focus, _ bool) {
			if focus {
				input.Focus()
				s.focus = false
			}
		})
		modelShow(func() bool { return s.Query != "" }, func() {
			toneButton("clear-file-search", T("Clear"), &faint, func() { icon("close").Style(style.Width(12), style.Height(12)) }).Style(style.Width(22), style.Height(22)).OnClick(modelAction(func() { s.Query = ""; s.focus = true }))
		})
		option := func(key, label, glyph string, on *bool) {
			b := toneButton(key, label, &faint, func() {
				ui.Text(glyph).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), style.FontWeight(600))
			}).Style(style.Width(24), style.Height(22))
			if *on {
				b.Style(themeStyle(func() style.Attr {
					return style.Background(fillActive)
				})).Style(themeStyle(func() style.Attr {
					return style.TextColor(accentInk)
				}))
			}
			b.OnClick(modelAction(func() { *on = !*on }))
		}
		option("search-case", T("Match case"), "Aa", &s.Case)
		option("search-regex", T("Regular expression"), ".*", &s.Regex)
	})
}

// fileSearchResults lists what the search found: each file, then its
// lines with the match marked.
func (a *App) fileSearchResults(p workspace.Project) {
	s := &a.fsearch
	modelSection(func() any { return []any{s.version, s.busy, s.err} }, func() {
		res := s.res
		switch {
		case s.err != "":
			ui.Text(s.err).Style(themeStyle(func() style.Attr {
				return style.TextColor(red)
			}), themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), style.Padding(0, 12), style.MaxLines(3))
			return
		case len(res.Files) == 0:
			if !s.busy {
				ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Text(T("No results")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
				})
			}
			return
		}
		summary := Tf("%d results in %d files", res.Matches, len(res.Files))
		if res.Truncated {
			summary = Tf("First %d results", res.Matches)
		}
		ui.Text(summary).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), style.Padding(0, 12, 4, 12), style.SingleLine(true), style.NoShrink(true))
		rows := a.searchRows()
		many := len(p.Roots()) > 1
		s.list.Key = func(i int) any { return rows[i] }
		indexedList(
			&s.list, func() int {
				return len(rows)
			}, func(i int) {
				r := rows[i]
				f := res.Files[r.file]
				if r.match < 0 {
					a.searchFileRow(f, many)
				} else {
					a.searchMatchRow(f, f.Matches[r.match])
				}
			}).Key("file-search-results").
			Style(style.Grow(1), style.MinHeight(0), style.Padding(0, barRoom, 4, 0))
	})
}

func (a *App) searchFileRow(f search.File, many bool) {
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
	e := ui.ButtonBase().Key("file").Label(modelValue(func() string {
		return f.Path
	})).Tooltip(modelValue(func() string {
		return filepath.Join(f.Root, filepath.FromSlash(f.Path))
	})).Style(style.Height(24), style.Margin(0, 2), style.Padding(0, 8, 0, 6), style.Gap(6), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(fillHover.Alpha(0))
	}))
	e.Style(themeStyle(func() style.Attr {
		return style.Hover(

			style.Background(fillHover))
	}))

	e.Style(fade).Children(func() {
		chev := icon("chevron").Style(style.Width(11), style.Height(11), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}))

		foldChevron(chev, func() bool { return !s.folded[k] })
		fileGlyph(path.Base(f.Path), 15)
		ui.Text(modelValue(func() string {
			return path.Base(f.Path)
		})).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(220))
		ui.Text(dir).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		ui.Textf("%d", len(f.Matches)).Style(themeStyle(func() style.Attr {
			return style.FontSize(textMicro)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}), style.Padding(0, 5), style.Radius(radiusSmall), themeStyle(func() style.Attr {
			return style.Background(fg.Alpha(.06))
		}))
	}).OnClick(modelAction(func() {
		if s.folded == nil {
			s.folded = map[string]bool{}
		}
		s.folded[k] = open
		s.version++
	}))
}

func (a *App) searchMatchRow(f search.File, m search.Match) {
	full := filepath.Join(f.Root, filepath.FromSlash(f.Path))
	e := ui.ButtonBase().Key("line").Label(Tf("Line %d: %s", m.Line, m.Text)).Tooltip(modelValue(func() string {
		return Tf("%s, line %d", f.Path, m.Line)
	})).Style(style.Height(22), style.Margin(0, 2), style.Padding(0, 8, 0, 34), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(fillHover.Alpha(0))
	}))
	e.Style(themeStyle(func() style.Attr {
		return style.Hover(

			style.Background(fillHover))
	}))

	e.Style(fade).Children(func() {
		ui.RichText(func() {
			ui.Text(m.Text[:m.Start]).Style(themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
			ui.Text(m.Text[m.Start:m.End]).Style(themeStyle(func() style.Attr {
				return style.TextColor(fg)
			}), themeStyle(func() style.Attr {
				return style.Background(accent.Alpha(.22))
			}), style.Radius(2))
			ui.Text(m.Text[m.End:]).Style(themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		}).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
	}).OnClick(modelAction(func() {
		a.openDocumentRange(full, filepath.Base(full), nil, &editor.Pos{Line: m.Line - 1, Col: m.Col}, m.End-m.Start)
	}))
}
