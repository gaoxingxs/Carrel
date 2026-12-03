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

// drawn counts the frames that showed the picture; once one drew it, the
// GPU holds it and its decoded pixels go (DecodeBitmap decodes them again
// if ever needed).
func (p *picture) drawn() {
	p.shown++
	if p.shown < 3 || p.released {
		return
	}
	p.released = true
	if b, ok := p.src.(*ui.Bitmap); ok {
		b.ReleasePixels()
	}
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
func imageCanvas(c *ui.Context, key any, src ui.ImageSource, iw, ih float32, z *imageZoom, ground ui.Color, outside func()) ui.Element {
	box := ui.Box(c.Key(key)).Absolute().Fill().Clip().Background(ground)
	b := box.Bounds()
	if b.W <= 0 || b.H <= 0 || iw <= 0 || ih <= 0 {
		c.Invalidate() // laid out next frame
		return box
	}
	// Small pictures fit at their own size: a fitted icon is not a blur.
	pad := z.pad
	if pad == 0 {
		pad = imagePad
	}
	z.fit = min(1, min(max(b.W-pad*2, 1)/iw, max(b.H-pad*2, 1)/ih))
	z.clamp(iw, ih, b.W, b.H)
	pannable := iw*z.shown() > b.W+.5 || ih*z.shown() > b.H+.5
	box.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputZoom:
			z.instant = true
			z.zoomAt(ev.Scale, ev.X, ev.Y, b.W, b.H)
		case ui.InputScroll:
			if ev.Precise && ev.Mods&ui.Ctrl == 0 {
				if !pannable {
					return false
				}
				z.instant = true
				z.x, z.y = z.x-ev.DX, z.y-ev.DY
				return true
			}
			z.instant = false
			switch {
			case ev.DY < 0:
				z.zoomAt(1.25, ev.X, ev.Y, b.W, b.H)
			case ev.DY > 0:
				z.zoomAt(0.8, ev.X, ev.Y, b.W, b.H)
			}
		case ui.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			if ev.Clicks == 2 {
				// Fitted: to its own size where clicked, or twice it for a
				// picture that already fits at it. Zoomed: back to fit.
				z.instant = false
				if z.scale == 0 {
					target := float32(1)
					if z.fit >= 1 {
						target = 2
					}
					z.zoomAt(target/z.fit, ev.X, ev.Y, b.W, b.H)
				} else {
					z.scale, z.x, z.y = 0, 0, 0
				}
				return true
			}
			if outside != nil && !pannable {
				s := z.shown()
				if dx, dy := ev.X-b.W/2-z.x, ev.Y-b.H/2-z.y; abs(dx) > iw*s/2 || abs(dy) > ih*s/2 {
					outside()
					return true
				}
			}
			z.drag, z.dragX, z.dragY = pannable, ev.X, ev.Y
		case ui.InputPointerMove:
			if !z.drag {
				return false
			}
			z.instant = true
			z.x, z.y = z.x+ev.X-z.dragX, z.y+ev.Y-z.dragY
			z.dragX, z.dragY = ev.X, ev.Y
		case ui.InputPointerUp:
			z.drag = false
		default:
			return false
		}
		return true
	})
	switch {
	case z.drag:
		box.Cursor(ui.CursorGrabbing)
	case pannable:
		box.Cursor(ui.CursorGrab)
	}
	box.Children(func() {
		img := ui.Image(c.Key("picture"), src).Absolute().Fit(ui.FillBox)
		s, x, y := z.shown(), z.x, z.y
		if z.instant {
			s, x, y = img.Jump("s", s), img.Jump("x", x), img.Jump("y", y)
		} else {
			s, x, y = img.AnimateTo("s", s, ui.Snappy), img.AnimateTo("x", x, ui.Snappy), img.AnimateTo("y", y, ui.Snappy)
		}
		w, h := iw*s, ih*s
		img.Left(b.W/2-w/2+x).Top(b.H/2-h/2+y).Size(w, h)
		// Transparency reads against a hairline and a soft shadow rather
		// than a checkerboard, which would cost a rectangle a square.
		img.Shadow(0, 2, 12, 0, ui.RGBA(0, 0, 0, shadowAlpha()*.6))
	})
	return box
}

