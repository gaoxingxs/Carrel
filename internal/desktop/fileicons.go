package desktop

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Files show what they are at a glance, after Winc's file icons
// (github.com/DEEIX-AI/Winc, Apache-2.0; see NOTICE): a line mark for the
// kind of file alone, without a page around it, which in a column of files
// would leave a row of the same grey frames; languages as their letters
// (TS, PY, GO, RS…), drawn in lines as the marks are; and each kind in a
// color of its own, brighter on the dark theme and deeper on the light.
// Only documents, binaries and files not known lie on a folded page.

// Marks are drawn in a 15×15 box around its middle, their design grid
// ±3.5 scaled by markScale, in lines markStroke wide, as Winc draws them.
const (
	markBox    = 15.0
	markScale  = 1.55
	markStroke = 1.25
	markDot    = 2.4 // a dot's diameter
)

// glyph builds a mark: strokes on one path, and shapes of their own.
type glyph struct {
	path, shapes strings.Builder
}

func num(v float64) string { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }

func (g *glyph) moveTo(x, y float64) { g.path.WriteString("M" + num(x) + " " + num(y)) }
func (g *glyph) lineTo(x, y float64) { g.path.WriteString("L" + num(x) + " " + num(y)) }

// line strokes from one point to another, in box coordinates.
func (g *glyph) line(x0, y0, x1, y1 float64) {
	g.moveTo(x0, y0)
	g.lineTo(x1, y1)
}

// arc continues the path round (cx, cy) from angle from to angle to, in
// radians clockwise from the right, as Winc's Stroke::Arc; it moves to its
// start first unless the path is there.
func (g *glyph) arc(cx, cy, r, from, to float64, join bool) {
	x0, y0 := cx+r*math.Cos(from), cy+r*math.Sin(from)
	x1, y1 := cx+r*math.Cos(to), cy+r*math.Sin(to)
	if !join {
		g.moveTo(x0, y0)
	}
	large, sweep := 0, 1
	if math.Abs(to-from) > math.Pi {
		large = 1
	}
	if to < from {
		sweep = 0
	}
	g.path.WriteString("A" + num(r) + " " + num(r) + " 0 " + strconv.Itoa(large) + " " + strconv.Itoa(sweep) + " " + num(x1) + " " + num(y1))
}

func (g *glyph) circle(cx, cy, r float64) {
	g.shapes.WriteString(`<circle cx="` + num(cx) + `" cy="` + num(cy) + `" r="` + num(r) + `"/>`)
}

func (g *glyph) dot(cx, cy, d float64) {
	g.shapes.WriteString(`<circle cx="` + num(cx) + `" cy="` + num(cy) + `" r="` + num(d/2) + `" fill="currentColor" stroke="none"/>`)
}

func (g *glyph) ellipse(cx, cy, rx, ry float64) {
	g.shapes.WriteString(`<ellipse cx="` + num(cx) + `" cy="` + num(cy) + `" rx="` + num(rx) + `" ry="` + num(ry) + `"/>`)
}

// rect outlines a rounded box, or fills one.
func (g *glyph) rect(x, y, w, h, r float64, fill bool) {
	paint := ""
	if fill {
		paint = ` fill="currentColor" stroke="none"`
	}
	g.shapes.WriteString(`<rect x="` + num(x) + `" y="` + num(y) + `" width="` + num(w) + `" height="` + num(h) + `" rx="` + num(r) + `"` + paint + `/>`)
}

