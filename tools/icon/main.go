// Builds the application's icon using the same native vector renderer as the UI.
//
// The mark is a folded C and a terminal's cursor (fold.go), on a softly tinted
// ground that darkens toward its foot; fold-dark is the same for a dark
// appearance. Its corners bend as iOS's do. The earlier marks stay as variants.
package main

import (
	"flag"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The icon is drawn in a square of 1024; the tile's inset from it, and the
// radius of its corners, are in that square.
const (
	grid   = 1024
	inset  = 52
	radius = 210
)

// The tile's corners are continuous, as iOS's: each is a quarter of a
// superellipse reaching reach radii along the sides, which meets them with
// no jump in curvature, where a circle's quarter would.
const (
	reach = 1.528665
	bend  = 3 // the superellipse's exponent
)

func main() {
	out := flag.String("out", "resources/icon.png", "the PNG written")
	variant := flag.String("variant", "workbench", "the mark: workbench, workbench-dark, fold, fold-dark, niche, c, bird, owl or cat")
	size := flag.Int("size", grid, "its width and height in pixels")
	syso := flag.Bool("syso", false, "write the executable's Windows resources, the icon at each size among them, beside main.go")
	windows := flag.Bool("windows", false, "use the Windows icon's full tile footprint")
	flag.Parse()

	if *syso {
		if err := writeSyso(".", *variant); err != nil {
			log.Fatal(err)
		}
		return
	}
	img := draw(*size, *variant)
	if *size <= hintedUpTo {
		if l, ok := layered[*variant]; ok {
			img = l.hinted(*size)
		}
	}
	if *windows {
		img = windowsIcon(*size, *variant)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0755); err != nil {
		log.Fatal(err)
	}
	f, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}

// draw renders the icon at size pixels square, at any size from its vectors.
func draw(size int, variant string) *image.RGBA {
	if isBitmapVariant(variant) {
		return drawBitmap(size, variant, false)
	}
	paint, ok := marks[variant]
	if _, l := layered[variant]; !ok && !l {
		log.Fatalf("no mark %q", variant)
	}
	if l, ok := layered[variant]; ok {
		img := l.render(size)
		s := float32(size) / grid
		clip(img, inset*s, radius*s)
		return img
	}
	img := ui.Render(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(paint)
	}, size, size, 1)
	// The renderer paints a frame's outside white, as a window's shows what is
	// behind the content: cut the square down to the tile.
	s := float32(size) / grid
	clip(img, inset*s, radius*s)
	return img
}

// marks are the icons drawn, by name.
var marks = map[string]func(*ui.Painter, ui.Rect){
	"niche": niche,
	"c":     func(p *ui.Painter, r ui.Rect) { ground(p, r); mark(p, r) },
	"bird":  func(p *ui.Painter, r ui.Rect) { paper(p, r); perch(p, r); bird(p, r) },
	"owl":   func(p *ui.Painter, r ui.Rect) { paper(p, r); perch(p, r); owl(p, r) },
	"cat":   func(p *ui.Painter, r ui.Rect) { paper(p, r); cat(p, r) },
}

// stop is a color of a gradient, at its place along it.
func stop(c style.Color, at float32) ui.GradientStop { return ui.GradientStop{Color: c, At: at} }

