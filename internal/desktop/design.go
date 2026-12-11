package desktop

import (
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The design system: one scale for each of type, corners, heights and
// spacing, and one fill for each state, shared by every part of the window.
// A value off these scales is geometry (a dot, a bar, a pill), not style.

// Type scale. Every role follows the text size chosen in Settings, as
// Lody's do: one baseline, each role its nominal size times baseline/13,
// to the half DIP. At 13 the roles are their nominal sizes; at the default
// 14 they are Lody's caption, footnote, subheadline and body (11, 12, 13,
// 14). Heights and spacing stay put.
var (
	textMicro   float32 // counts, badges, key caps (10 at 13)
	textSmall   float32 // metadata and secondary lines (11)
	textBody    float32 // rows, fields, buttons (12)
	textLabel   float32 // navigation and primary labels (13)
	textTitle   float32 // section titles and reading prose (14)
	textHeading float32 // dialog and panel titles (16)
	textDisplay float32 // page titles and headline figures (22)
	textHero    float32 // the one figure a page is about (38)
)

// uiTextSizes are the baselines Settings offers, Lody's five tiers;
// defaultTextSize is the one a new workspace starts with.
var uiTextSizes = []float32{12, 13, 14, 15, 16}

const defaultTextSize = 14

// textBase is the baseline the roles are sized for.
var textBase float32

func init() { useTextSize(defaultTextSize) }

// useTextSize sizes the roles for a baseline, a tier of uiTextSizes.
func useTextSize(base float32) {
	base = snapTextSize(base)
	textBase = base
	role := func(nominal float32) float32 {
		return float32(math.Round(float64(nominal*base/13)*2)) / 2
	}
	textMicro, textSmall, textBody, textLabel = role(10), role(11), role(12), role(13)
	textTitle, textHeading, textDisplay, textHero = role(14), role(16), role(22), role(38)
}

// snapTextSize is the tier nearest size, ties up; none is the default.
func snapTextSize(size float32) float32 {
	if size <= 0 || math.IsNaN(float64(size)) {
		return defaultTextSize
	}
	best := uiTextSizes[0]
	for _, t := range uiTextSizes {
		if math.Abs(float64(size-t)) <= math.Abs(float64(size-best)) {
			best = t
		}
	}
	return best
}

// Corner radii, Lody's: a control inside a padded track takes the track's
// radius less its padding, so the two curves stay concentric.
const (
	radiusSmall   = 5  // badges, chips, key caps
	radiusControl = 8  // buttons, rows, fields, tabs
	radiusSurface = 10 // panes, cards, blocks of content
	radiusDialog  = 14 // dialogs and headline tiles
)

// Heights.
const (
	heightDense   = 24 // rows of a file or change tree
	heightSmall   = 26 // compact buttons and panel tabs
	heightRow     = 28 // rows of the sidebar, tabs, segments
	heightControl = 32 // buttons and fields
	heightBar     = 36 // a pane's header and footer
)

// Spacing, for gaps and padding: 2, 4, 6, 8, 10, 12, 16, 20, 24.

// State fills: a tint of the text, so that they read alike on every ground.
// As Lody's, they are neutral: hover answers the pointer, pressed a step
// deeper; selected marks the current item of a list, a step above hover;
// active marks the place that is open, the same gray, its text in the
// primary. Hue is kept for what reports an outcome.
var fillHover, fillPressed, fillSelected, fillActive style.Color

// Controls: a raised face (white light; step 3 dark), edged with step 6,
// step 7 under the pointer.
var controlFace, controlBorder, controlBorderHover style.Color

// Ink: the fill of the primary button, the text's color, and the ground's
// on it.
var inkFill, inkHover, inkPressed, onInk style.Color

func useFills(isDark bool) {
	fillHover, fillPressed, fillSelected = fg.Alpha(.045), fg.Alpha(.09), fg.Alpha(.075)
	fillActive = accent.Alpha(.10)
	controlFace = gray.step(1)
	if isDark {
		fillHover, fillPressed, fillSelected = fg.Alpha(.055), fg.Alpha(.10), fg.Alpha(.085)
		fillActive = accent.Alpha(.16)
		controlFace = gray.step(4)
	}
	controlBorder, controlBorderHover = gray.step(6), gray.step(7)
	inkFill, onInk = accent, onAccent
	inkHover, inkPressed = accentHover, accentPressed
}

// paneBar is the footer of a pane: a bar of heightBar under a hairline,
// alike in the sidebar and the inspector.
func paneBar(key string) ui.Element {
	return ui.Row().Key(key).Style(style.Height(heightBar), style.NoShrink(true), style.Padding(0, 6), style.Gap(4), themeStyle(func() style.Attr {
		return style.BorderColor(border)
	}), style.BorderWidth(1, 0, 0, 0))
}

// Controls. Every button, field, drop-down and set of segments in the
// window is one of these, so that they share a height, a corner and the
// states of the scales.

// button is the secondary button: a control face, edged.
func button[V ui.StringValue](key string, text V) ui.Element {
	return ui.Button(text).Key(key).Style(style.Height(heightControl), style.Padding(0, 12, 0, 12), themeStyle(func() style.Attr {
		return style.FontSize(textBody)
	}), style.Shadow(style.BoxShadow{}))
}

// primaryButton is the one main action of a place, filled with ink, as
// Lody's: the text's color, near black on light and near white on dark.
// The primary hue is kept for focus, links and what is checked.
func primaryButton[V ui.StringValue](key string, text V) ui.Element {
	return ui.ButtonBase().Key(key).Label(text).Style(
		style.Height(heightControl), style.PaddingX(14), style.Align(style.Center), style.Justify(style.Center),
		style.Radius(radiusControl), themeStyle(func() style.Attr {
			return style.Background(inkFill)
		}), themeStyle(func() style.Attr {
			return style.TextColor(onInk)
		}), themeStyle(func() style.Attr {
			return style.Shadow(style.BoxShadow{Y: 1, Blur: 4, Color: accent.Alpha(.28)})
		}), themeStyle(func() style.Attr {
			return style.Hover(style.Background(inkHover))
		}), themeStyle(func() style.Attr {
			return style.Pressed(style.Background(inkPressed))
		}), fade,
	).Children(func() {
		ui.Text(text).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.FontWeight(500), style.SingleLine(true))
	})
}

