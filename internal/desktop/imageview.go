package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"carrel/internal/workspace"
	"github.com/dustin/go-humanize"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// pictureExts are the images Carrel shows itself, as MyGo decodes them;
// other images (ICO, TIFF, HEIC, AVIF) still open with the system.
var pictureExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true, ".svg": true,
}

func isPicture(path string) bool { return pictureExts[strings.ToLower(filepath.Ext(path))] }

// maxPictureSize is the largest image file Carrel decodes.
const maxPictureSize = 64 << 20

// picture is an image open to look at: decoded once, kept on the GPU while
// shown, its CPU pixels let go after the first frame that drew it.
type picture struct {
	src      ui.ImageSource
	w, h     float32 // its own size, in DIPs: one per pixel, as ui.Image
	bytes    int64
	shown    int
	released bool
	zoom     imageZoom
}

// readPictureFile decodes an image file for the viewer. Call it off the UI
// thread.
func readPictureFile(path string) (*picture, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxPictureSize {
		return nil, errors.New(T("The image is over 64 MB"))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p, err := decodePicture(data, strings.EqualFold(filepath.Ext(path), ".svg"))
	if err != nil {
		return nil, err
	}
	p.bytes = info.Size()
	return p, nil
}

func decodePicture(data []byte, svg bool) (*picture, error) {
	p := &picture{bytes: int64(len(data))}
	if svg {
		s, err := ui.ParseSVG(data)
		if err != nil {
			return nil, err
		}
		p.src = s
		p.w, p.h = s.Size()
	} else {
		b, err := ui.DecodeBitmap(data)
		if err != nil {
			return nil, err
		}
		w, h := b.Size()
		p.src, p.w, p.h = b, float32(w), float32(h)
	}
	if p.w <= 0 || p.h <= 0 {
		p.w, p.h = 512, 512
	}
	return p, nil
}

// Release decoded pixels after the first paint. Retained UI can replay that
// paint indefinitely without invoking the view again.
func releasePictureAfterPaint(el ui.Element, p *picture) {
	c := ui.Current()
	queued, closed := false, false
	ui.OnCleanup(func() { closed = true })
	el.Draw(func(*ui.Painter, ui.Rect) {
		if queued || p.released {
			return
		}
		queued = true
		c.Post(func() {
			if closed {
				return
			}
			p.released = true
			if b, ok := p.src.(*ui.Bitmap); ok {
				b.ReleasePixels()
			}
		})
	})
}

// thumbnail decodes an image for a list: at most edge pixels on its longer
// side, so that a screenshot costs a fraction of its pixels in memory and
// on the GPU. An SVG stays a vector.
func thumbnail(data []byte, svg bool, edge int) (ui.ImageSource, error) {
	if svg {
		return ui.ParseSVG(data)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		// Decoders package image lacks, MyGo may have.
		return ui.DecodeBitmap(data)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= edge && h <= edge {
		return ui.NewBitmap(img), nil
	}
	scale := float64(edge) / float64(max(w, h))
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return ui.NewBitmap(dst), nil
}

// pictureSize reads an image's size from its header alone.
func pictureSize(data []byte, svg bool) (w, h float32) {
	if svg {
		if s, err := ui.ParseSVG(data); err == nil {
			return s.Size()
		}
		return 0, 0
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return float32(cfg.Width), float32(cfg.Height)
}

// imageZoom is how an image canvas shows its picture: scale 0 fits it in
// the canvas, else that many screen DIPs a pixel; x, y move it from the
// middle. Drags and pinches set it at once, buttons and the wheel glide.
type imageZoom struct {
	scale, x, y  float32
	instant      bool
	drag         bool
	dragX, dragY float32
	fit          float32 // the fitting scale of the last frame
	pad          float32 // room around a fitted picture; imagePad when 0
}

const (
	minImageScale = 0.05
	maxImageScale = 32
	imagePad      = 24 // room around a fitted picture
)

func (z *imageZoom) shown() float32 {
	if z.scale == 0 {
		return z.fit
	}
	return z.scale
}

// zoomAt scales the picture by f about the point x, y of a canvas w×h, so
// that what lies under the point stays there.
func (z *imageZoom) zoomAt(f, x, y, w, h float32) {
	from := z.shown()
	if from <= 0 {
		return
	}
	to := min(max(from*f, minImageScale), maxImageScale)
	// Crossing the fitting scale stops on it, so it is easy to come back to.
	if (from-z.fit)*(to-z.fit) < 0 {
		to = z.fit
	}
	ux, uy := (x-w/2-z.x)/from, (y-h/2-z.y)/from
	z.x, z.y = x-w/2-ux*to, y-h/2-uy*to
	z.scale = to
	if to == z.fit {
		z.scale, z.x, z.y = 0, 0, 0
	}
}

// clamp keeps the picture over the canvas: centered along an axis it fits
// in, else with no gap at either edge.
func (z *imageZoom) clamp(iw, ih, w, h float32) {
	s := z.shown()
	limit := func(v, size, room float32) float32 {
		over := (size*s - room) / 2
		if over <= 0 {
			return 0
		}
		return min(max(v, -over), over)
	}
	z.x, z.y = limit(z.x, iw, w), limit(z.y, ih, h)
}

// imageCanvas shows a picture of size iw×ih DIPs to look at closely: fitted
// at first, zoomed by the wheel, a pinch or a double click about the
// pointer, dragged when larger than the canvas. It fills its parent. A
// click beside the picture calls outside, when given.
func imageCanvas(key any, src ui.ImageSource, iw, ih float32, z *imageZoom, ground style.Color, outside func()) ui.Element {
	m := currentModel()
	box := ui.Box().Key(key).Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip), style.Background(ground))
	size := box.Size()
	zoom := modelValue(func() imageZoom { return *z })
	pannable := func() bool { b := box.Bounds(); return iw*z.shown() > b.W+.5 || ih*z.shown() > b.H+.5 }
	update := func() { b := box.Bounds(); z.clamp(iw, ih, b.W, b.H); m.publish() }
	ui.Watch(size.Get, func(b, _ ui.Size) {
		if b.Width <= 0 || b.Height <= 0 || iw <= 0 || ih <= 0 {
			return
		}
		pad := z.pad
		if pad == 0 {
			pad = imagePad
		}
		z.fit = min(1, min(max(b.Width-pad*2, 1)/iw, max(b.Height-pad*2, 1)/ih))
		update()
	})
	box.OnPinch(func(ev ui.Pinch) {
		b := box.Bounds()
		z.instant = true
		z.zoomAt(ev.Scale, ev.X, ev.Y, b.W, b.H)
		update()
	})
	box.OnScroll(func(ev ui.ScrollEvent) bool {
		b := box.Bounds()
		if ev.Precise && ev.Mods&ui.Ctrl == 0 {
			if !pannable() {
				return false
			}
			z.instant = true
			z.x -= ev.DX
			z.y -= ev.DY
		} else {
			z.instant = false
			if ev.DY < 0 {
				z.zoomAt(1.25, ev.X, ev.Y, b.W, b.H)
			} else if ev.DY > 0 {
				z.zoomAt(.8, ev.X, ev.Y, b.W, b.H)
			}
		}
		update()
		return true
	})
	box.OnPointer(func(ev ui.PointerEvent) {
		b := box.Bounds()
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			if ev.Clicks == 2 {
				z.instant = false
				if z.scale == 0 && z.fit > 0 {
					target := float32(1)
					if z.fit >= 1 {
						target = 2
					}
					z.zoomAt(target/z.fit, ev.X, ev.Y, b.W, b.H)
				} else {
					z.scale, z.x, z.y = 0, 0, 0
				}
				update()
				return
			}
			if outside != nil && !pannable() {
				q := z.shown()
				if dx, dy := ev.X-b.W/2-z.x, ev.Y-b.H/2-z.y; abs(dx) > iw*q/2 || abs(dy) > ih*q/2 {
					outside()
					m.publish()
					return
				}
			}
			z.drag, z.dragX, z.dragY = pannable(), ev.X, ev.Y
		case ui.PointerMove:
			if !z.drag {
				return
			}
			z.instant = true
			z.x += ev.X - z.dragX
			z.y += ev.Y - z.dragY
			z.dragX, z.dragY = ev.X, ev.Y
		case ui.PointerRelease, ui.PointerCancel:
			z.drag = false
		}
		update()
	})
	box.Style(style.Cursor(func() style.CursorShape {
		v := zoom.Get()
		b := size.Get()
		if v.drag {
			return style.CursorGrabbing
		}
		if iw*v.shown() > b.Width+.5 || ih*v.shown() > b.Height+.5 {
			return style.CursorGrab
		}
		return style.CursorDefault
	}))
	scale := ui.NewAnimated(z.shown(), ui.Snappy)
	x := ui.NewAnimated(z.x, ui.Snappy)
	y := ui.NewAnimated(z.y, ui.Snappy)
	ui.Watch(zoom.Get, func(v, old imageZoom) {
		if v.instant || old.fit == 0 {
			scale.Jump(v.shown())
			x.Jump(v.x)
			y.Jump(v.y)
		} else {
			scale.Set(v.shown())
			x.Set(v.x)
			y.Set(v.y)
		}
	})
	box.Children(func() {
		ui.Image(func() ui.ImageSource { return src }).Fit(ui.FillBox).Key("picture").Style(style.Position(style.Absolute),
			style.Dynamic(func() style.Attr {
				q := scale.Get()
				b := size.Get()
				w, h := iw*q, ih*q
				return style.Of(style.Width(w), style.Height(h), style.Left(b.Width/2-w/2+x.Get()), style.Top(b.Height/2-h/2+y.Get()))
			}),
			style.Shadow(style.BoxShadow{Y: 2, Blur: 12, Color: style.RGBA(0, 0, 0, shadowAlpha()*.6)}))
	})
	return box
}