// ground is the rounded square the mark sits on: the window's dark, a light
// from above, the theme's cyan in a corner, and corners that fall away.
func ground(p *ui.Painter, r ui.Rect) {
	s := r.W / grid
	box, rad := tile(r)
	p.ClipPath(tilePath(box, rad, 0), func() {
		p.FillGradient(box, ui.LinearGradient{Angle: 168, Oklab: true, Stops: []ui.GradientStop{
			stop(style.Hex("#333c5e"), 0),
			stop(style.Hex("#1e2334"), .52),
			stop(style.Hex("#0d0f16"), 1),
		}}, 0)
		p.FillRadialGradient(box, ui.RadialGradient{
			Center: ui.Point{X: .5, Y: .02}, Radius: 820 * s,
			Stops: []ui.GradientStop{stop(style.Hex("#a9b6ff").Alpha(.26), 0), stop(style.Hex("#a9b6ff").Alpha(0), .64)},
		}, 0)
		p.FillRadialGradient(box, ui.RadialGradient{
			Center: ui.Point{X: .86, Y: .92}, Radius: 560 * s,
			Stops: []ui.GradientStop{stop(style.Hex("#5fe0ff").Alpha(.14), 0), stop(style.Hex("#5fe0ff").Alpha(0), .8)},
		}, 0)
		p.FillRadialGradient(box, ui.RadialGradient{
			Center: ui.Point{X: .5, Y: .46}, Radius: 520 * s,
			Stops: []ui.GradientStop{
				stop(style.Hex("#05060b").Alpha(0), .58),
				stop(style.Hex("#05060b").Alpha(.42), 1),
			},
		}, 0)
	})

	// Lit along its top, so the tile reads as raised.
	p.StrokePath(tilePath(box, rad, 1.5*s), 3*s, style.Hex("#ffffff").Alpha(.14))
	p.StrokePath(tilePath(box, rad, 4*s), 2*s, style.Hex("#000000").Alpha(.28))
}

// mark is the C, and the desk it turns around.
func mark(p *ui.Painter, r ui.Rect) {
	s := r.W / grid
	cx, cy := r.X+r.W/2, r.Y+r.H/2

	p.FillRadialGradient(ui.Rect{X: cx - 460*s, Y: cy - 460*s, W: 920 * s, H: 920 * s}, ui.RadialGradient{
		Center: ui.Point{X: .5, Y: .5}, Radius: 430 * s,
		Stops: []ui.GradientStop{stop(style.Hex("#7482ff").Alpha(.20), 0), stop(style.Hex("#7482ff").Alpha(0), 1)},
	}, 0)

	turn := &ui.Path{}
	turn.Circle(cx, cy, 318*s).Trim(.055, .845).Cap(ui.RoundCap)
	p.StrokePathGradient(turn, 106*s, ui.LinearGradient{Angle: 155, Oklab: true, Stops: []ui.GradientStop{
		stop(style.Hex("#e2e7ff"), 0), stop(style.Hex("#a2adff"), .52), stop(style.Hex("#5fe3ff"), 1),
	}})

	desk := 206 * s
	box := ui.Rect{X: cx - desk/2, Y: cy - desk/2, W: desk, H: desk}
	p.FillGradient(box, ui.LinearGradient{Angle: 158, Oklab: true, Stops: []ui.GradientStop{
		stop(style.Hex("#ffffff"), 0), stop(style.Hex("#bcc6ff"), 1),
	}}, 60*s)
}

// clip makes every pixel outside the tile transparent, feathered a pixel, so
// that the icon shows its corners on whatever holds it.
func clip(img *image.RGBA, inset, radius float32) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	x0, y0 := inset, inset
	x1, y1 := float32(w)-inset, float32(h)-inset
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			d := tileDistance(float32(x)+.5, float32(y)+.5, x0, y0, x1, y1, radius)
			if d <= -.5 {
				continue
			}
			cover := max(0, min(.5-d, 1))
			c := img.RGBAAt(x, y)
			if cover == 0 {
				img.SetRGBA(x, y, color.RGBA{})
				continue
			}
			scale := func(v uint8) uint8 { return uint8(float32(v) * cover) }
			img.SetRGBA(x, y, color.RGBA{scale(c.R), scale(c.G), scale(c.B), scale(c.A)})
		}
	}
}

// tileDistance is how far a point is from the tile's edge, negative inside,
// with corners of radius r as tilePath bends them.
func tileDistance(px, py, x0, y0, x1, y1, r float32) float32 {
	cx, cy := (x0+x1)/2, (y0+y1)/2
	c := min(r*reach, (x1-x0)/2, (y1-y0)/2)
	qx := float64(float32(math.Abs(float64(px-cx))) - ((x1-x0)/2 - c))
	qy := float64(float32(math.Abs(float64(py-cy))) - ((y1-y0)/2 - c))
	if qx <= 0 || qy <= 0 {
		return float32(max(qx, qy)) - c
	}
	// In a corner, the superellipse's own measure over its slope is the
	// distance near the edge, which is all the feathering needs.
	f := math.Pow(math.Pow(qx, bend)+math.Pow(qy, bend), 1.0/bend)
	slope := math.Hypot(math.Pow(qx/f, bend-1), math.Pow(qy/f, bend-1))
	return float32((f - float64(c)) / slope)
}