// dropdown chooses one of options into *selected: a field showing the
// choice and a chevron, over a list in which the pointer's row is a tint
// and the choice is checked.
func dropdown(key string, selected *string, options []string) ui.Element {
	return dropdownOf(key, selected, options, nil, "")
}

// dropdownOf is dropdown over values shown by name (nil shows them as
// they are), with empty in the field while none is chosen.
func dropdownOf(key string, selected *string, values []string, name func(string) string, empty string) ui.Element {
	if name == nil {
		name = func(v string) string { return v }
	}
	value := bindField(selected)
	sel := ui.SelectBase(value)
	trigger := sel.Trigger.Key(key).Style(style.Height(heightControl), style.Padding(0, 8, 0, 10),
		style.Gap(6), style.Radius(radiusControl), themeStyle(func() style.Attr {
			return style.Background(controlFace)
		}), style.BorderWidth(1), themeStyle(func() style.Attr {
			return style.BorderColor(controlBorder)
		}), themeStyle(func() style.Attr {
			return style.TextColor(fg)
		}), style.Justify(style.SpaceBetween), style.MinWidth(0), themeStyle(func() style.Attr {
			return style.Hover(style.BorderColor(controlBorderHover))
		}), themeStyle(func() style.Attr {
			return style.Focused(style.BorderColor(accent))
		}), style.Dynamic(func() style.Attr {
			if sel.Open() {
				return style.BorderColor(accent)
			}
			return style.Attr{}
		}), fade)
	trigger.Children(func() {
		ui.Text(func() string {
			v := value.Get()
			if slices.Contains(values, v) {
				return name(v)
			}
			return empty
		}).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.SingleLine(true), style.Grow(1), style.MinWidth(0),
			style.TextColor(func() style.Color {
				if slices.Contains(values, value.Get()) {
					return fg
				}
				return faint
			}))
		icon("down").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
	})
	selectOptions(sel, *selected, values, name)
	return trigger
}

func selectOptions(sel *ui.SelectParts[string], selected string, values []string, name func(string) string) {
	selectOptionsFunc(sel, func() string { return selected }, values, name)
}

