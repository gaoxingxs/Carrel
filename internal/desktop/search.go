package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"carrel/internal/agents"
	"carrel/internal/conversationsearch"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const chatSearchPage = 200
const globalSearchPage = 60

func (a *App) retainSearchSources() {
	var ids []string
	for _, s := range a.state.Sessions {
		ids = append(ids, s.ID)
	}
	a.searchIndex.Retain(ids)
}

func (a *App) pruneSearchSources() {
	if a.searchIndex == nil {
		a.searchIndex = conversationsearch.New(filepath.Join(a.store.Dir, "conversation-search-v1.db"))
	}
	a.retainSearchSources()
	index, path := a.searchIndex, filepath.Join(a.store.Dir, "conversation-search-v1.db")
	go func() {
		if _, err := os.Stat(path); err == nil {
			if err := index.Prune(a.ctx); err != nil && a.ctx.Err() == nil {
				a.post(func() { a.notify(err.Error()) })
			}
		}
	}()
}

// Owned by the UI. A request captures immutable values, never this struct.
type contentSearch struct {
	query          string
	offset, limit  int
	result         conversationsearch.Result
	busy           bool
	err            string
	serial         uint64
	version        uint64
	cancel         context.CancelFunc
	currentProject bool
	revision       uint64
	after          time.Time
	project        string
	rows           []paletteItem
	rowsVersion    uint64
	rowsQuery      string
	rowsRevision   uint64
	rowsProject    string
	rowsScoped     bool
	showNames      bool
	selected       int
}

func (s *contentSearch) stop() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.serial++
	s.busy = false
}

func (a *App) searchSources(project string) []conversationsearch.Source {
	sources := make([]conversationsearch.Source, 0, len(a.state.Sessions))
	for _, s := range a.state.Sessions {
		if s.SourcePath != "" && agents.HasConversation(s.Agent) && (project == "" || s.ProjectID == project) {
			version := uint64(s.Updated.UnixNano())
			for _, v := range a.chats {
				if v.session == s.ID {
					version ^= v.revision
				}
			}
			sources = append(sources, conversationsearch.Source{ID: s.ID, Agent: s.Agent, Path: s.SourcePath, Version: version})
		}
	}
	return sources
}