// tilePath is the tile's outline, in from its edge by in: straight sides
// and continuous corners.
func tilePath(box ui.Rect, r, in float32) *ui.Path {
	x0, y0, x1, y1 := box.X+in, box.Y+in, box.X+box.W-in, box.Y+box.H-in
	c := min(r*reach, (x1-x0)/2, (y1-y0)/2)
	// Each corner's center and the way it faces, clockwise from the top
	// right; each quarter runs from one side to the next.
	corners := [4]struct{ x, y, sx, sy float32 }{
		{x1 - c, y0 + c, 1, -1}, {x1 - c, y1 - c, 1, 1}, {x0 + c, y1 - c, -1, 1}, {x0 + c, y0 + c, -1, -1},
	}
	const steps = 64
	path := &ui.Path{}
	for i, k := range corners {
		for j := 0; j <= steps; j++ {
			u := float64(j) / steps * math.Pi / 2
			a, b := math.Pow(math.Sin(u), 2.0/bend), math.Pow(math.Cos(u), 2.0/bend)
			if i%2 == 1 {
				a, b = b, a
			}
			x, y := k.x+k.sx*c*float32(a), k.y+k.sy*c*float32(b)
			if i == 0 && j == 0 {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
		}
	}
	return path.Close()
}

// The flat style: a paper tile and one ink silhouette, as the icons the person
// pointed at.
var (
	paperTop  = style.Hex("#fdfdfc")
	paperLow  = style.Hex("#f5f5f3")
	ink       = style.Hex("#17181b")
	paperEdge = style.Hex("#e9e9e6")
)

// paper is the tile: near white, all but flat, with an edge that keeps it off
// a white page.
func paper(p *ui.Painter, r ui.Rect) {
	s := r.W / grid
	box, rad := tile(r)
	p.ClipPath(tilePath(box, rad, 0), func() {
		p.FillGradient(box, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			stop(paperTop, 0), stop(paperLow, 1),
		}}, 0)
	})
	p.StrokePath(tilePath(box, rad, s), 2*s, paperEdge)
}

// perch is the desk's edge the mark stands on.
func perch(p *ui.Painter, r ui.Rect) {
	s := r.W / grid
	p.Fill(ui.Rect{X: r.X + 268*s, Y: r.Y + 726*s, W: 500 * s, H: 15 * s}, ink, 7.5*s)
}

// pen draws in the icon's own coordinates: a square of 1024.
type pen struct {
	p *ui.Painter
	r ui.Rect
	s float32
}

func newPen(p *ui.Painter, r ui.Rect) pen { return pen{p, r, r.W / grid} }

func (d pen) x(v float32) float32 { return d.r.X + v*d.s }
func (d pen) y(v float32) float32 { return d.r.Y + v*d.s }

// tri fills a triangle, in the icon's coordinates.
func (d pen) tri(x0, y0, x1, y1, x2, y2 float32) {
	path := &ui.Path{}
	path.MoveTo(d.x(x0), d.y(y0)).LineTo(d.x(x1), d.y(y1)).LineTo(d.x(x2), d.y(y2)).Close()
	d.p.FillPath(path, ink)
}