// zoomBar is the floating control of an image canvas: out, the scale (which
// resets to the picture's own size), in, and fit.
func zoomBar(key string, z *imageZoom) ui.Element {
	pill := popoverLook(ui.Row().Key(key).Style(style.Position(style.Absolute), style.Bottom(16), style.Left(style.Percent(50)), style.Height(36), style.Padding(4), style.Gap(2), style.Radius(18), style.Align(style.Center)).Style(style.TranslatePercent(-50, 0)))
	appear(pill, style.Transform{Y: 8})
	return pill.Children(func() {
		step := func(f float32) {
			z.instant = false
			z.zoomAt(f, 0, 0, 0, 0)
		}
		iconButton("zoom-out", "minus", T("Zoom out")).Style(style.Width(28), style.Height(28), style.Radius(14)).Disabled(modelValue(func() bool { return z.shown() <= minImageScale })).OnClick(modelAction(func() { step(0.8) }))
		pct := ui.ButtonBase().Key("zoom-actual").Label(T("Actual size")).Tooltip(T("Actual size")).Style(style.Height(28), style.MinWidth(54), style.Padding(0, 8), style.Align(style.Center), style.Justify(style.Center), style.Radius(14), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}), themeStyle(func() style.Attr {
			return style.Background(fillHover.Alpha(0))
		}))
		pct.Style(themeStyle(func() style.
			Attr {
			return style.Hover(

				style.Background(fillHover), style.TextColor(fg))
		}))

		pct.Style(fade).Children(func() {
			ui.Text(modelValue(func() string { return fmt.Sprintf("%d%%", int(math.Round(float64(z.shown()*100)))) })).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			})).ContentTransition(ui.ContentTransition{Numeric: true})
		}).OnClick(modelAction(func() {
			z.instant = false
			if z.shown() > 0 {
				z.zoomAt(1/z.shown(), 0, 0, 0, 0)
			}
		}))
		iconButton("zoom-in", "plus", T("Zoom in")).Style(style.Width(28), style.Height(28), style.Radius(14)).Disabled(modelValue(func() bool { return z.shown() >= maxImageScale })).OnClick(modelAction(func() { step(1.25) }))
		ui.Box().Style(style.Width(1), style.Height(16), style.Margin(0, 2), themeStyle(func() style.Attr {
			return style.Background(edge)
		}))
		iconButton("zoom-fit", "fit", T("Fit")).Style(style.Width(28), style.Height(28), style.Radius(14)).Disabled(modelValue(func() bool { return z.scale == 0 })).OnClick(modelAction(func() {
			z.instant = false
			z.scale, z.x, z.y = 0, 0, 0
		}))
	})
}