func selectOptionsFunc(sel *ui.SelectParts[string], selected func() string, values []string, name func(string) string) {
	sel.Popup(func(panel ui.Element) {
		current := selected()
		popoverLook(panel).Style(style.Margin(4, 0, 0, 0))
		ui.ScrollView().Key("options").Style(style.MaxHeight(280)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(1)).Children(func() {
				for _, opt := range values {
					sel.Item(opt).Label(name(opt)).Style(style.Height(heightRow), style.Padding(0, 8), style.Gap(8),
						style.Radius(radiusControl), themeStyle(func() style.Attr {
							return style.TextColor(fg)
						}), themeStyle(func() style.Attr {
							return style.Hover(style.Background(fillHover))
						}), themeStyle(func() style.Attr {
							return style.Focused(style.Background(fillHover))
						}), style.Checked(style.FontWeight(500)),
					).Children(func() {
						ui.Text(name(opt)).Style(themeStyle(func() style.Attr {
							return style.FontSize(textBody)
						}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						if opt == current {
							icon("check").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
								return style.TextColor(accentInk)
							}))
						}
					})
				}
			})
		})
	})
}

// popoverLook is a panel that floats over the window: a menu, a list of
// options.
func popoverStyle() style.Attr {
	ground, rim, tint := gray.step(1), edge, style.RGBA(24, 26, 38, shadowAlpha())
	if dark {
		ground, rim, tint = gray.step(3), fg.Alpha(.10), style.RGBA(0, 0, 0, shadowAlpha())
	}
	return style.Of(style.Padding(4), style.Gap(1), style.Radius(radiusControl+4), style.Background(ground),
		style.BorderWidth(1), style.BorderColor(rim), style.Shadow(style.BoxShadow{Y: 10, Blur: 28, Spread: -6, Color: tint}))
}

func popoverLook(panel ui.Element) ui.Element { return panel.Style(themeStyle(popoverStyle)) }

func shadowAlpha() float32 {
	if dark {
		return .56
	}
	return .10
}

// segmented chooses one of labels: segments in a recessed track, the
// choice raised on a thumb that slides to it.
func segmented(selected *int, labels ...string) ui.Element {
	return segments(selected, len(labels), func(i int, on bool) {
		ui.Text(labels[i]).Style(style.SingleLine(true), themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}))
	}, labels...)
}

// segments is segmented with segments that build their own content, as a
// name and a count; labels name them to assistive technology.
func segments(selected *int, n int, content func(i int, on bool), labels ...string) ui.Element {
	value := bindField(selected)
	parts := ui.SegmentedBase(value)
	track := parts.Group.Style(style.Height(heightControl), style.Padding(2), style.Gap(2),
		style.Radius(radiusControl+2), themeStyle(func() style.Attr {
			return style.Background(fg.Alpha(.06))
		}), style.Align(style.Stretch))
	track.Children(func() {
		for i := range n {
			on := ui.NewMemo(func() bool { return value.Get() == i })
			e := parts.Segment().Style(style.Padding(0, 10), style.Gap(6), style.Align(style.Center), style.Justify(style.Center),
				style.Radius(radiusControl), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}), themeStyle(func() style.Attr {
					return style.Hover(style.TextColor(fg))
				}), themeStyle(func() style.Attr {
					return style.Checked(style.TextColor(fg))
				}), fade)
			if i < len(labels) {
				e.Label(labels[i])
			}
			e.Children(func() {
				ui.Show(on, func() {
					face := themeStyle(func() style.Attr {
						if dark {
							return style.Background(gray.step(7))
						}
						return style.Background(gray.step(1))
					})
					ui.Box().Key("thumb").IgnoreInput(true).Style(style.Position(style.Absolute), style.Left(0), style.Right(0),
						style.Top(0), style.Bottom(0), style.Radius(radiusControl), face, style.BorderWidth(1), themeStyle(func() style.Attr {
							return style.BorderColor(edge)
						}), style.ZIndex(-1), ui.Animate(&ui.Transition{Animation: slide, Position: true, Size: true, Colors: true, Shadow: true, Match: track.ID()}))
				})
				ui.DynamicOn(on.Get, func(v bool) { content(i, v) })
			})
		}
	})
	return track
}

// segmentCount is the count beside a segment's name.
func segmentCount(n int, on bool) {
	col := faint
	if on {
		col = muted
	}
	ui.Textf("%d", n).Style(themeStyle(func() style.Attr {
		return style.FontSize(textSmall)
	}), style.TextColor(col)).ContentTransition(ui.ContentTransition{Numeric: true})
}

