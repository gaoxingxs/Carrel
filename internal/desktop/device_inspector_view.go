package desktop

import (
	"fmt"
	"slices"
	"strings"

	"carrel/internal/remote"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) deviceCenterAndInspector(v *deviceView) {
	if v == nil {
		return
	}
	modelDynamic(func() bool { return v.inspector.open }, func(open bool) {
		if !open {
			a.deviceCenter(v)
			return
		}
		pct := a.state.CenterPercent
		if pct < 40 || pct > 85 {
			pct = 68
		}
		splitSize := ui.NewSignal(pct)
		ui.SplitPercent(splitSize, func() { a.deviceCenter(v) }, func() { a.deviceInspector(v) }).
			Gap(paneGap).Reset(68).Key("device-inspector-split:"+v.target.ID).
			Style(s.Width(s.Fill), s.Height(s.Fill))
	})
}

func (a *App) deviceInspector(v *deviceView) {
	ins := &v.inspector
	card(ui.Column().Key("device-inspector:"+v.target.ID).Style(s.Width(s.Fill), s.Height(s.Fill)), &bgSide).Children(func() {
		// Tab bar + refresh + close
		ui.Row().Key("remote-inspector-tabs").Style(s.NoShrink(true), s.Padding(6, 8), s.Gap(4), s.Align(s.Center)).Children(func() {
			tabBtn := func(id, label string) {
				active := func() bool { return ins.tab == id || (id == "files" && ins.tab == "") }
				b := ui.ButtonBase().Key("remote-tab-"+id).Label(label).Style(
					s.Height(26), s.Padding(0, 9), s.Radius(radiusControl),
					themeStyle(func() s.Attr { return s.TextColor(muted) }),
					styleWhen(active, func() s.Attr { return s.Of(s.Background(fillActive), s.TextColor(accentInk)) }),
					fade,
				)
				b.Children(func() {
					ui.Text(label).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), s.FontWeight(500), s.SingleLine(true))
				}).OnClick(modelAction(func() { a.setDeviceInspectorTab(v, id) }))
			}
			tabBtn("files", T("Files"))
			tabBtn("changes", T("Changes"))
			tabBtn("graph", T("Graph"))
			ui.Spacer()
			iconButton("remote-inspector-refresh", "refresh", T("Refresh")).Style(s.Width(24), s.Height(24)).OnClick(modelAction(func() {
				a.syncDeviceInspector(v, true)
			}))
			iconButton("remote-inspector-close", "close", T("Close")).Style(s.Width(24), s.Height(24)).OnClick(modelAction(func() {
				v.inspector.open = false
			}))
		})

		modelDynamic(func() string {
			if ins.tab == "" {
				return "files"
			}
			return ins.tab
		}, func(tab string) {
			switch tab {
			case "changes":
				a.deviceInspectorChanges(v)
			case "graph":
				a.deviceInspectorGraph(v)
			default:
				a.deviceInspectorFiles(v)
			}
		})
	})
}