// pictureFacts is an image's size in pixels and on disk.
func pictureFacts(p *picture) string {
	facts := fmt.Sprintf("%d × %d", int(p.w), int(p.h))
	if _, svg := p.src.(*ui.SVG); svg {
		facts = "SVG · " + facts
	}
	if p.bytes > 0 {
		facts += " · " + humanize.IBytes(uint64(p.bytes))
	}
	return facts
}

// openPicture shows an image file in a tab, as any file opens.
func (a *App) openPicture(path, title string) {
	if d := a.docs[path]; d != nil && d.pic != nil {
		a.showDocument(&preview{Title: title, Doc: d})
		return
	}
	a.previewRequest++
	req := a.previewRequest
	go func() {
		f, err := workspace.Stat(path)
		var pic *picture
		if err == nil {
			pic, err = readPictureFile(path)
		}
		a.post(func() {
			if req != a.previewRequest {
				return
			}
			if err != nil {
				a.notify(err.Error())
				return
			}
			d := a.docs[path]
			if d == nil || d.pic == nil {
				d = newPictureDocument(path, pic, f)
				a.docs[path] = d
				a.watchDocument(path)
			}
			a.showDocument(&preview{Title: title, Doc: d})
		})
	}()
}

// newPictureDocument is an image file open in a tab: read-only, with no
// text, so that tabs, the popup and reloading treat it as any file.
func newPictureDocument(path string, pic *picture, f workspace.File) *document {
	d := &document{Path: path, file: f, pic: pic, checked: ^uint64(0)}
	d.state.Buffer = editor.NewBuffer("")
	d.state.ReadOnly = true
	return d
}

