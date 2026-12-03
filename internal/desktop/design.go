package desktop

import (
	"math"
	"slices"
	"strings"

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
var fillHover, fillPressed, fillSelected, fillActive ui.Color

// Controls: a raised face (white light; step 3 dark), edged with step 6,
// step 7 under the pointer.
var controlFace, controlBorder, controlBorderHover ui.Color

// Ink: the fill of the primary button, the text's color, and the ground's
// on it.
var inkFill, inkHover, inkPressed, onInk ui.Color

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
func paneBar(c *ui.Context, key string) ui.Element {
	return ui.Row(c.Key(key)).Height(heightBar).Shrink(0).Padding(0, 6).Gap(4).BorderWidth(1, 0, 0, 0).BorderColor(border)
}

// Controls. Every button, field, drop-down and set of segments in the
// window is one of these, so that they share a height, a corner and the
// states of the scales.

// button is the secondary button: a control face, edged.
func button(c *ui.Context, key, text string) ui.Element {
	return ui.Button(c.Key(key), text).Height(heightControl).PaddingX(12).FontSize(textBody).NoShadow()
}

// primaryButton is the one main action of a place, filled with ink, as
// Lody's: the text's color, near black on light and near white on dark.
// The primary hue is kept for focus, links and what is checked.
func primaryButton(c *ui.Context, key, text string) ui.Element {
	e := ui.ButtonBase(c.Key(key)).Label(text).Height(heightControl).PaddingX(14).Center().Radius(radiusControl).
		Background(inkFill).TextColor(onInk).Shadow(0, 1, 4, 0, accent.Alpha(.28))
	if e.Pressed() {
		e.Background(inkPressed)
	} else if e.Hovered() {
		e.Background(inkHover)
	}
	return e.Transition(fade).Children(func() {
		ui.Text(c, text).FontSize(textBody).FontWeight(500).SingleLine()
	})
}

// dropdown chooses one of options into *selected: a field showing the
// choice and a chevron, over a list in which the pointer's row is a tint
// and the choice is checked.
func dropdown(c *ui.Context, key string, selected *string, options []string) ui.Element {
	return dropdownOf(c, key, selected, options, nil, "")
}

// dropdownOf is dropdown over values shown by name (nil shows them as
// they are), with empty in the field while none is chosen.
func dropdownOf(c *ui.Context, key string, selected *string, values []string, name func(string) string, empty string) ui.Element {
	if name == nil {
		name = func(s string) string { return s }
	}
	sel := ui.SelectBase(c.Key(key), selected)
	trigger := sel.Trigger.Height(heightControl).Padding(0, 8, 0, 10).Gap(6).Radius(radiusControl).
		Background(controlFace).Border(1, controlBorder).TextColor(fg).Justify(ui.SpaceBetween).MinWidth(0)
	switch {
	case sel.Open() || trigger.Focused():
		trigger.Border(1, accent)
	case trigger.Hovered():
		trigger.Border(1, controlBorderHover)
	}
	trigger.Transition(fade).Children(func() {
		if slices.Contains(values, *selected) {
			ui.Text(c, name(*selected)).FontSize(textBody).SingleLine().Grow(1).MinWidth(0)
		} else {
			ui.Text(c, empty).FontSize(textBody).TextColor(faint).SingleLine().Grow(1).MinWidth(0)
		}
		icon(c, "down").Size(14, 14).TextColor(muted)
	})
	selectOptions(c, sel, *selected, values, name)
	return trigger
}

// selectOptions is the list of a select: a row for each value, the
// pointer's tinted and the choice checked.
func selectOptions(c *ui.Context, sel ui.SelectParts[string], selected string, values []string, name func(string) string) {
	sel.Popup(func(panel ui.Element) {
		popoverLook(panel).Margin(4, 0, 0, 0)
		ui.Scroll(c.Key("options")).MaxHeight(280).Children(func() {
			ui.Column(c).FillWidth().Gap(1).Children(func() {
				for _, opt := range values {
					item := sel.Item(opt).Label(name(opt)).Height(heightRow).Padding(0, 8).Gap(8).Radius(radiusControl).TextColor(fg)
					if item.Highlighted() {
						item.Background(fillHover)
					}
					item.Children(func() {
						t := ui.Text(c, name(opt)).FontSize(textBody).SingleLine().Grow(1).MinWidth(0)
						if opt == selected {
							t.FontWeight(500)
							icon(c, "check").Size(14, 14).TextColor(accentInk)
						}
					})
				}
			})
		})
	})
}

// popoverLook is a panel that floats over the window: a menu, a list of
// options.
func popoverLook(panel ui.Element) ui.Element {
	ground, rim, tint := gray.step(1), edge, ui.RGBA(24, 26, 38, shadowAlpha())
	if dark {
		ground, rim, tint = gray.step(3), fg.Alpha(.10), ui.RGBA(0, 0, 0, shadowAlpha())
	}
	return panel.Padding(4).Gap(1).Radius(radiusControl+4).Background(ground).Border(1, rim).
		Shadow(0, 10, 28, -6, tint)
}

func shadowAlpha() float32 {
	if dark {
		return .56
	}
	return .10
}

// segmented chooses one of labels: segments in a recessed track, the
// choice raised on a thumb that slides to it.
func segmented(c *ui.Context, selected *int, labels ...string) ui.Element {
	return segments(c, selected, len(labels), func(i int, on bool) {
		ui.Text(c, labels[i]).SingleLine().FontSize(textBody)
	}, labels...)
}

// segments is segmented with segments that build their own content, as a
// name and a count; labels name them to assistive technology.
func segments(c *ui.Context, selected *int, n int, content func(i int, on bool), labels ...string) ui.Element {
	parts := ui.SegmentedBase(c, selected, n)
	// A tray a tint off whatever it lies on, and the choice raised on it.
	track := parts.Track.Height(heightControl).Padding(2).Gap(2).Radius(radiusControl + 2).Background(fg.Alpha(.06)).AlignItems(ui.Stretch)
	track.Children(func() {
		for i := range n {
			on := i == *selected
			e := parts.Segment(i).Padding(0, 10).Gap(6).Center().Radius(radiusControl).TextColor(muted)
			if i < len(labels) {
				e.Label(labels[i])
			}
			if on {
				e.TextColor(fg)
			} else if e.Hovered() {
				e.TextColor(fg)
			}
			e.Transition(fade).Children(func() {
				if on {
					thumb := ui.Box(c.Key("thumb")).Absolute().Left(0).Right(0).Top(0).Bottom(0).Radius(radiusControl).
						Background(gray.step(1)).Border(1, edge).IgnoreInput(true).ZIndex(-1).
						Transition(ui.ElementTransition{Animation: &slide, Match: segmentMark(track.ID())})
					if dark {
						thumb.Background(gray.step(7))
					} else {
						thumb.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, .08))
					}
				}
				content(i, on)
			})
		}
	})
	return track
}