// chip is one of a row of scopes: a pill, tinted with the primary while on.
func chip(key, label string, on bool) ui.Element {
	e := ui.ButtonBase().Key(key).Label(label).Style(style.Height(heightSmall), style.Padding(0, 10),
		style.Radius(heightSmall/2), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}), themeStyle(func() style.Attr {
			return style.Background(fillHover.Alpha(0))
		}), style.BorderWidth(1), themeStyle(func() style.Attr {
			return style.BorderColor(edge.Alpha(0))
		}), fade)
	if on {
		e.Style(themeStyle(func() style.Attr {
			return style.Background(primary.step(3))
		}), themeStyle(func() style.Attr {
			return style.BorderColor(primary.step(6))
		}), themeStyle(func() style.Attr {
			return style.TextColor(accentInk)
		}))
	} else {
		e.Style(themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover), style.TextColor(fg))
		}))
	}
	return e.Children(func() {
		ui.Text(label).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.FontWeight(500), style.SingleLine(true))
	})
}

// kbd shows a shortcut as key caps, one for each key of "Ctrl+Shift+T":
// a face edged, a little deeper below.
func kbd(keys string) ui.Element {
	return ui.Row().Style(style.Gap(3), style.NoShrink(true)).Children(func() {
		for i, key := range strings.Split(keys, "+") {
			ui.Box().Key(i).Style(style.Height(18), style.MinWidth(18), style.Padding(0, 5), style.Align(style.Center), style.Justify(style.Center), style.Radius(radiusSmall), themeStyle(func() style.Attr {
				return style.Background(gray.step(2))
			}), style.BorderWidth(1), style.BorderWidth(1, 1, 2, 1), themeStyle(func() style.Attr {
				return style.BorderColor(gray.step(6))
			})).Children(func() {
				ui.Text(key).Style(themeStyle(func() style.Attr {
					return style.FontSize(textMicro)
				}), style.FontWeight(500), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}), style.SingleLine(true))
			})
		}
	})
}

// iconTile is an icon on a tile of the component step, as the rows of a
// list of commands.
func iconTile(name string, tone style.Color) ui.Element {
	return ui.Box().Style(style.Width(26), style.Height(26), style.Align(style.Center), style.Justify(style.Center), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(gray.step(3))
	}), style.NoShrink(true)).Children(func() {
		icon(name).Style(style.Width(15), style.Height(15), style.TextColor(tone))
	})
}

// pageHeader heads a page of the center: its title, then what chooses what
// the page shows and, at the end, what acts on it; alike on every page.
func pageHeader(key, title string, fn func()) {
	ui.Row().Key(key).Style(style.Height(60), style.NoShrink(true), style.Padding(0, 14, 0, 22), style.Gap(8)).Children(func() {
		ui.Text(title).Style(themeStyle(func() style.Attr {
			return style.FontSize(textHeading)
		}), style.FontWeight(700), style.SingleLine(true), style.Margin(0, 8, 0, 0))
		fn()
	})
}

// dangerButton is the action of a confirmation that loses something,
// filled with red (danger steps 9 and 10).
func dangerButton(key, text string) ui.Element {
	return ui.ButtonBase().Key(key).Label(text).Style(style.Height(heightControl), style.PaddingX(14),
		style.Align(style.Center), style.Justify(style.Center), style.Radius(radiusControl), themeStyle(func() style.Attr {
			return style.Background(danger.step(9))
		}), style.TextColor(style.Hex("#ffffff")), themeStyle(func() style.Attr {
			return style.Hover(style.Background(danger.step(10)))
		}), themeStyle(func() style.Attr {
			return style.Pressed(style.Background(danger.step(10).Mix(danger.step(11), .3)))
		}), fade,
	).Children(func() {
		ui.Text(text).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.FontWeight(500), style.SingleLine(true))
	})
}

// combo chooses one of options into *selected, as dropdown does, but takes
// typing to narrow them: a field with dropdown's look over a list with the
// menus' look. What was typed and matches none goes back to the choice as
// the field loses the focus. changed runs once a choice is taken.
func combo(key, label string, selected *string, options []string, changed func()) ui.Element {
	return comboOf(key, label, selected, options, func(v string) string { return v }, "", changed)
}