func (a *App) requestContentSearch(s *contentSearch, sources []conversationsearch.Source, query string, offset, limit int, done func()) {
	s.stop()
	previous := s.result
	refresh := s.query == query && s.offset == offset
	if !refresh {
		s.selected = 0
	}
	s.query, s.offset, s.limit = query, offset, limit
	s.result, s.err = conversationsearch.Result{}, ""
	if refresh {
		s.result = previous
	}
	s.version++
	if strings.TrimSpace(query) == "" || len(sources) == 0 {
		if done != nil {
			done()
		}
		return
	}
	s.busy = true
	if a.searchIndex == nil {
		a.searchIndex = conversationsearch.New(filepath.Join(a.store.Dir, "conversation-search-v1.db"))
	}
	index := a.searchIndex
	a.retainSearchSources()
	ctx, cancel := context.WithCancel(a.ctx)
	s.cancel = cancel
	serial := s.serial
	publish := func(r conversationsearch.Result, err error, finished bool) {
		a.post(func() {
			if ctx.Err() != nil || s.serial != serial {
				return
			}
			s.result, s.busy = r, !finished
			s.version++
			if err != nil {
				s.err = err.Error()
			}
			if done != nil {
				done()
			}
		})
	}
	go func() {
		timer := time.NewTimer(180 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		r, err := index.Search(ctx, sources, query, offset, limit, func(r conversationsearch.Result) { publish(r, nil, false) })
		publish(r, err, true)
	}()
}

func (a *App) globalSearch(s *contentSearch, query string, offset int, done func()) {
	project := ""
	if s.currentProject {
		project = a.state.ActiveProject
	}
	s.revision, s.after, s.project = a.contentRevision, time.Now().Add(time.Second), project
	a.requestContentSearch(s, a.searchSources(project), strings.TrimSpace(query), offset, globalSearchPage, done)
}

func (a *App) syncSearch() {
	if a.sideSearch.query != strings.TrimSpace(a.search) {
		a.globalSearch(&a.sideSearch, a.search, 0, nil)
	}
	for _, s := range []*contentSearch{&a.sideSearch, &a.palette.search} {
		if s == &a.palette.search && !a.palette.Open {
			continue
		}
		if s.query != "" && !s.busy && time.Now().After(s.after) && (s.revision != a.contentRevision || s.currentProject && s.project != a.state.ActiveProject) {
			a.globalSearch(s, s.query, s.offset, nil)
		}
	}
	if !a.palette.Open && a.palette.search.busy {
		a.palette.search.stop()
	}
	for _, v := range a.chats {
		f := &v.find
		if !v.active || !v.outline {
			if f.search.busy {
				f.search.stop()
				f.dirty = true
			}
			continue
		}
		if f.search.query != strings.TrimSpace(v.query) {
			f.dirty = true
			f.focusHit = nil
			f.selected = 0
			f.search.offset = 0
			f.matches = nil
		}
		if f.dirty || (!f.search.busy && f.revision != v.revision) {
			f.dirty = false
			f.revision = v.revision
			a.searchChat(v, f.search.offset)
		}
		v.locateSearchHit()
	}
}

type chatFind struct {
	search       contentSearch
	dirty, focus bool
	revision     uint64
	selected     int
	focusHit     *conversationsearch.Hit
	matches      map[string]bool
	// reveal is consumed after the matching row has been indexed.
	reveal bool
}

func (a *App) searchChat(v *chatView, offset int) {
	f := &v.find
	a.requestContentSearch(&f.search, []conversationsearch.Source{{ID: v.session, Agent: v.agent, Path: v.path}}, strings.TrimSpace(v.query), offset, chatSearchPage, func() {
		f.matches = make(map[string]bool, len(f.search.result.Hits))
		selected := -1
		for i, h := range f.search.result.Hits {
			f.matches[h.Ref.ID] = true
			if f.focusHit != nil && sameSearchHit(h, *f.focusHit) {
				selected = i
			}
		}
		if selected >= 0 {
			f.selected = selected
			return
		}
		if !f.search.busy {
			f.focusHit = nil
		}
		if f.focusHit == nil && len(f.search.result.Hits) > 0 {
			v.chooseSearchHit(min(f.selected, len(f.search.result.Hits)-1))
		}
	})
}
func sameSearchHit(a, b conversationsearch.Hit) bool {
	return a.Ref.ID == b.Ref.ID && a.Start == b.Start && a.Ref.Offset == b.Ref.Offset
}
func (v *chatView) chooseSearchHit(i int) {
	f := &v.find
	if i < 0 || i >= len(f.search.result.Hits) {
		return
	}
	f.selected = i
	h := f.search.result.Hits[i]
	f.focusHit = &h
	f.reveal = true
	v.locateSearchHit()
}
func (v *chatView) locateSearchHit() {
	f := &v.find
	if !f.reveal || f.focusHit == nil {
		return
	}
	h := f.focusHit
	i, ok := v.ids[h.Ref.ID]
	if !ok && h.Ref.Kind == "result" {
		for j, r := range v.refs {
			if r.Kind == "tool" && r.CallID == h.Ref.CallID {
				i, ok = j, true
				break
			}
		}
	}
	if !ok {
		return
	}
	if h.Ref.Kind != "result" && v.refs[i].Offset != h.Ref.Offset {
		return
	}
	row := v.rowOf[i]
	v.open[v.refs[i].ID] = true
	v.open["run:"+v.refs[v.rows[row].first].ID] = true
	if h.Ref.Kind == "result" {
		v.open["out:"+v.refs[i].ID] = true
	}
	v.highlight = h.Ref.ID
	v.list.ScrollTo(row, style.Start)
	f.reveal = false
}
func (a *App) stepSearch(v *chatView, step int) {
	f := &v.find
	n := len(f.search.result.Hits)
	if f.search.busy || n == 0 {
		return
	}
	next := f.selected + step
	if next >= n && f.search.result.More {
		f.focusHit = nil
		f.selected = 0
		a.searchChat(v, f.search.offset+n)
		return
	}
	if next < 0 && f.search.offset > 0 {
		f.focusHit = nil
		f.selected = chatSearchPage - 1
		a.searchChat(v, max(0, f.search.offset-chatSearchPage))
		return
	}
	if next >= n {
		return
	}
	if next < 0 {
		return
	}
	v.chooseSearchHit(next)
}

func (a *App) openSearchHit(h conversationsearch.Hit, query string) {
	a.selectSession(h.Source)
	v := a.chatFor(a.state.ActiveSession)
	if v == nil {
		return
	}
	v.terminal = false
	v.outline = true
	v.query = query
	v.find.focusHit = &h
	v.find.reveal = true
	v.find.dirty = true
	v.find.search.query = strings.TrimSpace(query)
	v.find.search.offset = h.Ordinal / chatSearchPage * chatSearchPage
	v.find.focus = false
	v.locateSearchHit()
}

// chatSearchBar shares the top right with the view switch. No modal, and no
// focus changes when results arrive. Narrow panes put it below the switch.
func (a *App) chatSearchBar(v *chatView) {
	modelShow(func() bool { return v.outline }, func() {
		if !v.outline {
			return
		}
		f := &v.find
		bar := ui.Row().Key("chat-search").Style(style.Position(style.Absolute), style.Top(46), style.Right(14), style.Width(400), style.MaxWidth(style.Percent(94)), style.Height(34), style.Gap(4), style.Padding(0, 5, 0, 10), style.Radius(radiusControl), themeStyle(func() style.Attr {
			return style.Background(bgSide)
		}), style.BorderWidth(1), themeStyle(func() style.Attr {
			return style.BorderColor(edge)
		}))
		bar.Children(func() {
			icon("search").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))

			input := ui.TextInputBase(bindField(&v.query)).Placeholder(T("Search conversation")).
				OnTextKey(modelTextKey(func(k ui.TextKey) bool {
					if k.Key != ui.KeyEnter {
						return false
					}
					if k.Mods == ui.Shift {
						a.stepSearch(v, -1)
					} else if k.Mods == 0 {
						a.stepSearch(v, 1)
					} else {
						return false
					}
					return true
				})).Key("chat-find-input").Label(T("Search messages")).Style(style.Grow(1), style.MinWidth(30), themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			})).
				OnChange(modelAction(func() { f.dirty = true })).
				OnShortcut(0, ui.KeyEscape, modelAction(v.closeSearch))
			if f.focus {
				input.Focus()
				f.focus = false
			}
			modelSection(func() any {
				return []any{f.search.busy, v.query, len(f.search.result.Hits), f.search.offset, f.selected, f.search.result.More}
			}, func() {
				if f.search.busy {
					spinner(12)
				} else if v.query != "" {
					label := fmt.Sprintf("%d / %d", 0, 0)
					if n := len(f.search.result.Hits); n > 0 {
						label = fmt.Sprintf("%d / %d", f.search.offset+f.selected+1, f.search.offset+n)
						if f.search.result.More {
							label += "+"
						}
					}
					ui.Text(label).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}), style.SingleLine(true))
				}
			})
			iconButton("find-prev", "up", T("Previous match")).Style(style.Width(24), style.Height(24)).Disabled(modelValue(func() bool {
				return f.search.busy || len(f.search.result.Hits) == 0 || f.search.offset == 0 && f.selected == 0
			})).OnClick(modelAction(func() { a.stepSearch(v, -1) }))
			iconButton("find-next", "down", T("Next match")).Style(style.Width(24), style.Height(24)).Disabled(modelValue(func() bool {
				return f.search.busy || len(f.search.result.Hits) == 0 || !f.search.result.More && f.selected == len(f.search.result.Hits)-1
			})).OnClick(modelAction(func() { a.stepSearch(v, 1) }))
			iconButton("find-close", "close", T("Close messages")).Style(style.Width(24), style.Height(24)).OnClick(modelAction(v.closeSearch))
		})
		modelShow(
			func() bool {
				return f.search.err != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return f.search.err
				})).Style(style.Position(style.Absolute), style.Top(84), style.Right(14), style.MaxWidth(style.Percent(90)), themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(red)
				}), themeStyle(func() style.Attr {
					return style.Background(bgSide)
				}))
			})
	})
}
func (v *chatView) closeSearch() {
	v.outline = false
	v.find.search.stop()
	v.find.matches = nil
	v.find.focusHit = nil
	v.find.dirty = true
}