// pictureView is an image file in the center or the popup: its canvas,
// with its facts on the header and the zoom floating over it.
func (a *App) pictureView(p *preview) {
	d := p.Doc
	pic := d.pic
	popup := p == a.popup
	right := float32(12)
	if popup {
		right = 4
	}
	ui.Row().Style(style.Height(34), style.NoShrink(true), style.Padding(0, right, 0, 12), style.Gap(8)).Children(func() {
		if popup {
			fileGlyph(d.Path, 14)
			ui.Text(modelValue(func() string {
				return p.Title
			})).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), style.FontWeight(600), style.SingleLine(true), style.NoShrink(true))
		}
		ui.Text(modelValue(func() string {
			return a.shortPath(d.Path)
		})).Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(modelValue(func() string {
			return d.Path
		}))
		ui.Box().Style(style.Grow(1))
		ui.Text(pictureFacts(pic)).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), style.SingleLine(true), style.NoShrink(true))
		if popup {
			a.openDocumentButton(d)
			iconButton("popup-close", "close", modelValue(func() string {
				return Tf("Close %s", p.Title)
			})).Style(style.Width(26), style.Height(26)).OnClick(modelAction(a.closePopup))
		}
	})
	ui.Box().Key("picture-stage").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
		releasePictureAfterPaint(imageCanvas("canvas", pic.src, pic.w, pic.h, &pic.zoom, imageGround(), nil), pic)
		zoomBar("zoom", &pic.zoom)
	})
}

// imageGround is what pictures lie on: a step off the card, so that white
// and black images both keep their edges.
func imageGround() style.Color {
	if dark {
		return gray.step(1)
	}
	return gray.step(3)
}

// lightbox is a chat image shown over the window, at once from its
// thumbnail and sharp once the full picture decodes.
type lightbox struct {
	open         bool
	dialogOpen   bool
	key          string
	title        string
	thumb        ui.ImageSource
	full         *picture
	w, h         float32
	err          string
	zoom         imageZoom
	origin       ui.Rect
	originHandle ui.Element
}

// openLightbox shows a chat image over the window, decoding the full picture
// from load off the UI thread.
func (a *App) openLightbox(key, title string, thumb ui.ImageSource, w, h float32, load func() (*picture, error)) {
	a.openLightboxFrom(key, title, thumb, w, h, ui.Rect{}, ui.Element{}, load)
}

func (a *App) openLightboxFrom(key, title string, thumb ui.ImageSource, w, h float32, origin ui.Rect, originHandle ui.Element, load func() (*picture, error)) {
	if w <= 0 || h <= 0 {
		w, h = ui.ImageSize(thumb)
	}
	lb := &lightbox{open: true, dialogOpen: true, key: key, title: title, thumb: thumb, w: w, h: h, zoom: imageZoom{pad: 48}, origin: origin, originHandle: originHandle}
	a.lightbox = lb
	go func() {
		pic, err := load()
		a.post(func() {
			if a.lightbox != lb {
				return
			}
			if err != nil {
				lb.err = err.Error()
				return
			}
			lb.full = pic
			lb.w, lb.h = pic.w, pic.h
		})
	}()
}

