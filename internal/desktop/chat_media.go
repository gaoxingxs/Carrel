package desktop

import (
	"bufio"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// modeSwitch floats at the pane's top right, over whichever view is in
// front, so neither gives up a row to it: Terminal, then Chat. Inline, it
// sits in a split pane's header instead.
func (a *App) modeSwitch(v *chatView, inline bool) {
	initial := 1
	if v.terminal {
		initial = 0
	}
	mode := ui.NewSignal(initial)
	syncMode := func() {
		if v.terminal {
			mode.Set(0)
		} else {
			mode.Set(1)
		}
	}
	ui.Watch(modelValue(func() bool { return v.terminal }).Get, func(_, _ bool) { syncMode() })
	m := currentModel()
	ui.Watch(mode.Get, func(value, _ int) {
		v.mode, v.terminal = value, value == 0
		if !v.terminal {
			v.pickerTerminal = false
		}
		m.schedule()
	})
	parts := ui.SegmentedBase(mode)
	track := parts.Group.Key("mode-switch").Style(style.Height(26), style.Padding(2), style.Gap(2), style.Radius(13), style.Align(style.Stretch), style.Shrink(0), themeStyle(func() style.Attr {
		return style.Background(gray.step(1))
	}), style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(edge)
	}))
	track.Style(themeStyle(func() style.Attr {
		step := 1
		if dark != inline {
			step = 3
		}
		return style.Background(gray.step(step))
	}))
	if !inline {
		track.Style(style.Position(style.Absolute), style.Top(6), style.Right(8), themeStyle(func() style.Attr {
			return style.Shadow(style.BoxShadow{Y: 4, Blur: 14, Color: style.RGBA(0, 0, 0, shadowAlpha()*.8)})
		}))
	}

	track.Children(func() {
		for i, label := range [...]struct{ icon, label string }{{"terminal", T("Terminal")}, {"chat", T("Chat")}} {
			on := ui.NewMemo(func() bool { return mode.Get() == i })
			parts.Segment().Label(label.label).Tooltip(label.label).Style(style.Padding(0, 8, 0, 6), style.Gap(5), style.Align(style.Center), style.Justify(style.Center), style.Radius(11), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}), themeStyle(func() style.Attr {
				return style.Hover(style.TextColor(fg))
			}), themeStyle(func() style.Attr {
				return style.Checked(style.TextColor(fg))
			}), fade).Children(func() {
				ui.Show(on, func() {
					thumb := ui.Box().Key("thumb").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Radius(11), style.ZIndex(-1), ui.Animate(&ui.Transition{Animation: slide, Position: true, Size: true, Match: segmentMark(track.ID())})).IgnoreInput(true)
					thumb.Style(themeStyle(func() style.Attr {
						if dark {
							return style.Of(style.Background(gray.step(5)), style.BorderWidth(0))
						}
						return style.Of(style.Background(gray.step(map[bool]int{true: 1, false: 3}[inline])), style.BorderWidth(1), style.BorderColor(edge))
					}))
				})
				icon(label.icon).Style(style.Width(13), style.Height(13))
				ui.Text(label.label).Key("name").Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), style.FontWeight(500), style.SingleLine(true))
			})
		}
	})
}

// railStep is the room each of your messages takes on the rail.
const railStep = 9