func (g *glyph) svg() *ui.SVG {
	body := g.shapes.String()
	if g.path.Len() > 0 {
		body = `<path d="` + g.path.String() + `"/>` + body
	}
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 15 15" fill="none" stroke="currentColor" stroke-width="` + num(markStroke) + `" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

// mark draws a glyph in design units round the middle of the box.
type mark struct {
	glyph
	cx, cy float64
}

func newMark() *mark { return &mark{cx: markBox / 2, cy: markBox / 2} }

func (m *mark) p(x, y float64) (float64, float64) { return m.cx + x*markScale, m.cy + y*markScale }

// seg strokes a segment in design units.
func (m *mark) seg(x0, y0, x1, y1 float64) {
	ax, ay := m.p(x0, y0)
	bx, by := m.p(x1, y1)
	m.line(ax, ay, bx, by)
}

// poly strokes a polyline in design units.
func (m *mark) poly(points ...[2]float64) {
	for i, pt := range points {
		x, y := m.p(pt[0], pt[1])
		if i == 0 {
			m.moveTo(x, y)
		} else {
			m.lineTo(x, y)
		}
	}
}

// page is a folded sheet, 9.5×12, its corners round and the top right
// folded down, which documents lie on.
func (m *mark) page() {
	const w, h, r, fold, f = 9.5, 12.0, 3.0, 2.85, 1.5
	x, y := m.cx-w/2, m.cy-h/2
	right, bottom := x+w, y+h
	m.arc(x+r, y+r, r, -math.Pi, -math.Pi/2, false)
	m.lineTo(right-fold, y)
	m.lineTo(right, y+fold)
	m.lineTo(right, bottom-r)
	m.arc(right-r, bottom-r, r, 0, math.Pi/2, true)
	m.lineTo(x+r, bottom)
	m.arc(x+r, bottom-r, r, math.Pi/2, math.Pi, true)
	m.lineTo(x, y+r)
	// The fold.
	m.moveTo(right-fold, y)
	m.lineTo(right-fold, y+fold-f)
	m.arc(right-fold+f, y+fold-f, f, math.Pi, math.Pi/2, true)
	m.lineTo(right, y+fold)
}

// The marks, by name.
var fileMarks = map[string]func(m *mark){
	"code": func(m *mark) {
		m.poly([2]float64{-1.25, -2.5}, [2]float64{-3.5, 0}, [2]float64{-1.25, 2.5})
		m.poly([2]float64{1.25, -2.5}, [2]float64{3.5, 0}, [2]float64{1.25, 2.5})
	},
	"text": func(m *mark) {
		m.page()
		for _, row := range [][2]float64{{-1.5, 5}, {1, 5}, {3.5, 3.25}} {
			m.line(m.cx-2.5, m.cy+row[0], m.cx-2.5+row[1], m.cy+row[0])
		}
	},
	"data": func(m *mark) {
		for _, y := range []float64{-1.5, 1.75} {
			x, yy := m.p(-2.75, y)
			m.dot(x, yy, markDot)
		}
		m.seg(-0.5, -1.5, 3, -1.5)
		m.seg(-0.5, 1.75, 2, 1.75)
	},
	"shell": func(m *mark) {
		m.poly([2]float64{-3.25, -2.25}, [2]float64{-1, 0}, [2]float64{-3.25, 2.25})
		m.seg(0.5, 2.25, 3.25, 2.25)
	},
	"image": func(m *mark) {
		k := markScale
		m.rect(m.cx-3.5*k, m.cy-3.25*k, 7*k, 6.5*k, 1.5, false)
		m.poly([2]float64{-3.5, 2.5}, [2]float64{-1, -0.25}, [2]float64{1, 1.75}, [2]float64{2, 0.75}, [2]float64{3.5, 2.25})
		x, y := m.p(1.5, -1.5)
		m.dot(x, y, markDot-0.4)
	},
	"archive": func(m *mark) {
		k := markScale
		m.rect(m.cx-3.5*k, m.cy-3.5*k, 7*k, 7*k, 1.5, false)
		m.seg(-0.6, -3.5, 0, -3.5)
		m.seg(-0.6, -2.25, 0.6, -2.25)
		m.seg(-0.6, -1, 0.6, -1)
		m.rect(m.cx-1*k, m.cy+0.5*k, 2*k, 2.25*k, 0.75, true)
	},
	"audio": func(m *mark) {
		m.poly([2]float64{0.75, 2}, [2]float64{0.75, -3.25}, [2]float64{3, -2.25})
		x, y := m.p(-0.9, 2.25)
		m.dot(x, y, markDot+1)
	},
	"video": func(m *mark) {
		k := markScale
		m.rect(m.cx-3.5*k, m.cy-3*k, 7*k, 6*k, 1.5, false)
		m.poly([2]float64{-1, -1.5}, [2]float64{1.75, 0}, [2]float64{-1, 1.5}, [2]float64{-1, -1.5})
	},
	"font": func(m *mark) {
		m.poly([2]float64{-3.25, 3}, [2]float64{0, -3.25}, [2]float64{3.25, 3})
		m.seg(-1.75, 0.75, 1.75, 0.75)
	},
	"binary": func(m *mark) {
		m.page()
		for _, y := range []float64{-0.25, 2.5} {
			for _, x := range []float64{-2.25, 0, 2.25} {
				m.dot(m.cx+x, m.cy+y, 1.75)
			}
		}
	},
	"lock": func(m *mark) {
		k := markScale
		m.arc(m.cx, m.cy-1.25*k, 1.75*k, -math.Pi, 0, false)
		m.seg(-1.75, -1.25, -1.75, 0)
		m.seg(1.75, -1.25, 1.75, 0)
		m.rect(m.cx-3*k, m.cy, 6*k, 3.75*k, 1, false)
	},
	"json": func(m *mark) {
		for _, s := range []float64{-1, 1} {
			m.poly([2]float64{s, -3.5}, [2]float64{2 * s, -3}, [2]float64{2 * s, -0.75}, [2]float64{3 * s, 0}, [2]float64{2 * s, 0.75}, [2]float64{2 * s, 3}, [2]float64{s, 3.5})
		}
	},
	"markdown": func(m *mark) {
		m.seg(-0.75, -3.25, -1.5, 3.25)
		m.seg(1.75, -3.25, 1, 3.25)
		m.seg(-3, -1.25, 3.25, -1.25)
		m.seg(-3.25, 1.25, 3, 1.25)
	},
	"docker": func(m *mark) {
		s := 2 * markScale
		for _, at := range [][2]float64{{-2.4, 0.6}, {0, 0.6}, {2.4, 0.6}, {-1.2, -1.8}, {1.2, -1.8}} {
			x, y := m.p(at[0], at[1])
			m.rect(x-s/2, y-s/2, s, s, 0.4, true)
		}
		m.seg(-3.5, 3, 3.5, 3)
	},
	"git": func(m *mark) {
		const node = 1.1
		k := markScale
		m.seg(-2.25, -3.75, -2.25, 2.25-node)
		tx, ty := m.p(2.25, -2.25)
		bx, by := m.p(-2.25, 2.25)
		m.circle(tx, ty, node*k)
		m.circle(bx, by, node*k)
		ax, ay := m.p(-2.25+node, -2.25+node)
		m.arc(ax, ay, (4.5-node)*k, 0, math.Pi/2, false)
	},
	"license": func(m *mark) {
		k := markScale
		m.circle(m.cx, m.cy-1*k, 2.25*k)
		m.seg(-1.1, 1, -1.75, 3.5)
		m.seg(1.1, 1, 1.75, 3.5)
	},
	"info": func(m *mark) {
		x, y := m.p(0, -3)
		m.dot(x, y, markDot)
		m.poly([2]float64{-1, -0.75}, [2]float64{0, -0.75}, [2]float64{0, 3})
		m.seg(-1.25, 3, 1.25, 3)
	},
	"key": func(m *mark) {
		k := markScale
		m.circle(m.cx-1.5*k, m.cy-1.5*k, 1.6*k)
		m.seg(-0.35, -0.35, 3, 3)
		m.seg(1.75, 1.75, 2.75, 0.75)
	},
	"package": func(m *mark) {
		m.poly([2]float64{0, -3.5}, [2]float64{3, -1.75}, [2]float64{3, 1.75}, [2]float64{0, 3.5}, [2]float64{-3, 1.75}, [2]float64{-3, -1.75}, [2]float64{0, -3.5})
		m.poly([2]float64{-3, -1.75}, [2]float64{0, 0}, [2]float64{3, -1.75})
		m.seg(0, 0, 0, 3.5)
	},
	"table": func(m *mark) {
		m.poly([2]float64{-3.25, -3}, [2]float64{3.25, -3}, [2]float64{3.25, 3}, [2]float64{-3.25, 3}, [2]float64{-3.25, -3})
		m.seg(-3.25, -0.75, 3.25, -0.75)
		m.seg(-3.25, 1.25, 3.25, 1.25)
		m.seg(-0.5, -3, -0.5, 3)
	},
	"database": func(m *mark) {
		k := markScale
		rx, ry := 3*k, 1.2*k
		m.ellipse(m.cx, m.cy-2.5*k, rx, ry)
		m.moveTo(m.cx+rx, m.cy+2.5*k)
		m.path.WriteString("A" + num(rx) + " " + num(ry) + " 0 0 1 " + num(m.cx-rx) + " " + num(m.cy+2.5*k))
		m.seg(-3, -2.5, -3, 2.5)
		m.seg(3, -2.5, 3, 2.5)
	},
	"java": func(m *mark) {
		k := markScale
		m.poly([2]float64{-3.25, -0.5}, [2]float64{1.75, -0.5}, [2]float64{1, 3}, [2]float64{-2.5, 3}, [2]float64{-3.25, -0.5})
		m.arc(m.cx+2*k, m.cy+0.9*k, 1.1*k, -math.Pi/2, math.Pi/2, false)
		m.poly([2]float64{-1.6, -2}, [2]float64{-1, -3}, [2]float64{-1.6, -4})
		m.poly([2]float64{0.3, -2}, [2]float64{0.9, -3}, [2]float64{0.3, -4})
	},
	"config": func(m *mark) {
		// Eight teeth, narrower at their tips, and the hub.
		const root, tip, hub = 4.1, 5.7, 1.6
		step := math.Pi / 4
		base, top := step*0.3, step*0.17
		at := func(a, r float64) (float64, float64) { return m.cx + r*math.Cos(a), m.cy + r*math.Sin(a) }
		for i := range 8 {
			a := float64(i) * step
			for j, pt := range [][2]float64{{a - base, root}, {a - top, tip}, {a + top, tip}, {a + base, root}} {
				x, y := at(pt[0], pt[1])
				if i == 0 && j == 0 {
					m.moveTo(x, y)
				} else {
					m.lineTo(x, y)
				}
			}
		}
		m.path.WriteString("Z")
		m.circle(m.cx, m.cy, hub)
	},
	"plain": func(m *mark) { m.page() },
}

// monogram draws a language's letters, each in a 4×6 cell of lines, as
// Winc draws them: no font has a bold at this size, and the interface's
// is too thin there.
func monogram(text string) *ui.SVG {
	letters := map[rune][][][2]float64{
		'T': {{{0, 0}, {4, 0}}, {{2, 0}, {2, 6}}},
		'S': {{{4, 0.9}, {3.1, 0}, {0.9, 0}, {0, 0.9}, {0, 2.1}, {0.9, 3}, {3.1, 3}, {4, 3.9}, {4, 5.1}, {3.1, 6}, {0.9, 6}, {0, 5.1}}},
		'J': {{{4, 0}, {4, 4.8}, {2.8, 6}, {1.2, 6}, {0, 4.8}}},
		'P': {{{0, 6}, {0, 0}, {3, 0}, {4, 1}, {4, 2}, {3, 3}, {0, 3}}},
		'Y': {{{0, 0}, {2, 3}, {4, 0}}, {{2, 3}, {2, 6}}},
		'G': {{{4, 1}, {3, 0}, {1, 0}, {0, 1}, {0, 5}, {1, 6}, {3, 6}, {4, 5}, {4, 3}, {2.25, 3}}},
		'O': {{{1, 0}, {3, 0}, {4, 1}, {4, 5}, {3, 6}, {1, 6}, {0, 5}, {0, 1}, {1, 0}}},
		'R': {{{0, 6}, {0, 0}, {3, 0}, {4, 1}, {4, 2}, {3, 3}, {0, 3}}, {{2, 3}, {4, 6}}},
		'C': {{{4, 1}, {3, 0}, {1, 0}, {0, 1}, {0, 5}, {1, 6}, {3, 6}, {4, 5}}},
		'K': {{{0, 0}, {0, 6}}, {{4, 0}, {0, 4}}, {{1.5, 2.5}, {4, 6}}},
		'B': {{{0, 3}, {0, 0}, {2.8, 0}, {3.7, 0.9}, {3.7, 2.1}, {2.8, 3}, {0, 3}}, {{0, 3}, {0, 6}, {3.1, 6}, {4, 5.1}, {4, 3.9}, {3.1, 3}}},
		'W': {{{0, 0}, {1, 6}, {2, 2.5}, {3, 6}, {4, 0}}},
		'E': {{{4, 0}, {0, 0}, {0, 6}, {4, 6}}, {{0, 3}, {3, 3}}},
		'+': {{{0, 3}, {2.5, 3}}, {{1.25, 1.75}, {1.25, 4.25}}},
		'#': {{{1, 1.25}, {0.6, 5.25}}, {{2.4, 1.25}, {2, 5.25}}, {{0, 2.5}, {3, 2.5}}, {{0, 4}, {3, 4}}},
	}
	widthOf := func(r rune) float64 {
		switch r {
		case '+':
			return 2.5
		case '#':
			return 3
		}
		return 4
	}
	const gap = 1.5
	width := 0.0
	for i, r := range text {
		if i > 0 {
			width += gap
		}
		width += widthOf(r)
	}
	scale := math.Min(11/width, 1.3)
	left, top := markBox/2-width*scale/2, markBox/2-3*scale
	g := &glyph{}
	x := 0.0
	for _, r := range text {
		for _, stroke := range letters[r] {
			for i, pt := range stroke {
				px, py := left+(x+pt[0])*scale, top+pt[1]*scale
				if i == 0 {
					g.moveTo(px, py)
				} else {
					g.lineTo(px, py)
				}
			}
		}
		x += widthOf(r) + gap
	}
	return g.svg()
}

// folderIcon is a folder 15×12 in the box: a tab at its top left, round
// corners; open, its front tips forward.
func folderIcon(open bool) *ui.SVG {
	const h, c = markStroke / 2, 2.0
	l, t, r, b := h, 1.5+h, markBox-h, 13.5-h
	tab, lid := l+5, t+2
	g := &glyph{}
	g.moveTo(l, b-c)
	g.lineTo(l, t+c)
	g.arc(l+c, t+c, c, -math.Pi, -math.Pi/2, true)
	g.lineTo(tab, t)
	g.lineTo(tab+1.5, lid)
	g.lineTo(r-c, lid)
	g.arc(r-c, lid+c, c, -math.Pi/2, 0, true)
	if open {
		front := lid + 3
		g.lineTo(r, front)
		g.moveTo(l+2.75, front)
		g.lineTo(r+0.25, front)
		g.lineTo(r-2, b)
		g.lineTo(l+c, b)
		g.arc(l+c, b-c, c, math.Pi/2, math.Pi, true)
		g.moveTo(l+2.75, front)
		g.lineTo(l+0.4, b-0.75)
	} else {
		g.lineTo(r, b-c)
		g.arc(r-c, b-c, c, 0, math.Pi/2, true)
		g.lineTo(l+c, b)
		g.arc(l+c, b-c, c, math.Pi/2, math.Pi, true)
	}
	return g.svg()
}

// fileIcons are the marks of files and folders, by name, among icons.
var fileIcons = func() map[string]*ui.SVG {
	out := map[string]*ui.SVG{"folder-closed": folderIcon(false), "folder-open": folderIcon(true)}
	for name, draw := range fileMarks {
		m := newMark()
		draw(m)
		out["kind-"+name] = m.svg()
	}
	for _, letters := range []string{"TS", "ETS", "JS", "PY", "GO", "RS", "C", "C++", "C#", "KT", "RB", "SW"} {
		out["kind-"+letters] = monogram(letters)
	}
	// The toolbar's, in the toolbar's own lines.
	out["file-plus"] = svg(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4M9 15h6M12 18v-6"/>`)
	out["folder-plus"] = svg(`<path d="M12 10v6M9 13h6M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>`)
	return out
}()

func init() {
	for name, i := range fileIcons {
		icons[name] = i
	}
}

// tint is a kind's color on the dark theme and on the light.
type tint [2]uint32

func (t tint) color() style.Color {
	c := t[1]
	if dark {
		c = t[0]
	}
	return style.RGBA(uint8(c>>16), uint8(c>>8), uint8(c), 1)
}

// The kinds' colors, as Winc's.
var (
	tGrey    = tint{0x9AA0AA, 0x5F6570}
	tDim     = tint{0x80858F, 0x8A8F99}
	tShell   = tint{0x8CCB84, 0x3D7F35}
	tYellow  = tint{0xE0BD6A, 0x93700F}
	tOrange  = tint{0xE68C66, 0xB04F24}
	tBlue    = tint{0x72A8E0, 0x2F68A8}
	tPurple  = tint{0xB38BE6, 0x7246B5}
	tRed     = tint{0xE57373, 0xB23A3A}
	tGreen   = tint{0x7CC38A, 0x2E8540}
	tTeal    = tint{0x5CC6B8, 0x16806F}
	tPink    = tint{0xE38AC0, 0xA83E7F}
	tDoc     = tint{0x8FB3D9, 0x44709E}
	tDocker  = tint{0x5AA9E6, 0x1D63B8}
	tGit     = tint{0xF0806A, 0xC4442E}
	tToml    = tint{0xD89A6A, 0x9A5A25}
	tNpm     = tint{0xE57373, 0xC03A3A}
	tRust    = tint{0xE79A6C, 0xB4551E}
	tGo      = tint{0x6CC4DC, 0x1C7F99}
	tReact   = tint{0x61D0EC, 0x0E8AA8}
	tPython  = tint{0x6CA6E0, 0x2F6FB0}
	tJS      = tint{0xE6C35C, 0x9A7A0E}
	tTS      = tint{0x6C9FE0, 0x2D62B0}
	tC       = tint{0x8FA6D6, 0x4A65A0}
	tCSharp  = tint{0x9B8BE0, 0x5A47B0}
	tArchive = tint{0xC9A06A, 0x8A6420}
	tPlain   = tint{0x9AA0AA, 0x6B707A}
)

type fileKindDef struct {
	mark string
	tint tint
}

func kinds(def fileKindDef, names ...string) map[string]fileKindDef {
	out := map[string]fileKindDef{}
	for _, n := range names {
		out[n] = def
	}
	return out
}

func merge(maps ...map[string]fileKindDef) map[string]fileKindDef {
	out := map[string]fileKindDef{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// fileNames are files known by their whole name, lower case.
var fileNames = merge(
	kinds(fileKindDef{"docker", tDocker}, "dockerfile", "containerfile", ".dockerignore"),
	kinds(fileKindDef{"git", tGit}, ".gitignore", ".gitattributes", ".gitmodules", ".gitkeep", ".gitconfig", ".mailmap", ".git-blame-ignore-revs"),
	kinds(fileKindDef{"lock", tDim}, "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lockb", "bun.lock", "cargo.lock", "poetry.lock",
		"pipfile.lock", "composer.lock", "gemfile.lock", "go.sum", "flake.lock", "uv.lock", "podfile.lock", "mix.lock"),
	kinds(fileKindDef{"package", tNpm}, "package.json"),
	kinds(fileKindDef{"package", tRust}, "cargo.toml"),
	kinds(fileKindDef{"package", tGo}, "go.mod", "go.work"),
	kinds(fileKindDef{"package", tPython}, "pyproject.toml", "setup.py", "setup.cfg", "pipfile", "requirements.txt"),
	kinds(fileKindDef{"package", tPurple}, "composer.json", "build.gradle", "build.gradle.kts", "pom.xml"),
	kinds(fileKindDef{"package", tRed}, "gemfile", "podfile"),
	kinds(fileKindDef{"shell", tShell}, "makefile", "gnumakefile", "justfile", "rakefile", "vagrantfile", "brewfile", "procfile", "jenkinsfile", "cmakelists.txt"),
	kinds(fileKindDef{"text", tDoc}, "authors", "changelog", "contributing", "changes", "history"),
	kinds(fileKindDef{"data", tGrey}, "codeowners", "owners"),
)

// fileExts are files known by their extension, lower case, without the dot.
var fileExts = merge(
	kinds(fileKindDef{"PY", tPython}, "py", "pyi", "pyw", "pyx", "ipynb"),
	kinds(fileKindDef{"RS", tRust}, "rs"),
	kinds(fileKindDef{"JS", tJS}, "js", "mjs", "cjs"),
	kinds(fileKindDef{"JS", tReact}, "jsx"),
	kinds(fileKindDef{"TS", tTS}, "ts", "mts", "cts"),
	kinds(fileKindDef{"TS", tReact}, "tsx"),
	kinds(fileKindDef{"ETS", tTS}, "ets"),
	kinds(fileKindDef{"GO", tGo}, "go"),
	kinds(fileKindDef{"java", tint{0xE08C5A, 0xA9521D}}, "java"),
	kinds(fileKindDef{"KT", tPurple}, "kt", "kts"),
	kinds(fileKindDef{"code", tPurple}, "scala", "sc", "groovy", "gradle", "ex", "exs", "heex", "erl", "hrl", "gleam", "hs", "lhs", "elm", "purs", "ml", "mli", "re", "res", "tf", "tfvars", "hcl", "nix", "dhall", "bicep"),
	kinds(fileKindDef{"SW", tint{0xF0845E, 0xC4441E}}, "swift"),
	kinds(fileKindDef{"C", tC}, "c", "h"),
	kinds(fileKindDef{"C++", tC}, "cpp", "cc", "hpp", "cxx", "hh", "hxx", "ino", "cu"),
	kinds(fileKindDef{"code", tC}, "m", "mm"),
	kinds(fileKindDef{"C#", tCSharp}, "cs", "csx"),
	kinds(fileKindDef{"code", tCSharp}, "fs", "fsx", "vb"),
	kinds(fileKindDef{"code", tOrange}, "html", "htm", "xhtml", "vue", "svelte", "astro", "wxml", "xml", "xsd", "xsl", "xslt", "plist", "csproj", "fsproj", "vbproj", "props", "targets", "xib", "storyboard", "wsdl"),
	kinds(fileKindDef{"code", tBlue}, "css", "scss", "less", "sass", "styl", "pcss", "wxss", "pl", "pm", "tcl", "awk", "sed"),
	kinds(fileKindDef{"database", tYellow}, "sql", "psql", "mysql", "pgsql", "sqlite", "sqlite3", "db", "mdb", "duckdb"),
	kinds(fileKindDef{"code", tPink}, "prisma", "graphql", "gql"),
	kinds(fileKindDef{"RB", tRed}, "rb", "erb", "rake", "gemspec"),
	kinds(fileKindDef{"code", tint{0x8F9BD8, 0x4D5AA0}}, "php", "phtml"),
	kinds(fileKindDef{"code", tint{0x6C8FE0, 0x2A4FB0}}, "lua", "luau"),
	kinds(fileKindDef{"code", tint{0x5CB8E6, 0x1A78A8}}, "dart"),
	kinds(fileKindDef{"code", tint{0x7FA8D8, 0x3B6AA0}}, "r", "rmd", "jl"),
	kinds(fileKindDef{"code", tGreen}, "clj", "cljs", "cljc", "edn", "lisp", "el", "scm", "rkt", "vim", "vimrc"),
	kinds(fileKindDef{"code", tYellow}, "zig", "nim", "v", "odin", "d", "wxs"),
	kinds(fileKindDef{"code", tTeal}, "proto", "thrift", "capnp", "fbs", "wgsl", "glsl", "hlsl", "metal", "frag", "vert", "shader"),
	kinds(fileKindDef{"code", tGrey}, "asm", "s", "sol", "move", "cairo"),
	kinds(fileKindDef{"shell", tShell}, "sh", "bash", "zsh", "fish", "ksh", "csh", "bashrc", "zshrc", "profile", "bash_profile", "zprofile", "mk", "cmake", "just", "nu"),
	kinds(fileKindDef{"shell", tBlue}, "ps1", "psm1", "psd1", "bat", "cmd"),
	kinds(fileKindDef{"json", tYellow}, "json", "jsonc", "json5", "jsonl", "ndjson", "geojson", "webmanifest"),
	kinds(fileKindDef{"config", tRed}, "yaml", "yml"),
	kinds(fileKindDef{"config", tToml}, "toml"),
	kinds(fileKindDef{"config", tGrey}, "ini", "cfg", "conf", "config", "properties", "editorconfig", "npmrc", "yarnrc", "nvmrc", "prettierrc", "eslintrc", "babelrc", "browserslistrc", "stylelintrc", "reg", "desktop", "service"),
	kinds(fileKindDef{"key", tYellow}, "env"),
	kinds(fileKindDef{"data", tDim}, "ignore", "npmignore", "eslintignore", "prettierignore", "keep"),
	kinds(fileKindDef{"table", tGreen}, "csv", "tsv", "psv", "xls", "xlsx", "numbers", "ods"),
	kinds(fileKindDef{"binary", tYellow}, "parquet", "arrow", "feather", "avro", "orc", "h5", "hdf5", "npy", "npz", "pkl", "pickle"),
	kinds(fileKindDef{"markdown", tDoc}, "md", "markdown", "mdx"),
	kinds(fileKindDef{"text", tDoc}, "rst", "adoc", "asciidoc", "org", "tex", "bib", "typ"),
	kinds(fileKindDef{"text", tGrey}, "txt", "text", "log", "out", "rtf", "nfo"),
	kinds(fileKindDef{"text", tRed}, "pdf"),
	kinds(fileKindDef{"text", tBlue}, "doc", "docx", "pages", "odt", "epub"),
	kinds(fileKindDef{"text", tOrange}, "ppt", "pptx", "key", "odp"),
	kinds(fileKindDef{"text", tGreen}, "diff", "patch"),
	kinds(fileKindDef{"image", tPurple}, "png", "apng", "jpg", "jpeg", "jpe", "jfif", "gif", "webp", "bmp", "dib", "ico", "cur", "icns", "heic", "heif",
		"avif", "tif", "tiff", "psd", "raw", "cr2", "nef", "dng", "tga", "exr", "hdr", "jxl", "qoi"),
	kinds(fileKindDef{"image", tYellow}, "svg", "svgz", "ai", "eps", "sketch", "fig", "xcf"),
	kinds(fileKindDef{"audio", tPink}, "mp3", "wav", "flac", "aac", "m4a", "ogg", "oga", "opus", "aiff", "aif", "mid", "midi", "wma", "caf"),
	kinds(fileKindDef{"video", tRed}, "mp4", "m4v", "mov", "mkv", "webm", "avi", "wmv", "flv", "mpg", "mpeg", "3gp", "ogv"),
	kinds(fileKindDef{"font", tRed}, "ttf", "otf", "woff", "woff2", "ttc", "eot", "pfb"),
	kinds(fileKindDef{"archive", tArchive}, "zip", "tar", "gz", "tgz", "bz2", "tbz2", "xz", "txz", "zst", "lz4", "7z", "rar", "br", "lz", "lzma", "cab",
		"jar", "war", "ear", "whl", "egg", "crate", "gem", "nupkg", "vsix", "apk", "aab", "ipa", "xpi", "deb", "rpm", "pkg", "dmg", "iso", "img", "msi", "snap", "appimage"),
	kinds(fileKindDef{"binary", tGrey}, "exe", "dll", "so", "dylib", "a", "lib", "o", "obj", "bin", "class", "pyc", "pyo", "wasm", "elf", "pdb", "node", "rlib", "rmeta", "dat"),
	kinds(fileKindDef{"lock", tDim}, "lock", "lockb"),
	kinds(fileKindDef{"lock", tYellow}, "pem", "crt", "cer", "der", "p12", "pfx", "pub", "asc", "gpg", "sig", "keystore", "jks", "csr"),
)

// fileKind is the mark of a file, as an icon's name, and its color in the
// palette in use: by its whole name first (Dockerfile, go.mod,
// .gitignore), then by its extension, else a plain page.
func fileKind(name string) (string, style.Color) {
	lower := strings.ToLower(name)
	if i := strings.LastIndexAny(lower, `/\`); i >= 0 {
		lower = lower[i+1:]
	}
	// What comes before the first dot: README.md, LICENSE.txt and
	// docker-compose.yml are known by it.
	stem, _, _ := strings.Cut(lower, ".")
	k, ok := fileNames[lower]
	switch {
	case ok:
	case strings.HasPrefix(lower, "dockerfile.") || strings.HasSuffix(lower, ".dockerfile"),
		(stem == "docker-compose" || stem == "compose") && (strings.HasSuffix(lower, ".yml") || strings.HasSuffix(lower, ".yaml")):
		k, ok = fileKindDef{"docker", tDocker}, true
	case stem == "license" || stem == "licence" || stem == "copying":
		k, ok = fileKindDef{"license", tYellow}, true
	case stem == "notice":
		k, ok = fileKindDef{"text", tDoc}, true
	case stem == "readme":
		k, ok = fileKindDef{"info", tDoc}, true
	case strings.HasPrefix(lower, ".env"):
		k, ok = fileKindDef{"key", tYellow}, true
	default:
		// A name a dot begins and no other dot follows (.bashrc) is its
		// own extension.
		ext := lower
		if rest, dotted := strings.CutPrefix(lower, "."); !dotted || strings.Contains(rest, ".") {
			if i := strings.LastIndexByte(lower, '.'); i >= 0 {
				ext = lower[i+1:]
			} else {
				ext = ""
			}
		} else {
			ext = rest
		}
		k, ok = fileExts[ext]
	}
	if !ok {
		k = fileKindDef{"plain", tPlain}
	}
	return "kind-" + k.mark, k.tint.color()
}

// fileGlyph is a file's mark in its color.
func fileGlyph(name string, size float32) ui.Element {
	ic, _ := fileKind(name)
	return icon(ic).Style(style.Width(size), style.Height(size), themeStyle(func() style.Attr { _, col := fileKind(name); return style.TextColor(col) }))
}

// folderGlyph is a folder's mark: open while it shows its files, and
// fainter for one hidden by its dot.
func folderGlyph(name string, open bool, size float32) ui.Element {
	ic := "folder-closed"
	if open {
		ic = "folder-open"
	}
	return icon(ic).Style(style.Width(size), style.Height(size), themeStyle(func() style.Attr {
		col := muted
		if strings.HasPrefix(name, ".") || name == "node_modules" {
			col = faint
		}
		return style.TextColor(col)
	}))
}