// blob fills an ellipse, in the icon's coordinates.
func (d pen) blob(cx, cy, rx, ry float32, c style.Color) {
	path := &ui.Path{}
	const k = 0.5522847498
	x0, y0, w, h := d.x(cx-rx), d.y(cy-ry), rx*2*d.s, ry*2*d.s
	cx0, cy0 := x0+w/2, y0+h/2
	rx0, ry0 := w/2, h/2
	path.MoveTo(cx0+rx0, cy0)
	path.CubeTo(cx0+rx0, cy0+ry0*k, cx0+rx0*k, cy0+ry0, cx0, cy0+ry0)
	path.CubeTo(cx0-rx0*k, cy0+ry0, cx0-rx0, cy0+ry0*k, cx0-rx0, cy0)
	path.CubeTo(cx0-rx0, cy0-ry0*k, cx0-rx0*k, cy0-ry0, cx0, cy0-ry0)
	path.CubeTo(cx0+rx0*k, cy0-ry0, cx0+rx0, cy0-ry0*k, cx0+rx0, cy0)
	path.Close()
	d.p.FillPath(path, c)
}

// limb fills a bar standing on the perch, in the icon's coordinates.
func (d pen) limb(x, top, bottom, w float32) {
	d.p.Fill(ui.Rect{X: d.x(x - w/2), Y: d.y(top), W: w * d.s, H: (bottom - top) * d.s}, ink, w/2*d.s)
}

// bird is a bird on the desk's edge, facing the work.
func bird(p *ui.Painter, r ui.Rect) {
	d := newPen(p, r)
	// Tail: two feathers, notched, to the left.
	d.tri(288, 600, 452, 560, 430, 648)
	d.tri(272, 658, 432, 620, 442, 708)
	// Body, head, beak: one silhouette where they overlap.
	d.blob(516, 606, 152, 116, ink)
	d.blob(602, 488, 94, 90, ink)
	d.tri(682, 458, 772, 492, 680, 516)
	// Wing: the paper showing through, an almond at the shoulder.
	wing := &ui.Path{}
	wing.MoveTo(d.x(452), d.y(608))
	wing.CubeTo(d.x(494), d.y(552), d.x(590), d.y(544), d.x(628), d.y(588))
	wing.CubeTo(d.x(588), d.y(646), d.x(496), d.y(652), d.x(452), d.y(608))
	wing.Close()
	p.FillPath(wing, paperLow)
	// Eye.
	d.blob(642, 464, 13, 13, paperTop)
	// Legs.
	d.limb(506, 700, 730, 13)
	d.limb(576, 700, 730, 13)
}

// catSit is the cat without the desk's edge under it.
func catSit(p *ui.Painter, r ui.Rect) { cat(p, r) }

// owl on the desk's edge, its eyes on the person.
func owl(p *ui.Painter, r ui.Rect) {
	d := newPen(p, r)
	// Ears, out and up.
	d.tri(344, 452, 402, 320, 480, 424)
	d.tri(680, 452, 622, 320, 544, 424)
	// The body, wider at its foot.
	d.blob(512, 560, 198, 212, ink)
	// The face: two discs, as an owl's, cut out of it.
	d.blob(452, 512, 104, 104, paperLow)
	d.blob(572, 512, 104, 104, paperLow)
	// The eyes, and the beak between them.
	d.blob(452, 508, 50, 50, ink)
	d.blob(572, 508, 50, 50, ink)
	d.tri(512, 548, 486, 606, 538, 606)
	// Feet.
	d.limb(470, 690, 734, 26)
	d.limb(554, 690, 734, 26)
}

// cat sitting, its tail curled: the one at the desk.
func cat(p *ui.Painter, r ui.Rect) {
	d := newPen(p, r)

	// The tail, curled up at the right.
	tail := &ui.Path{}
	tail.MoveTo(d.x(628), d.y(760))
	tail.CubeTo(d.x(742), d.y(752), d.x(772), d.y(660), d.x(716), d.y(600))
	p.StrokePath(tail, 46*d.s, ink)

	// The body: a pear, wider where it sits.
	body := &ui.Path{}
	body.MoveTo(d.x(392), d.y(760))
	body.CubeTo(d.x(376), d.y(672), d.x(414), d.y(600), d.x(462), d.y(570))
	body.CubeTo(d.x(492), d.y(550), d.x(532), d.y(550), d.x(562), d.y(570))
	body.CubeTo(d.x(610), d.y(600), d.x(648), d.y(672), d.x(632), d.y(760))
	body.CubeTo(d.x(580), d.y(804), d.x(444), d.y(804), d.x(392), d.y(760))
	body.Close()
	p.FillPath(body, ink)

	// The head, and its ears.
	d.blob(512, 486, 122, 112, ink)
	d.tri(420, 424, 428, 296, 506, 376)
	d.tri(604, 424, 596, 296, 518, 376)

	// Eyes: the paper showing through.
	d.blob(466, 476, 24, 28, paperLow)
	d.blob(558, 476, 24, 28, paperLow)
}