// chatRail marks each of your messages on the pane's right edge, as a
// minimap: the one you are reading lit, each as long as its message.
// Hovering opens their first lines beside it, the one pointed at selected
// in both; a click goes there.
func (a *App) chatRail(v *chatView) {
	c, m := ui.Current(), currentModel()
	ui.Show(modelValue(func() bool { return len(v.users) >= 2 }), func() {
		open, point, center := ui.NewSignal(false), ui.NewSignal(-1), ui.NewSignal(-1)
		rail := ui.Row().Key("chat-rail").Style(style.Position(style.Absolute), style.Right(4), style.Top(style.Percent(50)), style.Gap(6), style.Align(style.Center), style.TranslatePercent(0, -50))
		var cancel func()
		stop := func() {
			if cancel != nil {
				cancel()
				cancel = nil
			}
		}
		ui.OnCleanup(stop)
		rail.OnHover(func(in bool) {
			stop()
			if in {
				cancel = c.After(140*time.Millisecond, func() { open.Set(true) })
			} else {
				open.Set(false)
				point.Set(-1)
				center.Set(-1)
			}
		})
		at := modelValue(v.currentUser)
		pointAt := func(k int, mark bool) {
			point.Set(k)
			if mark {
				center.Set(k)
			}
		}
		rail.Children(func() {
			ui.Show(open, func() {
				ui.Dynamic(func() {
					m.version.Get()
					a.railCard(v, at.Get(), point.Get(), center.Get(), func(k int) { pointAt(k, false) })
				})
			})
			ui.Column().Key("rail-marks").Style(style.Padding(6, 4), style.Align(style.End)).Children(func() {
				ui.For(func() []int {
					m.version.Get()
					n, current, room := len(v.users), at.Get(), 24
					if v.list.view != nil {
						if h := v.list.view.Size().Get().Height; h > 0 {
							room = max(8, int(h*.6/railStep))
						}
					}
					first := 0
					if n > room {
						first = min(max(current-room/2, 0), n-room)
					}
					items := make([]int, min(n, first+room)-first)
					for i := range items {
						items[i] = first + i
					}
					return items
				}, func(k int) int { return k }, func(k int) {
					mark := ui.ButtonBase().Key(k).Label(chatAnchorLabel(v, k)).Style(style.Height(railStep), style.Width(22), style.Justify(style.End), style.Align(style.Center))
					mark.OnHover(func(in bool) {
						if in {
							pointAt(k, true)
						}
					})
					mark.Children(func() {
						ui.Box().Key("bar").Style(style.Height(2), style.Radius(1), style.Width(func() float32 {
							m.version.Get()
							w := 6 + min(float32(len(v.userRef(k).Preview))/24, 8)
							if k == at.Get() {
								return 18
							}
							if k == point.Get() {
								return w + 4
							}
							return w
						}), style.Background(func() style.Color {
							if k == at.Get() {
								return accent
							}
							if k == point.Get() {
								return fg.Alpha(.7)
							}
							return faint.Alpha(.6)
						}), ui.Animate(&ui.Transition{Animation: ui.Snappy, Width: true, Colors: true}))
					}).OnClick(modelAction(func() { v.jumpUser(k) }))
				})
			})
		})
	})
}

// railCard lists your messages around center, else the one being read
// (at), beside the rail: the one pointed at selected, else at.
func (a *App) railCard(v *chatView, at, point, center int, pointAt func(int)) {
	const shown = 11
	n := len(v.users)
	if center < 0 {
		center = at
	}
	selected := point
	if selected < 0 {
		selected = at
	}
	from := min(max(center-shown/2, 0), max(n-shown, 0))
	card := popoverLook(ui.Column().Key("rail-card").Style(style.Width(300))).Style(style.Of(style.Enter(style.Opacity(0), style.X(8)), style.Exit(style.Opacity(0), style.X(8)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true})))
	card.Children(func() {

		for k := from; k < min(n, from+shown); k++ {
			row := ui.ButtonBase().Key(k).Label(chatAnchorLabel(v, k)).Style(style.Height(30), style.Width(style.Fill), style.Padding(0, 8), style.Gap(10), style.Radius(radiusControl), themeStyle(func() style.Attr {
				return style.Background(fillHover.Alpha(0))
			}))
			row.OnHover(func(in bool) {
				if in {
					pointAt(k)
				}
			})
			if k == selected {
				row.Style(themeStyle(func() style.Attr {
					return style.Background(fillSelected)
				}))
			}
			row.Style(fade).Children(func() {
				col := faint
				if k == at {
					col = accentInk
				}
				ui.Textf("%d", k+1).Style(themeStyle(func() style.Attr {
					return style.FontSize(textMicro)
				}), style.TextColor(col), style.Width(20), style.NoShrink(true))
				ui.Text(modelValue(func() string {
					return v.userRef(k).Preview
				})).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			}).OnClick(modelAction(func() { v.jumpUser(k) }))
		}
		ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Margin(3, 4), themeStyle(func() style.Attr {
			return style.Background(edge)
		}))
		s := ui.ButtonBase().Key("rail-search").Label(T("User messages")).Style(style.Height(28), style.Padding(0, 8), style.Gap(8), style.Radius(radiusControl), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), themeStyle(func() style.Attr {
			return style.Background(fillHover.Alpha(0))
		}))
		s.Style(themeStyle(func() style.
			Attr {
			return style.Hover(

				style.Background(fillHover), style.TextColor(fg))
		}))

		s.Style(fade).Children(func() {
			icon("search").Style(style.Width(12), style.Height(12))
			ui.Text(T("Search conversation")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), style.Grow(1))
			ui.Text(shortcut("F")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}))
		}).OnClick(modelAction(v.showAnchors))
	})
}