// Native highlights use bounded text windows. Even a multi-megabyte tool
// result is never laid out whole to reveal a match beyond its usual excerpt.
func (a *App) chatSearchText(v *chatView, r agents.ChatRef, text string, ready bool) bool {
	if !v.outline || v.find.search.query == "" || !ready {
		return false
	}
	f := &v.find
	active := f.focusHit != nil && f.focusHit.Ref.ID == r.ID
	if !f.matches[r.ID] && !active {
		return false
	}
	center := 0
	if active {
		center = min(f.focusHit.Start, len(text))
	}
	start, end := 0, len(text)
	if len(text) > 12000 || center > 1000 {
		start = max(0, center-240)
		end = min(len(text), start+6000)
		for start > 0 && !utf8.RuneStart(text[start]) {
			start--
		}
		for end < len(text) && !utf8.RuneStart(text[end]) {
			end++
		}
	}
	shown := text[start:end]
	if start > 0 {
		ui.Text("…").Style(themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}))
	}
	activeAt := -1
	if active {
		activeAt = f.focusHit.Start - start
	}
	highlightedTextAt(shown, f.search.query, activeAt).Style(themeStyle(func() style.Attr {
		return style.FontSize(textTitle)
	}), style.Width(style.Fill)).Selectable()
	if end < len(text) {
		ui.Text("…").Style(themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}))
	}
	if start > 0 || end < len(text) {
		button("search-full-message", T("Read full message")).Style(style.Height(heightSmall), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		})).OnClick(modelAction(func() { a.openChatRefDetail(v, r, text) }))
	}
	return true
}

