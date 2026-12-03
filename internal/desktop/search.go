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
	v.list.ScrollTo(row, ui.Start)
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
func (a *App) chatSearchBar(c *ui.Context, v *chatView) {
	if !v.outline {
		return
	}
	f := &v.find
	bar := ui.Row(c.Key("chat-search")).Absolute().Top(46).Right(14).Width(400).MaxWidthPercent(94).Height(34).Gap(4).Padding(0, 5, 0, 10).Radius(radiusControl).Background(bgSide).Border(1, edge)
	bar.Children(func() {
		icon(c, "search").Size(14, 14).TextColor(muted)
		input := ui.TextInputBase(c.Key("chat-find-input"), &v.query).Label(T("Search messages")).Placeholder(T("Search conversation")).Grow(1).MinWidth(30).FontSize(textSmall).
			OnChange(func() { f.dirty = true }).OnTextKey(func(k ui.TextKey) bool {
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
		}).
			OnShortcut(0, ui.KeyEscape, func() { v.closeSearch() })
		if f.focus {
			input.Focus()
			f.focus = false
		}
		if f.search.busy {
			spinner(c, 12)
		} else if v.query != "" {
			label := fmt.Sprintf("%d / %d", 0, 0)
			if n := len(f.search.result.Hits); n > 0 {
				label = fmt.Sprintf("%d / %d", f.search.offset+f.selected+1, f.search.offset+n)
				if f.search.result.More {
					label += "+"
				}
			}
			ui.Text(c, label).FontSize(textMicro).TextColor(muted).SingleLine()
		}
		iconButton(c, "find-prev", "up", T("Previous match")).Size(24, 24).Disabled(f.search.busy || len(f.search.result.Hits) == 0 || f.search.offset == 0 && f.selected == 0).OnClick(func() { a.stepSearch(v, -1) })
		iconButton(c, "find-next", "down", T("Next match")).Size(24, 24).Disabled(f.search.busy || len(f.search.result.Hits) == 0 || !f.search.result.More && f.selected == len(f.search.result.Hits)-1).OnClick(func() { a.stepSearch(v, 1) })
		iconButton(c, "find-close", "close", T("Close messages")).Size(24, 24).OnClick(v.closeSearch)
	})
	if f.search.err != "" {
		ui.Text(c, f.search.err).Absolute().Top(84).Right(14).MaxWidthPercent(90).FontSize(textSmall).TextColor(red).Background(bgSide)
	}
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
func (a *App) chatSearchText(c *ui.Context, v *chatView, r agents.ChatRef, text string, ready bool) bool {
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
		ui.Text(c, "…").TextColor(faint)
	}
	activeAt := -1
	if active {
		activeAt = f.focusHit.Start - start
	}
	highlightedTextAt(c, shown, f.search.query, activeAt).FontSize(textTitle).FillWidth().Selectable()
	if end < len(text) {
		ui.Text(c, "…").TextColor(faint)
	}
	if start > 0 || end < len(text) {
		button(c, "search-full-message", T("Read full message")).Height(heightSmall).FontSize(textSmall).OnClick(func() { a.openChatRefDetail(v, r, text) })
	}
	return true
}

// ui.Local retains the spans: no per-frame matching, parsing or allocation
// for an unchanged visible result. The text is already bounded by its caller.
func highlightedText(c *ui.Context, text, query string) ui.Element {
	return highlightedTextAt(c, text, query, -1)
}
func highlightedTextAt(c *ui.Context, text, query string, active int) ui.Element {
	return highlightedTextLayout(c, text, query, active, false)
}

func highlightedTextLayout(c *ui.Context, text, query string, active int, singleLine bool) ui.Element {
	box := ui.Column(c.Key("highlighted-text"))
	type cached struct {
		text, query string
		dark        bool
		active      int
		spans       []ui.Span
	}
	cache := ui.Local(box, "spans", func() cached { return cached{} })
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
					cache.spans = append(cache.spans, ui.Span{Text: text[p[0]:p[1]], Background: color, Color: fg, Radius: 2})
					last = p[1]
				}
			}
		}
		if last < len(text) {
			cache.spans = append(cache.spans, ui.Span{Text: text[last:]})
		}
	}
	box.Children(func() {
		label := ui.RichText(c, cache.spans...).FillWidth()
		if singleLine {
			label.SingleLine()
		}
	})
	return box
}

