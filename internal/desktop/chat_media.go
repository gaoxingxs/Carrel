package desktop

import (
	"bufio"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// modeSwitch floats at the pane's top right, over whichever view is in
// front, so neither gives up a row to it: Terminal, then Chat. Inline, it
// sits in a split pane's header instead.
func (a *App) modeSwitch(c *ui.Context, v *chatView, inline bool) {
	v.mode = 1
	if v.terminal {
		v.mode = 0
	}
	parts := ui.SegmentedBase(c.Key("mode-switch"), &v.mode, 2)
	track := parts.Track.Height(30).Padding(2).Gap(2).Radius(15).AlignItems(ui.Stretch).Shrink(0).Background(gray.step(1)).Border(1, edge)
	if dark {
		track.Background(gray.step(3))
	}
	// Over a terminal it is opaque, so no output shows through it, and
	// small: icons alone, named by their tooltips, in the grid's top
	// padding as far as it can be. It keeps its size under the pointer, so
	// a segment does not move from under it.
	compact := v.terminal && !inline
	switch {
	case inline:
		track.Height(26).Radius(13).Background(gray.step(3))
		if dark {
			track.Background(gray.step(1))
		}
	case compact:
		track.Absolute().Top(6).Right(8).Height(26).Radius(13).Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, shadowAlpha()*.8))
	default:
		track.Absolute().Top(10).Right(14).Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, shadowAlpha()*.8))
	}
	track.Transition(ui.ElementTransition{Size: true, Position: true, Colors: true, Animation: &slide})
	small := compact || inline
	track.Children(func() {
		for i, m := range [...]struct{ icon, label string }{{"terminal", T("Terminal")}, {"chat", T("Chat")}} {
			on := i == v.mode
			e := parts.Segment(i).Label(m.label).Tooltip(m.label).Padding(0, 10, 0, 8).Gap(5).Center().Radius(13).TextColor(muted)
			if compact {
				e.Padding(0, 7).Radius(11)
			} else if inline {
				e.Padding(0, 8, 0, 6).Radius(11)
			}
			if on || e.Hovered() {
				e.TextColor(fg)
			}
			e.Transition(fade).Children(func() {
				if on {
					thumb := ui.Box(c.Key("thumb")).Absolute().Fill().Radius(map[bool]float32{true: 11, false: 13}[small]).IgnoreInput(true).ZIndex(-1).
						Transition(ui.ElementTransition{Animation: &slide, Match: segmentMark(track.ID())})
					if dark {
						thumb.Background(gray.step(5))
					} else {
						thumb.Background(gray.step(map[bool]int{true: 1, false: 3}[inline])).Border(1, edge)
					}
				}
				icon(c, m.icon).Size(13, 13)
				if !compact {
					ui.Text(c.Key("name"), m.label).FontSize(textSmall).FontWeight(500).SingleLine().Transition(tabMotion)
				}
			})
		}
	})
	if terminal := v.mode == 0; terminal != v.terminal {
		v.terminal = terminal
		if terminal {
			v.inputPending = false
		}
	}
}

// railStep is the room each of your messages takes on the rail.
const railStep = 9

// chatRail marks each of your messages on the pane's right edge, as a
// minimap: the one you are reading lit, each as long as its message.
// Hovering opens their first lines beside it, the one pointed at selected
// in both; a click goes there.
func (a *App) chatRail(c *ui.Context, v *chatView) {
	n := len(v.users)
	if n < 2 {
		return
	}
	at := v.currentUser()
	rail := ui.Row(c.Key("chat-rail")).Absolute().Right(4).TopPercent(50).TranslatePercent(0, -50).Gap(6).AlignItems(ui.Center)
	// The list opens after a beat, so that a pointer passing by to the
	// scroll bar does not open it.
	since := ui.Local(rail, "hover", func() time.Time { return time.Time{} })
	// point is the message last pointed at, on a mark or in the list. The
	// list centers on the last mark pointed at, so it holds still while the
	// pointer moves over it. Both are -1 once the pointer leaves.
	point := ui.Local(rail, "point", func() int { return -1 })
	center := ui.Local(rail, "center", func() int { return -1 })
	open := false
	if rail.Hovered() {
		if since.IsZero() {
			*since = c.Now()
		}
		if c.Now().Sub(*since) < 140*time.Millisecond {
			c.Invalidate()
		} else {
			open = true
		}
	} else {
		*since = time.Time{}
		*point, *center = -1, -1
	}
	pointAt := func(k int, mark bool) {
		if *point == k && (!mark || *center == k) {
			return
		}
		*point = k
		if mark {
			*center = k
		}
		// The list was laid out before the marks: show it again.
		c.Invalidate()
	}
	// As many marks as a little over half the pane holds, around the one
	// being read.
	room := 24
	if pane := v.list.Bounds(c); pane.H > 0 {
		room = max(8, int(pane.H*.6/railStep))
	}
	first := 0
	if n > room {
		first = min(max(at-room/2, 0), n-room)
	}
	last := min(n, first+room)
	rail.Children(func() {
		if open {
			a.railCard(c, v, at, *point, *center, func(k int) { pointAt(k, false) })
		}
		ui.Column(c.Key("rail-marks")).Padding(6, 4).AlignItems(ui.End).Children(func() {
			for k := first; k < last; k++ {
				mark := ui.ButtonBase(c.Key(k)).Label(chatAnchorLabel(v, k)).Height(railStep).Width(22).Justify(ui.End).AlignItems(ui.Center)
				if mark.Hovered() {
					pointAt(k, true)
				}
				mark.Children(func() {
					// Longer messages, longer marks: the rail reads as a map.
					w := 6 + min(float32(len(v.refs[v.users[k]].Preview))/24, 8)
					col := faint.Alpha(.6)
					switch {
					case k == at:
						w, col = 18, accent
					case k == *point:
						w, col = w+4, fg.Alpha(.7)
					}
					bar := ui.Box(c.Key("bar")).Height(2).Radius(1).Background(col).Transition(fade)
					bar.Width(bar.AnimateTo("w", w, ui.Snappy))
				}).OnClick(func() { v.jumpUser(k) })
			}
		})
	})
}

