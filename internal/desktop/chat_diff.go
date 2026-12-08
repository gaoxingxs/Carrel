package desktop

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type chatFileDiff struct {
	name                         string
	state                        *editor.DiffState
	added, removed, lines, bytes int
}

// Called only by the message reader, and only for a requested tool body.
// Historical edits come from the tool record, never today's working tree.
func chatDiffs(tool, text string) []chatFileDiff {
	if len(text) > 512<<10 || strings.Count(text, "\n") > 10000 {
		return nil
	}
	name := strings.ToLower(tool)
	if i := strings.LastIndexAny(name, ".:"); i >= 0 {
		name = name[i+1:]
	}
	var args struct {
		Patch, Input, FilePath string
		Path                   string
		FileName               string `json:"file_path"`
		Old                    string `json:"old_string"`
		New                    string `json:"new_string"`
		OldText, NewText       string
		Edits                  []struct {
			Old string `json:"old_string"`
			New string `json:"new_string"`
		}
	}
	_ = json.Unmarshal([]byte(text), &args)
	if name == "apply_patch" || name == "applypatch" || name == "patch" {
		patch := text
		if args.Patch != "" {
			patch = args.Patch
		} else if args.Input != "" {
			patch = args.Input
		}
		if strings.Count(patch, "\n") > 10000 {
			return nil
		}
		partial := strings.HasPrefix(strings.TrimSpace(patch), "*** Begin Patch")
		var files []editor.FilePatch
		if partial {
			files = chatApplyPatch(patch)
		} else {
			var err error
			files, err = editor.ParsePatch(patch)
			if err != nil {
				return nil
			}
		}
		if len(files) > 64 {
			return nil
		}
		var out []chatFileDiff
		for _, f := range files {
			d := &editor.DiffState{Layout: editor.DiffUnified, NoLineNumbers: partial}
			d.SetPatch(f)
			if partial {
				d.RenderSeparator = chatPatchSeparator
			}
			label := f.NewName
			if label == "" {
				label = f.OldName + " · " + T("Deleted")
			} else if f.OldName == "" {
				label += " · " + T("Added")
			} else if f.OldName != f.NewName {
				label = f.OldName + " → " + f.NewName
			}
			a, r := d.Stats()
			lines := 0
			for _, h := range f.Hunks {
				lines += len(h.Lines) + 1
			}
			out = append(out, chatFileDiff{label, d, a, r, lines, d.Old.Len() + d.New.Len()})
		}
		return out
	}
	if name != "edit" && name != "multiedit" && name != "edit_file" {
		return nil
	}
	path := args.FileName
	if path == "" {
		path = args.FilePath
	}
	if path == "" {
		path = args.Path
	}
	if path == "" || len(args.Edits) > 64 {
		return nil
	}
	if len(args.Edits) == 0 {
		old, next := args.Old, args.New
		if old == "" && next == "" {
			old, next = args.OldText, args.NewText
		}
		args.Edits = append(args.Edits, struct {
			Old string `json:"old_string"`
			New string `json:"new_string"`
		}{old, next})
	}
	var out []chatFileDiff
	for _, e := range args.Edits {
		if strings.Count(e.Old, "\n")+strings.Count(e.New, "\n") > 10000 {
			return nil
		}
		if e.Old == e.New {
			continue
		}
		d := &editor.DiffState{Old: editor.NewBuffer(e.Old), New: editor.NewBuffer(e.New), Layout: editor.DiffUnified, NoLineNumbers: true}
		d.Old.SetLanguage(editor.LanguageFor(path))
		d.New.SetLanguage(editor.LanguageFor(path))
		a, r := d.Stats()
		out = append(out, chatFileDiff{path, d, a, r, strings.Count(e.Old, "\n") + strings.Count(e.New, "\n") + 2, len(e.Old) + len(e.New)})
	}
	return out
}

func chatPatchSeparator(sep ui.Element, s *editor.DiffSeparator) {
	if s.Lines == 0 {
		if _, section, ok := strings.Cut(strings.TrimPrefix(s.Header, "@@"), "@@"); ok {
			s.Header = "@@" + section
		}
	}
	editor.DefaultSeparator(sep, s)
}