func (a *App) deviceInspectorFiles(v *deviceView) {
	ins := &v.inspector
	modelSection(func() any {
		return []any{
			v.state,
			slices.Clone(v.capabilities),
			ins.targetProject,
			ins.targetCheckout,
			ins.dirPath,
			ins.dirLoading,
			ins.dirErr,
			len(ins.entries),
			ins.filePath,
			ins.fileLoading,
			ins.fileErr,
			ins.fileContent != nil,
		}
	}, func() {
		if !slices.Contains(v.capabilities, remote.CapabilityFiles) {
			ui.Text(T("This device does not support remote file inspection")).Style(
				themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
				themeStyle(func() s.Attr { return s.TextColor(muted) }),
				s.Padding(12),
			)
			return
		}
		if ins.targetProject == "" {
			ui.Text(T("Select a remote project to inspect files")).Style(
				themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
				themeStyle(func() s.Attr { return s.TextColor(muted) }),
				s.Padding(12),
			)
			return
		}

		// File preview mode
		if ins.filePath != "" {
			ui.Column().Key("remote-file-preview").Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 10, 10, 10), s.Gap(6)).Children(func() {
				ui.Row().Style(s.NoShrink(true), s.Gap(6), s.Align(s.Center)).Children(func() {
					button("remote-file-back", T("Back")).Style(s.Height(24)).OnClick(modelAction(func() {
						ins.filePath, ins.fileToken, ins.fileLoading, ins.fileErr, ins.fileContent = "", "", false, "", nil
					}))
					ui.Text(ins.filePath).Style(
						themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
						s.FontWeight(500), s.SingleLine(true), s.Grow(1), s.MinWidth(0),
					).Tooltip(ins.filePath)
				})
				if ins.fileLoading {
					ui.Text(T("Loading…")).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(muted) }))
					return
				}
				if ins.fileErr != "" {
					ui.Text(ins.fileErr).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(red) }))
					return
				}
				if fc := ins.fileContent; fc != nil {
					if fc.Binary {
						ui.Text(Tf("Binary file (%d bytes)", fc.Size)).Style(
							themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
							themeStyle(func() s.Attr { return s.TextColor(muted) }),
						)
						return
					}
					if fc.Truncated {
						ui.Text(T("Preview truncated")).Style(
							themeStyle(func() s.Attr { return s.FontSize(textMicro) }),
							themeStyle(func() s.Attr { return s.TextColor(yellow) }),
						)
					}
					ui.ScrollView().Key("remote-file-scroll").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
						ui.Text(fc.Content).Style(
							s.Font(a.monoFont()),
							themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
							s.Width(s.Fill),
						).Selectable()
					})
				}
			})
			return
		}

		// Directory listing mode
		ui.Column().Key("remote-files-list").Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 6, 8, 6), s.Gap(2)).Children(func() {
			if ins.dirPath != "" {
				ui.Row().Style(s.NoShrink(true), s.Gap(6), s.Padding(0, 4, 4, 4), s.Align(s.Center)).Children(func() {
					button("remote-dir-up", "..").Style(s.Height(24)).OnClick(modelAction(func() {
						a.requestDeviceFilesList(v, parentRelPath(ins.dirPath))
					}))
					ui.Text(ins.dirPath).Style(
						themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
						themeStyle(func() s.Attr { return s.TextColor(muted) }),
						s.SingleLine(true), s.Grow(1), s.MinWidth(0),
					)
				})
			}
			if ins.dirLoading {
				ui.Text(T("Loading…")).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(muted) }), s.Padding(8))
				return
			}
			if ins.dirErr != "" {
				ui.Text(ins.dirErr).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(red) }), s.Padding(8))
				return
			}
			if len(ins.entries) == 0 {
				ui.Text(T("Empty folder")).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(muted) }), s.Padding(8))
				return
			}
			ui.ScrollView().Key("remote-dir-scroll").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
					for _, e := range ins.entries {
						entry := e
						navButton("rf:"+entry.Path, entry.Name, false).Style(s.Height(26), s.Padding(0, 8), s.Gap(6)).Children(func() {
							glyph := "file"
							if entry.Dir {
								glyph = "folder"
							}
							icon(glyph).Style(s.Width(14), s.Height(14), themeStyle(func() s.Attr { return s.TextColor(muted) }))
							ui.Text(entry.Name).Style(
								themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
								s.SingleLine(true), s.Grow(1), s.MinWidth(0),
							)
						}).OnClick(modelAction(func() {
							if entry.Dir {
								a.requestDeviceFilesList(v, entry.Path)
							} else {
								a.requestDeviceFileRead(v, entry.Path)
							}
						}))
					}
				})
			})
		})
	})
}

func (a *App) deviceInspectorChanges(v *deviceView) {
	ins := &v.inspector
	modelSection(func() any {
		return []any{
			v.state,
			slices.Clone(v.capabilities),
			ins.targetProject,
			ins.targetCheckout,
			ins.statusLoading,
			ins.statusErr,
			ins.status.Branch,
			len(ins.status.Changes),
			ins.diffPath,
			ins.diffStaged,
			ins.diffLoading,
			ins.diffErr,
			len(ins.diffText),
		}
	}, func() {
		if !slices.Contains(v.capabilities, remote.CapabilityGit) {
			ui.Text(T("This device does not support remote Git inspection")).Style(
				themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
				themeStyle(func() s.Attr { return s.TextColor(muted) }),
				s.Padding(12),
			)
			return
		}
		if ins.targetProject == "" {
			ui.Text(T("Select a remote project to inspect Git")).Style(
				themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
				themeStyle(func() s.Attr { return s.TextColor(muted) }),
				s.Padding(12),
			)
			return
		}
		ui.Column().Key("remote-git-changes").Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 8, 8, 8), s.Gap(6)).Children(func() {
			if ins.status.Branch != "" {
				ui.Row().Style(s.NoShrink(true), s.Gap(6), s.Align(s.Center)).Children(func() {
					icon("branch").Style(s.Width(13), s.Height(13), themeStyle(func() s.Attr { return s.TextColor(muted) }))
					ui.Text(ins.status.Branch).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), s.FontWeight(500), s.SingleLine(true))
				})
			}
			if ins.statusLoading {
				ui.Text(T("Loading…")).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(muted) }))
				return
			}
			if ins.statusErr != "" {
				ui.Text(ins.statusErr).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(red) }))
				return
			}
			if len(ins.status.Changes) == 0 {
				ui.Text(T("Working tree clean")).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(muted) }))
				return
			}
			ui.ScrollView().Key("remote-changes-scroll").Style(s.MaxHeight(220), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
					for _, ch := range ins.status.Changes {
						c := ch
						staged := c.Index != "" && c.Index != " " && c.Index != "?"
						wantStaged := staged && (c.Worktree == " " || c.Worktree == "")
						badge := strings.TrimSpace(c.Index + c.Worktree)
						if badge == "" {
							badge = "M"
						}
						selected := ins.diffPath == c.Path && ins.diffStaged == wantStaged
						navButton("rgc:"+c.Path, c.Path, selected).Style(s.Height(26), s.Padding(0, 8), s.Gap(6)).Children(func() {
							ui.Text(badge).Style(
								s.Font(a.monoFont()),
								themeStyle(func() s.Attr { return s.FontSize(textMicro) }),
								themeStyle(func() s.Attr { return s.TextColor(yellow) }),
								s.Width(18),
							)
							ui.Text(c.Path).Style(
								themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
								s.SingleLine(true), s.Grow(1), s.MinWidth(0),
							).Tooltip(c.Path)
						}).OnClick(modelAction(func() {
							a.requestDeviceGitDiff(v, c.Path, wantStaged)
						}))
					}
				})
			})

			if ins.diffPath != "" {
				ui.Column().Key("remote-diff-pane").Style(s.Grow(1), s.MinHeight(0), s.Gap(4)).Children(func() {
					ui.Text(ins.diffPath).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), s.FontWeight(600), s.SingleLine(true))
					if ins.diffLoading {
						ui.Text(T("Loading…")).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(muted) }))
					} else if ins.diffErr != "" {
						ui.Text(ins.diffErr).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(red) }))
					} else {
						if ins.diffTruncated {
							ui.Text(T("Preview truncated")).Style(themeStyle(func() s.Attr { return s.FontSize(textMicro) }), themeStyle(func() s.Attr { return s.TextColor(yellow) }))
						}
						ui.ScrollView().Key("remote-diff-scroll").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
							ui.Text(ins.diffText).Style(
								s.Font(a.monoFont()),
								themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
								s.Width(s.Fill),
							).Selectable()
						})
					}
				})
			}
		})
	})
}