// railCard lists your messages around center, else the one being read
// (at), beside the rail: the one pointed at selected, else at.
func (a *App) railCard(c *ui.Context, v *chatView, at, point, center int, pointAt func(int)) {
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
	card := popoverLook(ui.Column(c.Key("rail-card")).Width(300)).
		Transition(ui.ElementTransition{Duration: 140 * time.Millisecond, Enter: &ui.Motion{X: 8}, Exit: &ui.Motion{X: 8}})
	card.Children(func() {
		for k := from; k < min(n, from+shown); k++ {
			row := ui.ButtonBase(c.Key(k)).Label(chatAnchorLabel(v, k)).Height(30).FillWidth().Padding(0, 8).Gap(10).Radius(radiusControl).Background(fillHover.Alpha(0))
			if row.Hovered() {
				pointAt(k)
			}
			if k == selected {
				row.Background(fillSelected)
			}
			row.Transition(fade).Children(func() {
				col := faint
				if k == at {
					col = accentInk
				}
				ui.Textf(c, "%d", k+1).FontSize(textMicro).TextColor(col).Width(20).Shrink(0)
				ui.Text(c, v.refs[v.users[k]].Preview).FontSize(textBody).SingleLine().Grow(1).MinWidth(0)
			}).OnClick(func() { v.jumpUser(k) })
		}
		ui.Box(c).Height(1).FillWidth().Margin(3, 4).Background(edge)
		s := ui.ButtonBase(c.Key("rail-search")).Label(T("User messages")).Height(28).Padding(0, 8).Gap(8).Radius(radiusControl).TextColor(faint).Background(fillHover.Alpha(0))
		if s.Hovered() {
			s.Background(fillHover).TextColor(fg)
		}
		s.Transition(fade).Children(func() {
			icon(c, "search").Size(12, 12)
			ui.Text(c, T("Search your messages…")).FontSize(textSmall).Grow(1)
			ui.Text(c, shortcut("F")).FontSize(textMicro)
		}).OnClick(v.showAnchors)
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
		if path == "" || seen[strings.ToLower(path)] {
			continue
		}
		seen[strings.ToLower(path)] = true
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
func (a *App) chatPicturesRow(c *ui.Context, v *chatView, pics []chatPic) {
	if len(pics) == 0 {
		return
	}
	ui.Row(c.Key("pictures")).Wrap().Gap(8).FillWidth().Children(func() {
		for _, p := range pics {
			a.chatPicture(c, v, p)
		}
	})
}

func (a *App) chatPicture(c *ui.Context, v *chatView, p chatPic) {
	const maxW, maxH, minSide = 420, 220, 48
	w, h := p.w, p.h
	if w <= 0 || h <= 0 {
		w, h = 320, 200
	}
	s := min(1, min(maxW/w, maxH/h))
	w, h = max(w*s, minSide), max(h*s, minSide)
	t := a.chatThumbFor(v, p)
	cell := ui.ButtonBase(c.Key(p.key)).Label(p.title()).Tooltip(p.title()).Size(w, h).Radius(radiusSurface).Clip().
		Background(fillHover).Border(1, edge)
	hovered := cell.Hovered()
	if hovered {
		cell.Border(1, controlBorderHover)
	}
	cell.Transition(fade).Children(func() {
		switch {
		case t.src != nil:
			img := ui.Image(c.Key("thumb"), t.src).Absolute().Fill().Fit(ui.Cover).
				Transition(ui.ElementTransition{Duration: 180 * time.Millisecond, Enter: &ui.Motion{}})
			zoom := img.AnimateTo("hover", map[bool]float32{true: 1.03, false: 1}[hovered], ui.Snappy)
			img.Scale(zoom, zoom)
		case t.failed:
			ui.Column(c).Fill().Center().Gap(6).Children(func() {
				icon(c, "image").Size(18, 18).TextColor(faint)
				ui.Text(c, p.title()).FontSize(textSmall).TextColor(faint).SingleLine().MaxWidth(w - 16)
			})
		}
	}).OnClick(func() {
		if t.src == nil {
			return
		}
		a.openLightbox(p.key, p.title(), t.src, p.w, p.h, func() (*picture, error) {
			if p.data != nil {
				return decodePicture(p.data, p.svg)
			}
			return readPictureFile(p.path)
		})
	})
}