// apply_patch omits absolute line numbers. Preserve its context/hunks but
// hide synthesized gutter numbers instead of pretending these are full files.
func chatApplyPatch(text string) []editor.FilePatch {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n"), "\n")
	if len(lines) < 3 || lines[0] != "*** Begin Patch" || lines[len(lines)-1] != "*** End Patch" {
		return nil
	}
	var files []editor.FilePatch
	var f *editor.FilePatch
	var h *editor.PatchHunk
	old, next := 1, 1
	for _, line := range lines[1 : len(lines)-1] {
		kind, path := "", ""
		for _, k := range []string{"Update", "Add", "Delete"} {
			if p, ok := strings.CutPrefix(line, "*** "+k+" File: "); ok {
				kind, path = k, p
				break
			}
		}
		if kind != "" {
			if path == "" || len(files) >= 64 {
				return nil
			}
			files = append(files, editor.FilePatch{OldName: path, NewName: path})
			f, h, old, next = &files[len(files)-1], nil, 1, 1
			if kind == "Add" {
				f.OldName = ""
			}
			if kind == "Delete" {
				f.NewName = ""
			}
			continue
		}
		if f == nil {
			return nil
		}
		if path, ok := strings.CutPrefix(line, "*** Move to: "); ok {
			if path == "" {
				return nil
			}
			f.NewName = path
			continue
		}
		if line == "*** End of File" {
			continue
		}
		if strings.HasPrefix(line, "@@") {
			f.Hunks = append(f.Hunks, editor.PatchHunk{OldStart: old, NewStart: next, Section: strings.TrimSpace(strings.TrimPrefix(line, "@@"))})
			h = &f.Hunks[len(f.Hunks)-1]
			continue
		}
		if line == "" || !strings.ContainsRune(" +-", rune(line[0])) || f.NewName == "" {
			return nil
		}
		if h == nil {
			f.Hunks = append(f.Hunks, editor.PatchHunk{OldStart: old, NewStart: next})
			h = &f.Hunks[len(f.Hunks)-1]
		}
		h.Lines = append(h.Lines, line)
		if line[0] != '+' {
			h.OldLines++
			old++
		}
		if line[0] != '-' {
			h.NewLines++
			next++
		}
	}
	return files
}

func (a *App) chatToolDiff(v *chatView, id, text string) bool {
	b := v.bodies[id]
	if len(b.diffs) == 0 {
		return false
	}
	for i, f := range b.diffs {
		ui.Column().Key(i).Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				ui.Text(modelValue(func() string {
					return f.name
				})).Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), style.Grow(1), style.MinWidth(0)).Selectable()
				modelShow(func() bool {
					return f.added+f.removed > 0
				}, func() {
					ui.Textf("+%d", f.added).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(green)
					}))
					ui.Textf("−%d", f.removed).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(red)
					}))
				})
			})
			if f.lines > 0 {
				options := modelValue(func() struct {
					font  editor.Font
					theme *editor.Theme
				} {
					return struct {
						font  editor.Font
						theme *editor.Theme
					}{editor.Font{Family: a.monoFont(), Size: textBody}, a.codeTheme()}
				})
				ui.Watch(options.Get, func(v, _ struct {
					font  editor.Font
					theme *editor.Theme
				}) {
					f.state.Font, f.state.Theme = v.font, v.theme
					f.state.Refresh()
				})
				editor.DiffView(f.state).Key("chat-file-diff").Label(modelValue(func() string {
					return Tf("Changes in %s", f.name)
				})).Style(style.Width(style.Fill)).Style(style.Height(float32(min(340, max(90, f.lines*20+38)))))
			}
		})
	}
	button("raw-tool-input", T("View tool input")).Style(style.Height(heightSmall), themeStyle(func() style.Attr {
		return style.FontSize(textSmall)
	})).OnClick(modelAction(func() { a.openChatSource(v, text) }))
	return true
}