func (a *App) deviceInspectorGraph(v *deviceView) {
	ins := &v.inspector
	modelSection(func() any {
		return []any{
			v.state,
			slices.Clone(v.capabilities),
			ins.targetProject,
			ins.targetCheckout,
			ins.graphLoading,
			ins.graphErr,
			len(ins.commits),
			ins.commitHash,
			ins.commitLoading,
			ins.commitErr,
			ins.commitDetail != nil,
		}
	}, func() {
		if !slices.Contains(v.capabilities, remote.CapabilityGit) {
			ui.Text(T("This device does not support remote Git inspection")).Style(
				themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
				themeStyle(func() s.Attr { return s.TextColor(muted) }),
				s.Padding(12),
			)
			return
		}
		if ins.targetProject == "" {
			ui.Text(T("Select a remote project to inspect Git")).Style(
				themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
				themeStyle(func() s.Attr { return s.TextColor(muted) }),
				s.Padding(12),
			)
			return
		}
		ui.Column().Key("remote-git-graph").Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 8, 8, 8), s.Gap(6)).Children(func() {
			if ins.graphLoading {
				ui.Text(T("Loading…")).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(muted) }))
				return
			}
			if ins.graphErr != "" {
				ui.Text(ins.graphErr).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(red) }))
				return
			}
			if len(ins.commits) == 0 {
				ui.Text(T("No commits")).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(muted) }))
				return
			}
			ui.ScrollView().Key("remote-graph-scroll").Style(s.MaxHeight(240), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
					for _, cm := range ins.commits {
						c := cm
						selected := ins.commitHash == c.Hash
						navButton("rgg:"+c.Hash, c.Subject, selected).Style(s.Height(28), s.Padding(0, 8), s.Gap(6)).Children(func() {
							ui.Text(c.Short).Style(
								s.Font(a.monoFont()),
								themeStyle(func() s.Attr { return s.FontSize(textMicro) }),
								themeStyle(func() s.Attr { return s.TextColor(faint) }),
								s.NoShrink(true),
							)
							ui.Text(c.Subject).Style(
								themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
								s.SingleLine(true), s.Grow(1), s.MinWidth(0),
							).Tooltip(fmt.Sprintf("%s · %s", c.Author, c.Subject))
						}).OnClick(modelAction(func() {
							a.requestDeviceGitCommit(v, c.Hash)
						}))
					}
				})
			})

			if ins.commitHash != "" {
				ui.Column().Key("remote-commit-detail").Style(s.Grow(1), s.MinHeight(0), s.Gap(4)).Children(func() {
					if ins.commitLoading {
						ui.Text(T("Loading…")).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(muted) }))
					} else if ins.commitErr != "" {
						ui.Text(ins.commitErr).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), themeStyle(func() s.Attr { return s.TextColor(red) }))
					} else if d := ins.commitDetail; d != nil {
						ui.ScrollView().Key("remote-commit-scroll").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
								ui.Text(d.Message).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), s.FontWeight(500)).Selectable()
								if len(d.Files) > 0 {
									var names []string
									for _, f := range d.Files {
										names = append(names, strings.TrimSpace(f.Index+" "+f.Path))
									}
									ui.Text(strings.Join(names, "\n")).Style(
										s.Font(a.monoFont()),
										themeStyle(func() s.Attr { return s.FontSize(textMicro) }),
										themeStyle(func() s.Attr { return s.TextColor(muted) }),
									).Selectable()
								}
								if d.Diff != "" {
									ui.Text(d.Diff).Style(
										s.Font(a.monoFont()),
										themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
										s.Width(s.Fill),
									).Selectable()
								}
							})
						})
					}
				})
			}
		})
	})
}