// tile is the rounded square every mark sits on.
func tile(r ui.Rect) (ui.Rect, float32) {
	s := r.W / grid
	return ui.Rect{X: r.X + inset*s, Y: r.Y + inset*s, W: (grid - 2*inset) * s, H: (grid - 2*inset) * s}, radius * s
}

// sky fills the tile from top to bottom through stops, lit along its edge.
func sky(p *ui.Painter, r ui.Rect, stops ...ui.GradientStop) {
	s := r.W / grid
	box, rad := tile(r)
	p.ClipPath(tilePath(box, rad, 0), func() {
		p.FillGradient(box, ui.LinearGradient{Angle: 180, Oklab: true, Stops: stops}, 0)
	})
	p.StrokePath(tilePath(box, rad, 1.5*s), 3*s, style.Hex("#ffffff").Alpha(.10))
}

// glow is light falling off from a point, in the icon's coordinates.
func (d pen) glow(cx, cy, reach float32, c style.Color, strength float32) {
	d.p.FillRadialGradient(ui.Rect{X: d.x(cx - reach), Y: d.y(cy - reach), W: 2 * reach * d.s, H: 2 * reach * d.s}, ui.RadialGradient{
		Center: ui.Point{X: .5, Y: .5}, Radius: reach * d.s,
		Stops: []ui.GradientStop{stop(c.Alpha(strength), 0), stop(c.Alpha(0), 1)},
	}, 0)
}

// arch is a doorway's outline: straight sides and a round top, in the icon's
// coordinates.
func (d pen) arch(left, right, top, bottom float32) *ui.Path {
	const k = 0.5522847498
	rad := (right - left) / 2
	mid, spring := left+rad, top+rad
	path := &ui.Path{}
	path.MoveTo(d.x(left), d.y(bottom)).LineTo(d.x(left), d.y(spring))
	path.CubeTo(d.x(left), d.y(spring-rad*k), d.x(mid-rad*k), d.y(top), d.x(mid), d.y(top))
	path.CubeTo(d.x(mid+rad*k), d.y(top), d.x(right), d.y(spring-rad*k), d.x(right), d.y(spring))
	path.LineTo(d.x(right), d.y(bottom)).Close()
	return path
}

// niche is the carrel itself: an alcove lit late, the desk across it.
func niche(p *ui.Painter, r ui.Rect) {
	sky(p, r, stop(style.Hex("#232a52"), 0), stop(style.Hex("#141833"), .6), stop(style.Hex("#0c0e1d"), 1))
	d := newPen(p, r)
	d.glow(512, 560, 470, style.Hex("#ffb560"), .30)
	p.FillPathGradient(d.arch(348, 676, 208, 716), ui.LinearGradient{Angle: 180, Oklab: true, Stops: []ui.GradientStop{
		stop(style.Hex("#ffe4a8"), 0), stop(style.Hex("#ffb35f"), .62), stop(style.Hex("#f2804a"), 1),
	}})
	// The desk is the alcove's sill, wider than it, and books stand on it.
	shade := style.Hex("#141833")
	p.Fill(ui.Rect{X: d.x(286), Y: d.y(706), W: 452 * d.s, H: 40 * d.s}, shade, 20*d.s)
	p.Fill(ui.Rect{X: d.x(398), Y: d.y(670), W: 150 * d.s, H: 36 * d.s}, shade, 8*d.s)
	p.Fill(ui.Rect{X: d.x(414), Y: d.y(630), W: 116 * d.s, H: 34 * d.s}, shade, 8*d.s)
}