// zoomBar is the floating control of an image canvas: out, the scale (which
// resets to the picture's own size), in, and fit.
func zoomBar(c *ui.Context, key string, z *imageZoom) ui.Element {
	pill := popoverLook(ui.Row(c.Key(key)).Absolute().Bottom(16).LeftPercent(50).TranslatePercent(-50, 0).Height(36).Padding(4).Gap(2).Radius(18).AlignItems(ui.Center))
	appear(c, pill, ui.Pose{Y: 8, Fade: 1})
	return pill.Children(func() {
		step := func(f float32) {
			z.instant = false
			z.zoomAt(f, 0, 0, 0, 0)
		}
		iconButton(c, "zoom-out", "minus", T("Zoom out")).Size(28, 28).Radius(14).Disabled(z.shown() <= minImageScale).OnClick(func() { step(0.8) })
		pct := ui.ButtonBase(c.Key("zoom-actual")).Label(T("Actual size")).Tooltip(T("Actual size")).Height(28).MinWidth(54).Padding(0, 8).Center().Radius(14).TextColor(muted).Background(fillHover.Alpha(0))
		if pct.Hovered() {
			pct.Background(fillHover).TextColor(fg)
		}
		pct.Transition(fade).Children(func() {
			ui.Textf(c, "%d%%", int(math.Round(float64(z.shown()*100)))).FontSize(textSmall).ContentTransition(ui.ContentTransition{Numeric: true})
		}).OnClick(func() {
			z.instant = false
			if z.shown() > 0 {
				z.zoomAt(1/z.shown(), 0, 0, 0, 0)
			}
		})
		iconButton(c, "zoom-in", "plus", T("Zoom in")).Size(28, 28).Radius(14).Disabled(z.shown() >= maxImageScale).OnClick(func() { step(1.25) })
		ui.Box(c).Width(1).Height(16).Margin(0, 2).Background(edge)
		iconButton(c, "zoom-fit", "fit", T("Fit")).Size(28, 28).Radius(14).Disabled(z.scale == 0).OnClick(func() {
			z.instant = false
			z.scale, z.x, z.y = 0, 0, 0
		})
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
func (a *App) pictureView(c *ui.Context, p *preview) {
	d := p.Doc
	pic := d.pic
	popup := p == a.popup
	right := float32(12)
	if popup {
		right = 4
	}
	ui.Row(c).Height(34).Shrink(0).Padding(0, right, 0, 12).Gap(8).Children(func() {
		if popup {
			fileGlyph(c, d.Path, 14)
			ui.Text(c, p.Title).FontSize(textBody).FontWeight(600).SingleLine().Shrink(0)
		}
		ui.Text(c, a.shortPath(d.Path)).Font(a.monoFont()).FontSize(textSmall).TextColor(faint).SingleLine().Shrink(1).MinWidth(0).Tooltip(d.Path)
		ui.Box(c).Grow(1)
		ui.Text(c, pictureFacts(pic)).FontSize(textSmall).TextColor(faint).SingleLine().Shrink(0)
		if popup {
			a.openDocumentButton(c, d)
			iconButton(c, "popup-close", "close", Tf("Close %s", p.Title)).Size(26, 26).OnClick(a.closePopup)
		}
	})
	ui.Box(c.Key("picture-stage")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		imageCanvas(c, "canvas", pic.src, pic.w, pic.h, &pic.zoom, imageGround(), nil)
		zoomBar(c, "zoom", &pic.zoom)
	})
	pic.drawn()
}

// imageGround is what pictures lie on: a step off the card, so that white
// and black images both keep their edges.
func imageGround() ui.Color {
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
	originHandle ui.Handle
}

// openLightbox shows a chat image over the window, decoding the full picture
// from load off the UI thread.
func (a *App) openLightbox(key, title string, thumb ui.ImageSource, w, h float32, load func() (*picture, error)) {
	a.openLightboxFrom(key, title, thumb, w, h, ui.Rect{}, ui.Handle{}, load)
}

func (a *App) openLightboxFrom(key, title string, thumb ui.ImageSource, w, h float32, origin ui.Rect, originHandle ui.Handle, load func() (*picture, error)) {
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

func (a *App) lightboxView(c *ui.Context) {
	lb := a.lightbox
	if lb == nil {
		return
	}
	if !lb.dialogOpen && lb.open {
		lb.open = false
	}
	if !lb.open && c.Instant() {
		lb.originHandle.Focus(c)
		a.lightbox = nil
		return
	}
	lb.dialogOpen = true
	var done bool
	ui.DialogBase(c.Key("lightbox"), &lb.dialogOpen, func(backdrop, panel ui.Element) {
		started := ui.Local(panel, "lb-started", func() bool { return false })
		target := float32(0)
		if lb.open {
			if *started {
				target = 1
			} else {
				*started = true
				c.Invalidate()
			}
		}
		reduce := c.Preferences().ReduceMotion
		anim := ui.Animation{Duration: 300 * time.Millisecond, Ease: easeFluid}
		if reduce {
			anim = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}
		}
		p := min(1, max(0, panel.AnimateTo("lb-progress", target, anim)))
		if !lb.open && p <= 0.001 {
			done = true
			return
		}
		backdrop.Background(ui.RGBA(0, 0, 0, .92*p))
		// Below the title bar, which keeps the window's own buttons.
		panel.Absolute().Top(titleBarHeight).Left(0).Right(0).Bottom(0).Background(ui.Transparent).Label(lb.title).IgnoreInput(!lb.open)
		src := lb.thumb
		if lb.full != nil {
			src = lb.full.src
		}
		// The picture keeps clear of the header and of the zoom.
		stage := ui.Box(c.Key("lightbox-stage")).Absolute().Top(44).Bottom(60).Left(0).Right(0)
		if reduce {
			stage.Opacity(p)
		} else if sb := stage.Bounds(); lb.origin.W > 0 && lb.origin.H > 0 && sb.W > 0 && sb.H > 0 && lb.w > 0 && lb.h > 0 {
			fit := min(1, min(max(1, sb.W-2*lb.zoom.pad)/lb.w, max(1, sb.H-2*lb.zoom.pad)/lb.h))
			fw, fh := max(1, lb.w*fit), max(1, lb.h*fit)
			s0 := min(1.5, max(0.08, min(lb.origin.W/fw, lb.origin.H/fh)))
			tx, ty := sb.X+sb.W/2, sb.Y+sb.H/2
			ox, oy := lb.origin.X+lb.origin.W/2, lb.origin.Y+lb.origin.H/2
			sc := s0 + (1-s0)*p
			stage.Translate((ox-tx)*(1-p), (oy-ty)*(1-p)).Scale(sc, sc)
		} else {
			sc := 0.95 + 0.05*p
			stage.Scale(sc, sc).Opacity(p)
		}
		stage.Children(func() {
			if src != nil {
				imageCanvas(c, "lightbox-canvas", src, lb.w, lb.h, &lb.zoom, ui.Transparent, func() { lb.open = false })
			}
		})
		if lb.full != nil {
			lb.full.drawn()
		}
		var chrome float32
		switch {
		case reduce:
			chrome = p
		case lb.open:
			chrome = min(1, max(0, (p-0.45)/0.55))
		default:
			chrome = min(1, max(0, (p-0.70)/0.30))
		}
		ui.Row(c.Key("lightbox-top")).Absolute().Top(0).Left(0).Right(0).Height(44).Padding(0, 12, 0, 20).Gap(10).Opacity(chrome).Children(func() {
			ui.Text(c, lb.title).FontSize(textBody).TextColor(ui.RGBA(255, 255, 255, .92)).SingleLine().Shrink(1).MinWidth(0)
			if lb.full != nil {
				ui.Text(c, pictureFacts(lb.full)).FontSize(textSmall).TextColor(ui.RGBA(255, 255, 255, .55)).SingleLine().Shrink(0)
			} else if lb.err != "" {
				ui.Text(c, lb.err).FontSize(textSmall).TextColor(red).SingleLine().Shrink(1)
			}
			ui.Box(c).Grow(1)
			// White on the dark backdrop, whatever the theme.
			x := ui.ButtonBase(c.Key("lightbox-close")).Label(T("Close")).Tooltip(T("Close")+" · Esc").Size(30, 30).Center().Radius(15).
				TextColor(ui.RGBA(255, 255, 255, .7)).Background(ui.RGBA(255, 255, 255, 0))
			if x.Hovered() {
				x.TextColor(ui.RGB(255, 255, 255)).Background(ui.RGBA(255, 255, 255, .14))
			}
			x.Transition(fade).Children(func() { icon(c, "close") }).OnClick(func() { lb.open = false })
		})
		ui.Box(c.Key("lightbox-zoom-wrap")).Absolute().Left(0).Right(0).Bottom(0).Height(60).Opacity(chrome).Children(func() {
			zoomBar(c, "lightbox-zoom", &lb.zoom)
		})
	})
	if done {
		lb.originHandle.Focus(c)
		a.lightbox = nil
	}
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