func (a *App) searchScope(c *ui.Context, s *contentSearch, query string, done func()) {
	for _, scope := range []struct {
		label   string
		current bool
	}{{"All projects", false}, {"Current project", true}} {
		active := s.currentProject == scope.current
		b := button(c, scope.label, T(scope.label)).Height(26).FontSize(textSmall)
		if active {
			b.Background(fillSelected).TextColor(fg)
		}
		b.OnClick(func() {
			if s.currentProject == scope.current {
				return
			}
			s.currentProject = scope.current
			s.selected, s.showNames = 0, false
			s.result = conversationsearch.Result{}
			a.globalSearch(s, query, 0, done)
		})
	}
}
func (a *App) searchStatus(c *ui.Context, s *contentSearch) {
	if s.busy {
		ui.Row(c).Padding(6, 10).Gap(6).Children(func() {
			spinner(c, 12)
			label := T("Searching conversation content…")
			if s.result.Sources > 0 && s.result.Indexed < s.result.Sources {
				label = Tf("Indexing conversations %d / %d", s.result.Indexed, s.result.Sources)
			}
			ui.Text(c, label).FontSize(textSmall).TextColor(muted)
		})
	}
	if s.err != "" {
		ui.Text(c, s.err).FontSize(textSmall).TextColor(red).Padding(6)
	}
	if s.result.Skipped > 0 {
		ui.Text(c, Tf("%d conversations unavailable", s.result.Skipped)).FontSize(textSmall).TextColor(muted).Padding(6)
	}
}

func (a *App) sidebarSearchResults(c *ui.Context) {
	s := &a.sideSearch
	ui.Row(c).Padding(2, 8).Gap(4).Children(func() { a.searchScope(c, s, a.search, nil) })
	a.searchStatus(c, s)
	items := a.sidebarSearchItems()
	keys := paletteItemKeys(items)
	a.searchList.Key = func(i int) any { return keys[i] }
	rowMotion := searchRowMotion(c)
	ui.List(c.Key("search-results"), &a.searchList, len(items), func(i int) {
		it := items[i]
		if i == 0 || sidebarSearchGroup(it) != sidebarSearchGroup(items[i-1]) {
			ui.Text(c, T(sidebarSearchGroup(it))).FontSize(textMicro).TextColor(faint).Padding(8, 9, 3, 9)
		}
		label := it.Label
		if label == "" {
			label = it.Title
		}
		b := ui.ButtonBase(c.Key(keys[i])).Label(label).FillWidth().Padding(7, 9, 7, 9+float32(min(it.Depth, 8)*sessionIndent)).Radius(radiusControl).Transition(rowMotion)
		if b.Hovered() {
			b.Background(fillHover)
		}
		if i == s.selected {
			b.Background(fillSelected)
		}
		b.Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					if it.Icon != "" {
						icon(c, it.Icon).Size(15, 15).TextColor(muted)
					}
					title := highlightedTextLayout(c, it.Title, strings.TrimSpace(a.search), -1, true).FontSize(textSmall).TextColor(fg).Grow(1).MinWidth(0)
					if it.Icon == "folder" {
						title.FontWeight(600)
					}
					if it.Hint != "" {
						ui.Text(c, it.Hint).FontSize(textMicro).TextColor(faint).SingleLine().MaxWidth(75)
					}
				})
				if it.Hit != nil {
					highlightedText(c, it.Hit.Snippet, s.query).FontSize(textSmall).MaxHeight(48).Clip()
				}
			})
		}).OnClick(func() { s.selected = i; it.Run() })
	}).Grow(1).MinHeight(0).Padding(0, 6).Children(func() {
		if len(items) == 0 && !s.busy {
			ui.Text(c, T("No matches")).Padding(12).TextColor(muted)
		}
	})
	if s.offset > 0 || s.result.More {
		ui.Row(c).Padding(6).Gap(6).Children(func() {
			button(c, "search-prev", T("Previous")).Height(28).Disabled(s.offset == 0 || s.busy).OnClick(func() { a.globalSearch(s, a.search, max(0, s.offset-globalSearchPage), nil) })
			button(c, "search-next", T("Next")).Height(28).Disabled(!s.result.More || s.busy).OnClick(func() { a.globalSearch(s, a.search, s.offset+len(s.result.Hits), nil) })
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
		a.searchList.ScrollTo(0, ui.Start)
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