func (a *App) lightboxView() {
	model := currentModel()
	ui.DynamicOn(modelValue(func() *lightbox { return a.lightbox }).Get, func(lb *lightbox) {
		if lb == nil {
			return
		}
		open := bindField(&lb.open)
		ui.DialogBase(open, func(backdrop, panel ui.Element) {
			ui.OnCleanup(func() {
				lb.dialogOpen = false
				lb.originHandle.Focus()
				if a.lightbox == lb {
					a.lightbox = nil
					model.schedule()
				}
			})
			reduce := ui.Untrack(ui.Current().Preferences).ReduceMotion
			anim := ui.Animation{Duration: 300 * time.Millisecond, Ease: easeFluid}
			if reduce {
				anim = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}
			}
			backdrop.Style(style.Background(style.RGBA(0, 0, 0, .92)), style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Animation: anim, Opacity: true}))
			panel.Key("lightbox").Label(lb.title).Style(style.Position(style.Absolute), style.Top(titleBarHeight), style.Left(0), style.Right(0), style.Bottom(0), style.Background(style.Transparent))
			stage := ui.Box().Key("lightbox-stage").Style(style.Position(style.Absolute), style.Top(44), style.Bottom(60), style.Left(0), style.Right(0))
			size := stage.Size()
			origin := func() style.Transform {
				sz := size.Peek()
				if reduce {
					return style.Transform{Scale: 1}
				}
				if lb.origin.W <= 0 || lb.origin.H <= 0 || sz.Width <= 0 || sz.Height <= 0 {
					return style.Transform{Scale: .95}
				}
				fit := min(1, min(max(1, sz.Width-2*lb.zoom.pad)/lb.w, max(1, sz.Height-2*lb.zoom.pad)/lb.h))
				fw, fh := max(1, lb.w*fit), max(1, lb.h*fit)
				b := stage.Bounds()
				return style.Transform{Scale: min(1.5, max(.08, min(lb.origin.W/fw, lb.origin.H/fh))), X: lb.origin.X + lb.origin.W/2 - b.X - sz.Width/2, Y: lb.origin.Y + lb.origin.H/2 - b.Y - sz.Height/2}
			}
			stage.Style(style.Enter(style.Pose(origin()), style.Opacity(0)), style.Exit(style.Pose(origin()), style.Opacity(0)), ui.Animate(&ui.Transition{Animation: anim, Pose: true, Opacity: true}))
			ui.Watch(size.Get, func(next, _ ui.Size) {
				if next.Width > 0 && next.Height > 0 {
					pose := origin()
					stage.Style(style.Enter(style.Pose(pose), style.Opacity(0)), style.Exit(style.Pose(pose), style.Opacity(0)))
				}
			})
			stage.Children(func() {
				ui.DynamicOn(modelValue(func() *picture { return lb.full }).Get, func(pic *picture) {
					src, w, h := lb.thumb, lb.w, lb.h
					if pic != nil {
						src, w, h = pic.src, pic.w, pic.h
					}
					if src != nil {
						canvas := imageCanvas("lightbox-canvas", src, w, h, &lb.zoom, style.Transparent, modelAction(func() { lb.open = false }))
						if pic != nil {
							releasePictureAfterPaint(canvas, pic)
						}
					}
				})
			})
			ui.Row().Key("lightbox-top").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(44), style.Padding(0, 12, 0, 20), style.Gap(10)).Children(func() {
				ui.Text(lb.title).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), style.TextColor(style.RGBA(255, 255, 255, .92)), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				ui.Text(modelValue(func() string {
					if lb.full != nil {
						return pictureFacts(lb.full)
					}
					return lb.err
				})).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), style.TextColor(style.RGBA(255, 255, 255, .55)), style.SingleLine(true), style.Shrink(1))
				ui.Box().Style(style.Grow(1))
				x := ui.ButtonBase().Key("lightbox-close").Label(T("Close")).Tooltip(T("Close")+" · Esc").Style(style.Width(30), style.Height(30), style.Align(style.Center), style.Justify(style.Center), style.Radius(15), style.TextColor(style.RGBA(255, 255, 255, .7)), style.Hover(style.TextColor(style.RGB(255, 255, 255)), style.Background(style.RGBA(255, 255, 255, .14))), fade)
				x.Children(func() { icon("close") }).OnClick(modelAction(func() { lb.open = false }))
			})
			ui.Box().Key("lightbox-zoom-wrap").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(60)).Children(func() { zoomBar("lightbox-zoom", &lb.zoom) })
		})
	})
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