// segmentCount is the count beside a segment's name.
func segmentCount(c *ui.Context, n int, on bool) {
	col := faint
	if on {
		col = muted
	}
	ui.Textf(c, "%d", n).FontSize(textSmall).TextColor(col).ContentTransition(ui.ContentTransition{Numeric: true})
}

// chip is one of a row of scopes: a pill, tinted with the primary while on.
func chip(c *ui.Context, key, label string, on bool) ui.Element {
	e := ui.ButtonBase(c.Key(key)).Label(label).Height(heightSmall).Padding(0, 10).Radius(heightSmall/2).
		TextColor(muted).Background(fillHover.Alpha(0)).Border(1, edge.Alpha(0))
	switch {
	case on:
		e.Background(primary.step(3)).Border(1, primary.step(6)).TextColor(accentInk)
	case e.Hovered():
		e.Background(fillHover).TextColor(fg)
	}
	return e.Transition(fade).Children(func() {
		ui.Text(c, label).FontSize(textBody).FontWeight(500).SingleLine()
	})
}

// kbd shows a shortcut as key caps, one for each key of "Ctrl+Shift+T":
// a face edged, a little deeper below.
func kbd(c *ui.Context, keys string) ui.Element {
	return ui.Row(c).Gap(3).Shrink(0).Children(func() {
		for i, key := range strings.Split(keys, "+") {
			ui.Box(c.Key(i)).Height(18).MinWidth(18).Padding(0, 5).Center().Radius(radiusSmall).Background(gray.step(2)).
				Border(1, gray.step(6)).BorderWidth(1, 1, 2, 1).Children(func() {
				ui.Text(c, key).FontSize(textMicro).FontWeight(500).TextColor(muted).SingleLine()
			})
		}
	})
}

// iconTile is an icon on a tile of the component step, as the rows of a
// list of commands.
func iconTile(c *ui.Context, name string, tone ui.Color) ui.Element {
	return ui.Box(c).Size(26, 26).Center().Radius(radiusControl).Background(gray.step(3)).Shrink(0).Children(func() {
		icon(c, name).Size(15, 15).TextColor(tone)
	})
}