// comboOf keeps the selected ID separate from the text being searched.
func comboOf(key, label string, selected *string, options []string, name func(string) string, empty string, changed func()) ui.Element {
	return comboOfSource(key, label, selected, func() []string { return options }, name, empty, changed)
}
func comboOfSource(key, label string, selected *string, options func() []string, name func(string) string, empty string, changed func()) ui.Element {
	value := bindField(selected)
	text := ui.NewSignal(name(*selected))
	field := ui.Row().Key(key).Style(style.Height(heightControl), style.Padding(0, 4, 0, 10), style.Gap(4), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(controlFace)
	}), style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(controlBorder)
	}), style.MinWidth(0), style.Cursor(style.CursorText), themeStyle(func() style.Attr {
		return style.Hover(style.BorderColor(controlBorderHover))
	}), themeStyle(func() style.Attr {
		return style.FocusWithin(style.BorderColor(accent))
	}), fade)
	var cb *ui.ComboboxParts
	restoring := false
	restoreLabel := func() {
		label := name(value.Peek())
		if text.Peek() != label {
			restoring = true
			text.Set(label)
		}
	}
	field.Children(func() {
		cb = ui.ComboboxBase(text)
		cb.Input.Placeholder(empty).AutoComplete(ui.AutoCompleteList).Label(label).Style(style.Grow(1), style.MinWidth(0), themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), themeStyle(func() style.Attr {
			return style.TextColor(fg)
		}))
		cb.Input.OnClick(modelAction(func() {
			cb.SetOpen(true)
			if !cb.Filtering() {
				cb.Input.SetTextSelection(0, len([]rune(text.Peek())))
			}
		}))
		iconButton("toggle", "down", T("Show options")).Style(style.Width(24), style.Height(24), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		})).OnClick(modelAction(func() {
			cb.Input.Focus()
			cb.SetOpen(!cb.Open())
			cb.Input.SetTextSelection(0, len([]rune(text.Peek())))
		}))
	})
	field.OnClick(modelAction(func() {
		if !cb.Input.Focused() {
			cb.Input.Focus()
		}
	}))
	ui.Watch(func() bool { return cb.Open() || cb.Input.Focused() }, func(active, _ bool) {
		if !active {
			restoreLabel()
		}
	})
	ui.Watch(value.Get, func(v, _ string) {
		if !cb.Filtering() {
			restoreLabel()
		}
	})
	ui.Watch(cb.Open, func(open, previous bool) {
		if previous && !open {
			restoreLabel()
		}
	})
	ui.Watch(text.Get, func(string, string) {
		if restoring {
			restoring = false
			cb.Close()
		}
	})
	model := currentModel()
	cb.Popup(func(panel ui.Element) {
		popoverLook(panel).Style(style.Margin(4, 0, 0, 0))
		ui.ScrollView().Key("options").Style(style.MaxHeight(280)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(1)).Children(func() {
				ui.For(func() []string { model.version.Get(); return matchNamedOptions(options(), cb.Filter(), name) }, func(v string) string { return v }, func(opt string) {
					cb.Item(name(opt)).Role(ui.RoleOption).Label(name(opt)).Style(style.Height(heightRow), style.Padding(0, 8), style.Gap(8),
						style.Radius(radiusControl), themeStyle(func() style.Attr {
							return style.TextColor(fg)
						}), themeStyle(func() style.Attr {
							return style.Checked(style.Background(fillHover))
						}),
					).Children(func() {
						ui.Text(name(opt)).Style(themeStyle(func() style.Attr {
							return style.FontSize(textBody)
						}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						ui.Show(func() bool { return value.Get() == opt }, func() {
							icon("check").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
								return style.TextColor(accentInk)
							}))
						})
					}).OnClick(modelAction(func() {
						old := value.Peek()
						value.Set(opt)
						*selected = opt
						text.Set(name(opt))
						cb.Input.SetTextSelection(0, len([]rune(name(opt))))
						if old != opt && changed != nil {
							changed()
						}
					}))
				})
				cb.Empty(func() {
					ui.Text(T("No matches")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}), style.Padding(6, 8))
				})
			})
		})
	})
	return field
}

// matchOptions are the options containing q, those starting with it first.
func matchOptions(options []string, q string) []string {
	return matchNamedOptions(options, q, func(v string) string { return v })
}

func matchNamedOptions(options []string, q string, name func(string) string) []string {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return options
	}
	var starts, contains []string
	for _, o := range options {
		switch l := strings.ToLower(name(o)); {
		case strings.HasPrefix(l, q):
			starts = append(starts, o)
		case strings.Contains(l, q):
			contains = append(contains, o)
		}
	}
	return append(starts, contains...)
}