// ui.Local retains the spans: no per-frame matching, parsing or allocation
// for an unchanged visible result. The text is already bounded by its caller.
func highlightedText(text, query string) ui.Element {
	return highlightedTextAt(text, query, -1)
}
func highlightedTextAt(text, query string, active int) ui.Element {
	return highlightedTextLayout(text, query, active, false)
}

func highlightedTextLayout(text, query string, active int, singleLine bool) ui.Element {
	box := ui.Column().Key("highlighted-text")
	type cached struct {
		text, query string
		dark        bool
		active      int
		spans       []ui.Span
	}
	cache := &cached{}
	if cache.text != text || cache.query != query || cache.dark != dark || cache.active != active {
		cache.active = active
		cache.text, cache.query, cache.dark = text, query, dark
		cache.spans = nil
		last := 0
		if query != "" {
			re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(query))
			if err == nil {
				for _, p := range re.FindAllStringIndex(text, -1) {
					if p[0] > last {
						cache.spans = append(cache.spans, ui.Span{Text: text[last:p[0]]})
					}
					color := yellow.Alpha(.3)
					if p[0] == active {
						color = yellow.Alpha(.65)
					}
					cache.spans = append(cache.spans, ui.Span{Text: text[p[0]:p[1]], Style: style.Of(style.Background(color), style.TextColor(fg), style.Radius(2))})
					last = p[1]
				}
			}
		}
		if last < len(text) {
			cache.spans = append(cache.spans, ui.Span{Text: text[last:]})
		}
	}
	box.Children(func() {
		label := ui.Spans(cache.spans).Style(style.Width(style.Fill))
		if singleLine {
			label.Style(style.SingleLine(true))
		}
	})
	return box
}

func (a *App) searchScope(s *contentSearch, query string, done func()) {
	for _, scope := range []struct {
		label   string
		current bool
	}{{"All projects", false}, {"Current project", true}} {
		active := s.currentProject == scope.current
		b := button(scope.label, T(scope.label)).Style(style.Height(26), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}))
		if active {
			b.Style(themeStyle(func() style.Attr {
				return style.Background(fillSelected)
			})).Style(themeStyle(func() style.Attr {
				return style.TextColor(fg)
			}))
		}
		b.OnClick(modelAction(func() {
			if s.currentProject == scope.current {
				return
			}
			s.currentProject = scope.current
			s.selected, s.showNames = 0, false
			s.result = conversationsearch.Result{}
			a.globalSearch(s, query, 0, done)
		}))
	}
}
func (a *App) searchStatus(s *contentSearch) {
	if s.busy {
		ui.Row().Style(style.Padding(6, 10), style.Gap(6)).Children(func() {
			spinner(12)
			label := T("Searching conversation content…")
			if s.result.Sources > 0 && s.result.Indexed < s.result.Sources {
				label = Tf("Indexing conversations %d / %d", s.result.Indexed, s.result.Sources)
			}
			ui.Text(label).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		})
	}
	if s.err != "" {
		ui.Text(s.err).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(red)
		}), style.Padding(6))
	}
	if s.result.Skipped > 0 {
		ui.Text(Tf("%d conversations unavailable", s.result.Skipped)).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}), style.Padding(6))
	}
}