// pageHeader heads a page of the center: its title, then what chooses what
// the page shows and, at the end, what acts on it; alike on every page.
func pageHeader(c *ui.Context, key, title string, fn func()) {
	ui.Row(c.Key(key)).Height(60).Shrink(0).Padding(0, 14, 0, 22).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(textHeading).FontWeight(700).SingleLine().Margin(0, 8, 0, 0)
		fn()
	})
}

// dangerButton is the action of a confirmation that loses something,
// filled with red (danger steps 9 and 10).
func dangerButton(c *ui.Context, key, text string) ui.Element {
	e := ui.ButtonBase(c.Key(key)).Label(text).Height(heightControl).PaddingX(14).Center().Radius(radiusControl).
		Background(danger.step(9)).TextColor(ui.Hex("#ffffff"))
	if e.Pressed() {
		e.Background(danger.step(10).Mix(danger.step(11), .3))
	} else if e.Hovered() {
		e.Background(danger.step(10))
	}
	return e.Transition(fade).Children(func() {
		ui.Text(c, text).FontSize(textBody).FontWeight(500).SingleLine()
	})
}

// combo chooses one of options into *selected, as dropdown does, but takes
// typing to narrow them: a field with dropdown's look over a list with the
// menus' look. What was typed and matches none goes back to the choice as
// the field loses the focus. changed runs once a choice is taken.
func combo(c *ui.Context, key, label string, selected *string, options []string, changed func()) ui.Element {
	return comboOf(c, key, label, selected, options, func(v string) string { return v }, "", changed)
}

// comboOf keeps the selected ID separate from the text being searched.
func comboOf(c *ui.Context, key, label string, selected *string, options []string, name func(string) string, empty string, changed func()) ui.Element {
	choice := name(*selected)
	var cb ui.ComboboxParts
	field := ui.Row(c.Key(key)).Height(heightControl).Padding(0, 4, 0, 10).Gap(4).Radius(radiusControl).
		Background(controlFace).Border(1, controlBorder).MinWidth(0).Cursor(ui.CursorText)
	text := ui.Local(field, "text", func() string { return choice })
	field.Children(func() {
		cb = ui.ComboboxBase(c.Key("input"), text)
		cb.Input.Label(label).Placeholder(empty).AutoComplete(ui.AutoCompleteList).Grow(1).MinWidth(0).FontSize(textBody).TextColor(fg)
		cb.Input.OnClick(func() {
			if !cb.Filtering() {
				cb.Input.SetTextSelection(0, len([]rune(*text)))
			}
		})
		iconButton(c, "toggle", "down", T("Show options")).Size(24, 24).TextColor(muted).OnClick(func() {
			cb.Input.Focus()
			cb.SetOpen(!cb.Open())
			cb.Input.SetTextSelection(0, len([]rune(*text)))
		})
	})
	switch {
	case cb.Open() || cb.Input.Focused():
		field.Border(1, accent)
	case field.Hovered():
		field.Border(1, controlBorderHover)
	}
	field.Transition(fade)
	if field.Clicked() && !cb.Input.Focused() {
		cb.Input.Focus()
	}
	shown := options
	if cb.Filtering() {
		shown = matchNamedOptions(options, *text, name)
	}
	cb.Popup(func(panel ui.Element) {
		popoverLook(panel).Margin(4, 0, 0, 0)
		ui.Scroll(c.Key("options")).MaxHeight(280).Children(func() {
			ui.Column(c).FillWidth().Gap(1).Children(func() {
				for _, opt := range shown {
					item := cb.Item(opt).Role(ui.RoleOption).Label(name(opt)).Height(heightRow).Padding(0, 8).Gap(8).Radius(radiusControl).TextColor(fg)
					if item.Highlighted() {
						item.Background(fillHover)
					}
					item.Children(func() {
						t := ui.Text(c, name(opt)).FontSize(textBody).SingleLine().Grow(1).MinWidth(0)
						if opt == *selected {
							t.FontWeight(500)
							icon(c, "check").Size(14, 14).TextColor(accentInk)
						}
					})
				}
				if len(shown) == 0 {
					ui.Text(c, T("No matches")).FontSize(textBody).TextColor(faint).Padding(6, 8)
				}
			})
		})
	})
	if v, ok := cb.Chosen(); ok {
		*text = name(v)
		cb.Input.SetTextSelection(0, len([]rune(*text)))
		if *selected != v {
			*selected = v
			if changed != nil {
				changed()
			}
		}
	} else if !cb.Open() && (!cb.Input.Focused() || !cb.Filtering()) && *text != choice {
		*text = choice
	}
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
