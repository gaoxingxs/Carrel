package main

import (
	"image"
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The folded C: a ribbon in the shape of a C whose top arm turns over at the
// upper left, showing its lighter underside, and a terminal's cursor waiting
// after it. It stands on a softly tinted ground that darkens toward its foot,
// and casts a soft shadow onto it.

// look is one appearance of the folded C: its ground, its inks, and how
// deep the shadow it casts. ground paints the tile box, its corners of
// radius rad, inside the icon's square r.
type look struct {
	ground                  func(p *ui.Painter, r, box ui.Rect, rad float32)
	inkTop, inkLow          style.Color
	foldTop, foldLow        style.Color
	shadow                  style.Color
	shadowAlpha, shadowBlur float32
	shadowDrop              float32
	// edge outlines the tile of a small icon, a pixel wide, so that it
	// shows on a window of its own color.
	edge style.Color
}

// layered are the icons drawn as ground, shadow and mark composited, by name.
var layered = map[string]look{
	"fold": {
		ground: lightGround,
		inkTop: style.Hex("#2f27ad"), inkLow: style.Hex("#1c1670"),
		foldTop: style.Hex("#a3a9ff"), foldLow: style.Hex("#6d73f2"),
		shadow: style.Hex("#1a1660"), shadowAlpha: .10, shadowBlur: 44, shadowDrop: 14,
		edge: style.Hex("#5b5e80").Alpha(.20),
	},
	"fold-dark": {
		ground: darkGround,
		inkTop: style.Hex("#8f96ff"), inkLow: style.Hex("#5a5ff0"),
		foldTop: style.Hex("#e4e6ff"), foldLow: style.Hex("#b6bbff"),
		shadow: style.Hex("#000000"), shadowAlpha: .55, shadowBlur: 30, shadowDrop: 26,
		edge: style.Hex("#ffffff").Alpha(.14),
	},
}

// lightGround is a paper faintly tinted with the mark's indigo, never quite
// white, falling into a cool shadow toward its foot.
func lightGround(p *ui.Painter, r, box ui.Rect, rad float32) {
	s := r.W / grid
	p.ClipPath(tilePath(box, rad, 0), func() {
		p.FillGradient(box, ui.LinearGradient{Angle: 180, Oklab: true, Stops: []ui.GradientStop{
			stop(style.Hex("#f5f5fa"), 0),
			stop(style.Hex("#eeeff7"), .50),
			stop(style.Hex("#e6e7f1"), .82),
			stop(style.Hex("#d8dae8"), 1),
		}}, 0)
		// Light from above, and the dark gathering at the foot.
		p.FillRadialGradient(box, ui.RadialGradient{
			Center: ui.Point{X: .5, Y: 0}, Radius: 760 * s,
			Stops: []ui.GradientStop{stop(style.Hex("#ffffff").Alpha(.75), 0), stop(style.Hex("#ffffff").Alpha(0), 1)},
		}, 0)
		p.FillRadialGradient(box, ui.RadialGradient{
			Center: ui.Point{X: .5, Y: 1.12}, Radius: 640 * s,
			Stops: []ui.GradientStop{stop(style.Hex("#2a2768").Alpha(.06), 0), stop(style.Hex("#2a2768").Alpha(0), 1)},
		}, 0)
	})
	p.StrokePath(tilePath(box, rad, 1.5*s), 3*s, style.Hex("#ffffff").Alpha(.7))
	p.StrokePath(tilePath(box, rad, .5*s), 1*s, style.Hex("#5b5e80").Alpha(.18))
}

// darkGround is the same tile at night: deep indigo, darkest at its foot.
func darkGround(p *ui.Painter, r, box ui.Rect, rad float32) {
	s := r.W / grid
	p.ClipPath(tilePath(box, rad, 0), func() {
		p.FillGradient(box, ui.LinearGradient{Angle: 180, Oklab: true, Stops: []ui.GradientStop{
			stop(style.Hex("#2b2d45"), 0),
			stop(style.Hex("#1b1c2e"), .55),
			stop(style.Hex("#08080f"), 1),
		}}, 0)
		p.FillRadialGradient(box, ui.RadialGradient{
			Center: ui.Point{X: .5, Y: 0}, Radius: 760 * s,
			Stops: []ui.GradientStop{stop(style.Hex("#a9b0ff").Alpha(.16), 0), stop(style.Hex("#a9b0ff").Alpha(0), 1)},
		}, 0)
	})
	p.StrokePath(tilePath(box, rad, 1.5*s), 3*s, style.Hex("#ffffff").Alpha(.12))
}

// The mark is drawn at markScale about the icon's middle, raised a little so
// that it and its shadow sit centred together.
const (
	markScale = .9
	markMidX  = 513 // the middle of the mark as drawn below
	markMidY  = 506
	markLift  = 10
)

// mpen draws the mark in its own coordinates, a square of 1024: a point v
// of them is at ox + v*k pixels across and oy + v*k down.
type mpen struct {
	pen
	k, ox, oy float32
	snap      bool // the cursor on whole pixels, for a small icon
}

// markPen places the mark at markScale about the icon's middle.
func markPen(p *ui.Painter, r ui.Rect) mpen {
	d := newPen(p, r)
	return mpen{d, markScale * d.s, d.x(512 - markMidX*markScale), d.y(512 - markLift - markMidY*markScale), false}
}

func (d mpen) mx(v float32) float32  { return d.ox + v*d.k }
func (d mpen) my(v float32) float32  { return d.oy + v*d.k }
func (d mpen) len(v float32) float32 { return v * d.k }

// vtx is a corner of an outline and the radius it is rounded to.
type vtx struct{ x, y, r float32 }

// rounded is a closed outline through the corners, each rounded with a
// circular arc of its radius that meets both sides tangentially.
func (d mpen) rounded(vs ...vtx) *ui.Path {
	path := &ui.Path{}
	n := len(vs)
	for i, v := range vs {
		prev, next := vs[(i+n-1)%n], vs[(i+1)%n]
		ax, ay := float64(prev.x-v.x), float64(prev.y-v.y)
		bx, by := float64(next.x-v.x), float64(next.y-v.y)
		la, lb := math.Hypot(ax, ay), math.Hypot(bx, by)
		ax, ay, bx, by = ax/la, ay/la, bx/lb, by/lb
		theta := math.Acos(max(-1, min(1, ax*bx+ay*by)))
		t := math.Tan(theta / 2)
		dist := 0.0
		if v.r > 0 && t > 1e-6 {
			dist = float64(v.r) / t
		}
		dist = min(dist, la/2, lb/2)
		r := dist * t
		h := 4.0 / 3 * math.Tan((math.Pi-theta)/4) * r
		t1x, t1y := float64(v.x)+ax*dist, float64(v.y)+ay*dist
		t2x, t2y := float64(v.x)+bx*dist, float64(v.y)+by*dist
		f := func(x, y float64) (float32, float32) { return d.mx(float32(x)), d.my(float32(y)) }
		x1, y1 := f(t1x, t1y)
		if i == 0 {
			path.MoveTo(x1, y1)
		} else {
			path.LineTo(x1, y1)
		}
		c1x, c1y := f(t1x-ax*h, t1y-ay*h)
		c2x, c2y := f(t2x-bx*h, t2y-by*h)
		x2, y2 := f(t2x, t2y)
		path.CubeTo(c1x, c1y, c2x, c2y, x2, y2)
	}
	return path.Close()
}

// The C's outline. Its strokes are 136 wide and its corners cut at 45°; the
// inner cut at the upper left, carried on to the outer edge, is where the
// ribbon folds.
func (d mpen) body() *ui.Path {
	return d.rounded(
		vtx{386, 219, 56}, vtx{650, 219, 22}, vtx{740, 309, 24}, vtx{695, 354, 12},
		vtx{449, 354, 10}, vtx{347, 456, 14}, vtx{347, 600, 14}, vtx{404, 657, 14},
		vtx{680, 657, 14}, vtx{544, 793, 18}, vtx{348, 793, 56}, vtx{211, 656, 56}, vtx{211, 394, 50},
	)
}

// fold is the ribbon's underside, showing between the top arm and the fold.
func (d mpen) fold() *ui.Path {
	return d.rounded(vtx{449, 354, 0}, vtx{251, 354, 86}, vtx{211, 394, 86}, vtx{211, 720, 0}, vtx{330, 720, 0})
}

// lower is the ribbon after the fold, lying over its underside.
func (d mpen) lower() *ui.Path {
	return d.rounded(
		vtx{347, 456, 0}, vtx{347, 600, 14}, vtx{404, 657, 14},
		vtx{680, 657, 14}, vtx{544, 793, 18}, vtx{348, 793, 56}, vtx{211, 656, 56}, vtx{211, 592, 40},
	)
}

func (d mpen) cursor() ui.Rect {
	c := ui.Rect{X: d.mx(652), Y: d.my(744), W: d.len(163), H: d.len(46)}
	if d.snap {
		// On whole pixels, and a pixel tall at least, or it is a smudge.
		round := func(v float32) float32 { return float32(math.Round(float64(v))) }
		x0, y0 := round(c.X), round(c.Y)
		c = ui.Rect{X: x0, Y: y0, W: max(1, round(c.X+c.W)-x0), H: max(1, round(c.Y+c.H)-y0)}
	}
	return c
}

func (l look) ink() ui.LinearGradient {
	return ui.LinearGradient{Angle: 165, Oklab: true, Stops: []ui.GradientStop{stop(l.inkTop, 0), stop(l.inkLow, 1)}}
}

// mark draws the folded C and the cursor.
func (l look) mark(d mpen) {
	p := d.p
	body := d.body()
	p.FillPathGradient(body, l.ink())
	p.ClipPath(body, func() {
		p.FillPathGradient(d.fold(), ui.LinearGradient{Angle: 150, Oklab: true, Stops: []ui.GradientStop{
			stop(l.foldTop, 0), stop(l.foldLow, 1),
		}})
		// The fold's crease: the underside is shaded where the ribbon lies on it.
		crease := d.lower()
		for i := range 6 {
			p.StrokePath(crease, d.len(float32(64-i*10)), l.inkLow.Alpha(.045))
		}
		p.FillPathGradient(crease, l.ink())
	})
	p.FillGradient(d.cursor(), l.ink(), d.len(8))
}

// silhouette is the mark in black, for its shadow.
func silhouette(d mpen) {
	p := d.p
	p.FillPath(d.body(), style.Hex("#000000"))
	p.Fill(d.cursor(), style.Hex("#000000"), d.len(8))
}

// render paints the ground, lays the mark's blurred shadow on it, then the
// mark: the renderer has no blur of paths, so the shadow is made here.
func (l look) render(size int) *image.RGBA {
	draw := func(fn func(*ui.Painter, ui.Rect)) *image.RGBA {
		return ui.Render(func() { ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(fn) }, size, size, 1)
	}
	ground := draw(func(p *ui.Painter, r ui.Rect) { box, rad := tile(r); l.ground(p, r, box, rad) })
	marked := draw(func(p *ui.Painter, r ui.Rect) { box, rad := tile(r); l.ground(p, r, box, rad); l.mark(markPen(p, r)) })
	shape := draw(func(p *ui.Painter, r ui.Rect) { silhouette(markPen(p, r)) })

	s := float32(size) / grid
	n := size * size
	cover := make([]float32, n)
	for i := range n {
		cover[i] = 1 - float32(shape.Pix[i*4+1])/255
	}
	shadow := make([]float32, n)
	drop := int(l.shadowDrop * s)
	for y := range size {
		for x := range size {
			if sy := y - drop; sy >= 0 {
				shadow[y*size+x] = cover[sy*size+x]
			}
		}
	}
	blur(shadow, size, int(l.shadowBlur*s/2))

	out := image.NewRGBA(image.Rect(0, 0, size, size))
	for i := range n {
		a := shadow[i] * l.shadowAlpha
		m := cover[i]
		for k, sc := range [3]uint8{l.shadow.R, l.shadow.G, l.shadow.B} {
			g := float32(ground.Pix[i*4+k])
			g = g*(1-a) + float32(sc)*a
			v := g*(1-m) + float32(marked.Pix[i*4+k])*m
			out.Pix[i*4+k] = uint8(max(0, min(255, v+.5)))
		}
		out.Pix[i*4+3] = 255
	}
	return out
}

// blur softens a square field with three box blurs each way, near enough a
// gaussian.
func blur(f []float32, size, r int) {
	if r < 1 {
		return
	}
	tmp := make([]float32, len(f))
	pass := func(src, dst []float32, stride, step int) {
		for line := range size {
			base := line * stride
			var sum float32
			at := func(i int) float32 { return src[base+max(0, min(size-1, i))*step] }
			for i := -r; i <= r; i++ {
				sum += at(i)
			}
			for i := range size {
				dst[base+i*step] = sum / float32(2*r+1)
				sum += at(i+r+1) - at(i-r)
			}
		}
	}
	for range 3 {
		pass(f, tmp, size, 1)
		pass(tmp, f, 1, size)
	}
}