func (a *App) sidebarSearchResults() {
	modelSection(func() any {
		s := &a.sideSearch
		return []any{a.search, s.currentProject, s.busy, s.err, s.result, s.offset, s.selected, s.showNames}
	}, a.sidebarSearchRows)
}
func (a *App) sidebarSearchRows() {
	s := &a.sideSearch
	ui.Row().Style(style.Padding(2, 8), style.Gap(4)).Children(func() { a.searchScope(s, a.search, nil) })
	a.searchStatus(s)
	items := a.sidebarSearchItems()
	keys := paletteItemKeys(items)
	a.searchList.Key = func(i int) any { return keys[i] }
	rowMotion := searchRowMotion()
	indexedList(
		&a.searchList, func() int {
			return len(items)
		}, func(i int) {
			it := items[i]
			if i == 0 || sidebarSearchGroup(it) != sidebarSearchGroup(items[i-1]) {
				ui.Text(T(sidebarSearchGroup(it))).Style(themeStyle(func() style.Attr {
					return style.FontSize(textMicro)
				}), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}), style.Padding(8, 9, 3, 9))
			}
			label := it.Label
			if label == "" {
				label = it.Title
			}
			b := ui.ButtonBase().Key(keys[i]).Label(label).Style(style.Width(style.Fill), style.Padding(7, 9, 7, 9+float32(min(it.Depth, 8)*sessionIndent)), style.Radius(radiusControl)).Style(rowMotion)
			b.Style(themeStyle(func() style.
				Attr {
				return style.Hover(

					style.Background(fillHover))
			}))

			if i == s.selected {
				b.Style(themeStyle(func() style.Attr {
					return style.Background(fillSelected)
				}))
			}
			b.Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
						if it.Icon != "" {
							icon(it.Icon).Style(style.Width(15), style.Height(15), themeStyle(func() style.Attr {
								return style.TextColor(muted)
							}))
						}
						title := highlightedTextLayout(it.Title, strings.TrimSpace(a.search), -1, true).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(fg)
						}), style.Grow(1), style.MinWidth(0))
						if it.Icon == "folder" {
							title.Style(style.FontWeight(600))
						}
						if it.Hint != "" {
							ui.Text(it.Hint).Style(themeStyle(func() style.Attr {
								return style.FontSize(textMicro)
							}), themeStyle(func() style.Attr {
								return style.TextColor(faint)
							}), style.SingleLine(true), style.MaxWidth(75))
						}
					})
					if it.Hit != nil {
						highlightedText(it.Hit.Snippet, s.query).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), style.MaxHeight(48), style.Overflow(style.Clip))
					}
				})
			}).OnClick(modelAction(func() { s.selected = i; it.Run() }))
		}).Key("search-results").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 6)).Children(func() {
		if len(items) == 0 && !s.busy {
			ui.Text(T("No matches")).Style(style.Padding(12), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		}
	})
	if s.offset > 0 || s.result.More {
		ui.Row().Style(style.Padding(6), style.Gap(6)).Children(func() {
			button("search-prev", T("Previous")).Style(style.Height(28)).Disabled(s.offset == 0 || s.busy).OnClick(modelAction(func() { a.globalSearch(s, a.search, max(0, s.offset-globalSearchPage), nil) }))
			button("search-next", T("Next")).Style(style.Height(28)).Disabled(!s.result.More || s.busy).OnClick(modelAction(func() { a.globalSearch(s, a.search, s.offset+len(s.result.Hits), nil) }))
		})
	}
}

