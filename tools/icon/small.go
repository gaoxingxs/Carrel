package main

import (
	"image"
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Small icons. Explorer, the taskbar and the title bar show the icon at 16
// to 48 pixels, where the C's strokes are two to six pixels wide. Scaled
// down from the large drawing, the tile's edges and the strokes fall between
// pixels and blur. Drawn at its own size, each is snapped to the pixels: the
// tile's sides on whole pixels and outlined, the strokes whole pixels wide
// and the C's outer edges on pixel boundaries. The shadow, under a pixel
// there, is left out.

// hintedUpTo is the largest size drawn snapped; larger ones are drawn as
// the large icon is.
const hintedUpTo = 48

// hinted renders the icon at size pixels, snapped to them.
func (l look) hinted(size int) *image.RGBA {
	n := float32(size)
	s := n / grid
	in := max(1, float32(math.Round(float64(inset*s))))
	box := ui.Rect{X: in, Y: in, W: n - 2*in, H: n - 2*in}
	rad := radius * s * box.W / ((grid - 2*inset) * s)
	img := ui.Render(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			l.ground(p, r, box, rad)
			p.StrokePath(tilePath(box, rad, .5), 1, l.edge)
			l.mark(snapped(markPen(p, r)))
		})
	}, size, size, 1)
	clip(img, in, rad)
	return img
}

// snapped is the pen d with the C's strokes a whole number of pixels wide,
// about the same middle, and its outer left and top edges on pixels.
func snapped(d mpen) mpen {
	const stroke, left, top = 136, 211, 219
	w := max(2, float32(math.Round(float64(stroke*d.k))))
	k := w / stroke
	// The same middle at the new scale.
	d.ox += markMidX * (d.k - k)
	d.oy += markMidY * (d.k - k)
	d.k = k
	round := func(v float32) float32 { return float32(math.Round(float64(v))) - v }
	d.ox += round(d.mx(left))
	d.oy += round(d.my(top))
	d.snap = true
	return d
}