// chatPic is an image a message shows: an attachment, decoded from the
// transcript, or an image file the message names.
type chatPic struct {
	key, path string
	data      []byte
	svg       bool
	w, h      float32 // pixels; 0 when unknown
}

func (p chatPic) title() string {
	if p.path != "" {
		return filepath.Base(p.path)
	}
	return T("Image")
}

// chatThumb is a chat image decoded small, for the conversation.
type chatThumb struct {
	src    ui.ImageSource
	failed bool
	used   uint64
}

// thumbEdge is the longest side a chat thumbnail keeps, in pixels: sharp at
// twice the size it shows, a fraction of a screenshot's memory.
const thumbEdge = 720

// maxChatPics bounds the images one message shows, and thumbsKept those a
// conversation keeps decoded.
const maxChatPics, thumbsKept = 6, 48

// thumbWork decodes two thumbnails at a time, whatever the conversations.
var thumbWork = make(chan struct{}, 2)

// pictureMention finds image file names in a message: bare, in backticks,
// as a Markdown link's target or a file: link.
var pictureMention = regexp.MustCompile(`(?i)([^\s"'<>|*?()\[\]{}` + "`" + `]+\.(?:png|jpe?g|gif|webp|bmp|svg))(?:$|[^\w])`)

// markdownImage is an image Markdown already shows inline.
var markdownImage = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)

// chatPictures finds the image files a message names that exist under
// bases, with their sizes. Call it off the UI thread: it reads the disk.
func chatPictures(text string, bases []string) []chatPic {
	if !strings.ContainsRune(text, '.') {
		return nil
	}
	text = markdownImage.ReplaceAllString(text, " ")
	var pics []chatPic
	seen := map[string]bool{}
	for _, found := range pictureMention.FindAllStringSubmatch(text, 32) {
		m := found[1]
		if strings.Contains(m, "://") && !strings.HasPrefix(strings.ToLower(m), "file://") {
			continue
		}
		name, ok := linkName(strings.TrimPrefix(m, "@"))
		if !ok {
			continue
		}
		path := resolveLink(name, bases, nil)
		if path == "" {
			continue
		}
		// Resolve aliases only for deduplication. Keep the original path as
		// the thumbnail key and link target, just like other file previews.
		identity := filepath.Clean(path)
		if canonical, err := filepath.EvalSymlinks(identity); err == nil {
			identity = canonical
		}
		if seen[strings.ToLower(identity)] {
			continue
		}
		seen[strings.ToLower(identity)] = true
		info, err := os.Stat(path)
		if err != nil || info.IsDir() || info.Size() > maxPictureSize {
			continue
		}
		pic := chatPic{key: path, path: path, svg: strings.EqualFold(filepath.Ext(path), ".svg")}
		pic.w, pic.h = fileSize(path, pic.svg)
		pics = append(pics, pic)
		if len(pics) == maxChatPics {
			break
		}
	}
	return pics
}