func sidebarSearchGroup(it paletteItem) string {
	if it.Hit != nil {
		return "Conversation content"
	}
	if it.Icon == "folder" {
		return "Projects"
	}
	return "Sessions"
}

func (a *App) openSearchProject(id string) {
	a.search, a.searchOpen = "", false
	a.sideSearch.stop()
	a.selectProject(id)
}

func (a *App) sidebarSearchKey(k ui.TextKey) bool {
	if k.Key == ui.KeyEscape {
		a.search = ""
		a.searchOpen = false
		a.sideSearch.stop()
		return true
	}
	items := a.sidebarSearchItems()
	if len(items) == 0 {
		return false
	}
	s := &a.sideSearch
	switch k.Key {
	case ui.KeyDown:
		s.selected = (s.selected + 1) % len(items)
	case ui.KeyUp:
		s.selected = (s.selected + len(items) - 1) % len(items)
	case ui.KeyEnter:
		if k.Mods != 0 {
			return false
		}
		items[min(s.selected, len(items)-1)].Run()
		return true
	default:
		return false
	}
	a.searchList.ScrollIntoView(s.selected)
	return true
}

// Rebuild result rows only when the query or results change, never per frame.
func (a *App) sidebarSearchItems() []paletteItem {
	s := &a.sideSearch
	project := ""
	if s.currentProject {
		project = a.state.ActiveProject
	}
	if s.rows != nil && s.rowsVersion == s.version && s.rowsQuery == a.search && s.rowsRevision == a.contentRevision && s.rowsProject == project && s.rowsScoped == s.currentProject {
		return s.rows
	}
	if s.rowsQuery != a.search || s.rowsProject != project || s.rowsScoped != s.currentProject {
		s.showNames, s.selected = false, 0
		a.searchList.ScrollTo(0, style.Start)
	}
	items := make([]paletteItem, 0, 80)
	query := strings.TrimSpace(a.search)
	lowerQuery := strings.ToLower(query)
	// Project matches are independent of their sessions and always come first.
	for _, p := range a.state.Projects {
		if (project == "" || p.ID == project) && strings.Contains(strings.ToLower(p.Name), lowerQuery) {
			items = append(items, paletteItem{Title: p.Name, Label: Tf("Project %s", p.Name), Icon: "folder", Run: func() { a.openSearchProject(p.ID) }})
		}
	}
	names := make([]paletteItem, 0, 16)
	projectName := ""
	for _, r := range a.sidebarRows() {
		if r.Project != nil {
			projectName = r.Project.Name
		}
		if r.Session != nil {
			v := *r.Session
			if !s.currentProject || v.ProjectID == a.state.ActiveProject {
				depth := r.Depth
				if len(a.checkoutGroups[v.ProjectID]) > 0 {
					depth--
				}
				names = append(names, paletteItem{Title: v.Name, Hint: projectName, Label: Tf("Session %s", v.Name), Icon: "chat", Depth: max(0, depth), Run: func() { a.selectSession(v.ID) }})
			}
		}
	}
	cut := min(6, len(names))
	// Keep each parent/child path together when shortening the session group.
	for cut < len(names) && names[cut].Depth > 0 {
		cut++
	}
	if s.showNames {
		cut = len(names)
	}
	items = append(items, names[:cut]...)
	if cut < len(names) {
		items = append(items, paletteItem{Title: Tf("Show more · %d", len(names)-cut), Icon: "down", Run: func() { s.showNames = true; s.rows = nil }})
	}
	for _, hit := range s.result.Hits {
		h := hit
		if session := a.state.Session(h.Source); session != nil {
			hint := ""
			if p := a.state.Project(session.ProjectID); p != nil {
				hint = p.Name
			}
			items = append(items, paletteItem{Title: session.Name, Hint: hint, Icon: "chat", Hit: &h, Run: func() { a.openSearchHit(h, query) }})
		}
	}
	s.rows, s.rowsVersion, s.rowsQuery = items, s.version, a.search
	s.rowsRevision = a.contentRevision
	s.rowsProject, s.rowsScoped = project, s.currentProject
	s.selected = min(s.selected, max(0, len(items)-1))
	return items
}