// fileSize reads an image file's size from its header, or the whole of an
// SVG, which is text.
func fileSize(path string, svg bool) (w, h float32) {
	if svg {
		info, err := os.Stat(path)
		if err != nil || info.Size() > 2<<20 {
			return 0, 0
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, 0
		}
		return pictureSize(data, true)
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(bufio.NewReader(f))
	if err != nil {
		return 0, 0
	}
	return float32(cfg.Width), float32(cfg.Height)
}

// chatThumbFor is a chat image's thumbnail once decoded, which the first ask
// starts off the UI thread.
func (a *App) chatThumbFor(v *chatView, p chatPic) *chatThumb {
	if v.thumbs == nil {
		v.thumbs = map[string]*chatThumb{}
	}
	v.clock++
	if t := v.thumbs[p.key]; t != nil {
		t.used = v.clock
		return t
	}
	t := &chatThumb{used: v.clock}
	v.thumbs[p.key] = t
	if len(v.thumbs) > thumbsKept {
		oldest, used := "", ^uint64(0)
		for k, old := range v.thumbs {
			if old != t && (old.src != nil || old.failed) && old.used < used {
				oldest, used = k, old.used
			}
		}
		delete(v.thumbs, oldest)
	}
	go func() {
		thumbWork <- struct{}{}
		data := p.data
		var err error
		if data == nil {
			data, err = os.ReadFile(p.path)
		}
		var src ui.ImageSource
		if err == nil {
			src, err = thumbnail(data, p.svg, thumbEdge)
		}
		<-thumbWork
		a.post(func() { t.src, t.failed = src, err != nil })
	}()
	return t
}

// chatPictures shows a message's images as a row of thumbnails, each at its
// proportions, as large as fits in a row; a click looks at it closely.
func (a *App) chatPicturesRow(v *chatView, pics []chatPic) {
	if len(pics) == 0 {
		return
	}
	ui.Row().Key("pictures").Style(style.Wrap(true), style.Gap(8), style.Width(style.Fill)).Children(func() {
		for _, p := range pics {
			a.chatPicture(v, p)
		}
	})
}

func (a *App) chatPicture(v *chatView, p chatPic) {
	const maxW, maxH, minSide = 420, 220, 48
	w, h := p.w, p.h
	if w <= 0 || h <= 0 {
		w, h = 320, 200
	}
	s := min(1, min(maxW/w, maxH/h))
	w, h = max(w*s, minSide), max(h*s, minSide)
	t := a.chatThumbFor(v, p)
	cell := ui.ButtonBase().Key(p.key).Label(modelValue(func() string {
		return p.title()
	})).Tooltip(modelValue(func() string {
		return p.title()
	})).Style(style.Width(w), style.Height(h), style.Radius(radiusSurface), style.Overflow(style.Clip), themeStyle(func() style.Attr {
		return style.Background(fillHover)
	}), style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(edge)
	}))
	hovered := ui.NewSignal(false)
	cell.OnHover(hovered.Set).Style(themeStyle(func() style.Attr {
		return style.Hover(style.BorderColor(controlBorderHover))
	}))
	cell.Style(fade).Children(func() {
		ui.DynamicOn(modelValue(func() struct {
			src    ui.ImageSource
			failed bool
		} {
			return struct {
				src    ui.ImageSource
				failed bool
			}{t.src, t.failed}
		}).Get, func(_ struct {
			src    ui.ImageSource
			failed bool
		}) {
			switch {
			case t.src != nil:
				img := ui.Image(func() ui.ImageSource {
					return t.src
				}).Fit(ui.Cover).Key("thumb").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).Style(style.Of(style.Enter(style.Opacity(0)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true})))

				zoom := ui.AnimateTo(func() float32 {
					if hovered.Get() {
						return 1.03
					}
					return 1
				}, ui.Snappy)
				img.Style(style.Scale(zoom.Get))
			case t.failed:
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).Children(func() {
					icon("image").Style(style.Width(18), style.Height(18), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
					ui.Text(modelValue(func() string {
						return p.title()
					})).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}), style.SingleLine(true), style.MaxWidth(w-16))
				})
			}
		})
	}).OnClick(modelAction(func() {
		if t.src == nil {
			return
		}
		a.openLightboxFrom(p.key, p.title(), t.src, p.w, p.h, cell.Bounds(), cell, func() (*picture, error) {
			if p.data != nil {
				return decodePicture(p.data, p.svg)
			}
			return readPictureFile(p.path)
		})
	}))
}
