package font

import (
	"math"

	"github.com/timzifer/forma/internal/be"
)

// color holds the coloured glyphs of COLR and the colours of CPAL.
type color struct {
	colr     be.Data
	cpal     be.Data
	bases    be.Data // BaseGlyphList of version 1
	layers   be.Data
	clips    be.Data
	varIndex be.Data
	store    store
}

func (c *color) init(p *program) {
	c.colr, c.cpal = p.Table("COLR"), p.Table("CPAL")
	if c.colr.U16(0) >= 1 {
		c.bases, c.layers, c.clips = c.colr.At32(14), c.colr.At32(18), c.colr.At32(22)
		c.varIndex, c.store = c.colr.At32(26), readStore(c.colr.At32(30))
	}
}

// HasColor reports whether the font has glyphs in several colours, drawn or as
// pictures.
func (f *Font) HasColor() bool {
	return f.color.colr != nil || len(f.bitmaps.strikes) > 0 || len(f.bitmaps.sizes) > 0 && f.Table("CBDT") != nil
}

// Color is a colour with straight alpha.
type Color struct{ R, G, B, A uint8 }

// NumPalettes returns how many sets of colours the font has.
func (f *Font) NumPalettes() int { return f.color.cpal.U16(4) }

// PaletteColor returns a colour of a palette. ok is false for the colour of the
// text, which has the number 0xFFFF, and for those that do not exist.
func (f *Font) PaletteColor(palette, i int) (c Color, ok bool) {
	d := f.color.cpal
	if i >= d.U16(2) {
		return Color{}, false
	}
	if palette < 0 || palette >= d.U16(4) {
		palette = 0
	}
	r := d.Slice(int(d.U32(8))+4*(d.U16(12+2*palette)+i), 4)
	if r == nil {
		return Color{}, false
	}
	return Color{r[2], r[1], r[0], r[3]}, true
}

// Affine is a transformation: x' = XX*x + XY*y + DX, y' = YX*x + YY*y + DY.
type Affine struct{ XX, YX, XY, YY, DX, DY float32 }

// Mul returns the transformation that applies n first and then m.
func (m Affine) Mul(n Affine) Affine {
	return Affine{
		float32(m.XX*n.XX) + float32(m.XY*n.YX), float32(m.YX*n.XX) + float32(m.YY*n.YX),
		float32(m.XX*n.XY) + float32(m.XY*n.YY), float32(m.YX*n.XY) + float32(m.YY*n.YY),
		float32(m.XX*n.DX) + float32(m.XY*n.DY) + m.DX, float32(m.YX*n.DX) + float32(m.YY*n.DY) + m.DY,
	}
}

// PaintColor is a colour of a palette, or of the text.
type PaintColor struct {
	Color
	// Text is set for the colour of the text, of which only A is known.
	Text bool
	// Alpha is what remains of the colour, from 0 to 1. A includes it.
	Alpha float32
}

// A Stop is a colour at a place of a gradient.
type Stop struct {
	At    float32
	Color PaintColor
}

// Extend is what is beyond the ends of a gradient.
type Extend uint8

const (
	Pad Extend = iota
	Repeat
	Reflect
)

// A Gradient is a change of colours. All points are in units of the font.
type Gradient struct {
	Kind GradientKind
	// P0 and P1 are the ends of a linear gradient, the centres of the circles of a
	// radial one, and P0 the centre of a sweep.
	P0, P1 Point
	R0, R1 float32
	// Start and End are the angles of a sweep in degrees, counterclockwise.
	Start, End float32
	Extend     Extend
	Stops      []Stop
}

// GradientKind is a kind of gradient.
type GradientKind uint8

const (
	Linear GradientKind = iota
	Radial
	Sweep
)

// Composite is how a layer is put on what is below, by the numbers of COLR.
type Composite uint8

const (
	CompositeClear Composite = iota
	CompositeSrc
	CompositeDest
	CompositeSrcOver
	CompositeDestOver
	CompositeSrcIn
	CompositeDestIn
	CompositeSrcOut
	CompositeDestOut
	CompositeSrcAtop
	CompositeDestAtop
	CompositeXor
	CompositePlus
	CompositeScreen
	CompositeOverlay
	CompositeDarken
	CompositeLighten
	CompositeColorDodge
	CompositeColorBurn
	CompositeHardLight
	CompositeSoftLight
	CompositeDifference
	CompositeExclusion
	CompositeMultiply
	CompositeHue
	CompositeSaturation
	CompositeColor
	CompositeLuminosity
)

// A Painter draws a coloured glyph. What is painted is limited by all clips that
// are open.
type Painter interface {
	// PushClip limits what follows to the shape of a glyph under m.
	PushClip(g GID, m Affine)
	// PushClipBox limits what follows to a rectangle under m.
	PushClipBox(r Rect, m Affine)
	PopClip()
	// Fill paints everything inside of the clips.
	Fill(c PaintColor)
	// FillGradient paints everything inside of the clips. g is only valid during
	// the call.
	FillGradient(g *Gradient, m Affine)
	// PushGroup begins a layer, and PopGroup puts it on what is below it.
	PushGroup()
	PopGroup(mode Composite)
}

const (
	maxPaints     = 1 << 14
	maxPaintDepth = 64
	maxStops      = 256
)

// HasPaint reports whether a glyph is drawn in colours.
func (f *Font) HasPaint(g GID) bool {
	if f.color.paint(g) != nil {
		return true
	}
	_, n := f.color.flat(g)
	return n > 0
}

// flat returns the layers of version 0.
func (c *color) flat(g GID) (first, n int) {
	d := c.colr
	list := d.At32(4)
	lo, hi := 0, min(d.U16(2), len(list)/6)
	for lo < hi {
		m := (lo + hi) / 2
		switch x := list.U16(6 * m); {
		case x < int(g):
			lo = m + 1
		case x > int(g):
			hi = m
		default:
			return list.U16(6*m + 2), list.U16(6*m + 4)
		}
	}
	return 0, 0
}

// paint returns the paint table of version 1.
func (c *color) paint(g GID) be.Data {
	d := c.bases
	lo, hi := 0, min(int(d.U32(0)), max(len(d)-4, 0)/6)
	for lo < hi {
		m := (lo + hi) / 2
		switch x := d.U16(4 + 6*m); {
		case x < int(g):
			lo = m + 1
		case x > int(g):
			hi = m
		default:
			return d.At32(6 + 6*m)
		}
	}
	return nil
}

// Paint draws a glyph in the colours of a palette. It returns false if the glyph
// has none.
func (f *Font) Paint(g GID, palette int, p Painter) bool {
	w := painter{f: f, p: p, palette: palette}
	if len(f.coords) > 0 {
		w.scalars = f.color.store.scalars(f.coords)
	}
	one := Affine{XX: 1, YY: 1}
	if d := f.color.paint(g); d != nil {
		box, ok := w.clip(g)
		if ok {
			p.PushClipBox(box, one)
		}
		w.stack = append(w.stack, g)
		w.paint(d, one, 0)
		if ok {
			p.PopClip()
		}
		return true
	}
	first, n := f.color.flat(g)
	list := f.color.colr.At32(8)
	for i := range min(n, maxPaints) {
		r := list.Slice(4*(first+i), 4)
		if r == nil {
			break
		}
		p.PushClip(GID(r.U16(0)), one)
		p.Fill(w.color(r.U16(2), 1))
		p.PopClip()
	}
	return n > 0
}

type painter struct {
	f       *Font
	p       Painter
	palette int
	count   int
	stack   []GID
	scalars []float32
	grad    Gradient
}

func (w *painter) color(i int, alpha float32) PaintColor {
	alpha = min(max(alpha, 0), 1)
	c, ok := w.f.PaletteColor(w.palette, i)
	if !ok {
		c = Color{A: 255}
	}
	c.A = uint8(float32(float32(c.A)*alpha) + 0.5)
	return PaintColor{Color: c, Text: !ok, Alpha: alpha}
}

// delta returns what the position of the font adds to value i of a table whose
// variations begin at base.
func (w *painter) delta(base uint32, i int) float32 {
	if len(w.scalars) == 0 || base == 0xFFFFFFFF {
		return 0
	}
	outer, inner := MapDelta(w.f.color.varIndex, int(base)+i)
	return w.f.color.store.delta(outer, inner, w.scalars)
}

func (w *painter) clip(g GID) (Rect, bool) {
	d := w.f.color.clips
	lo, hi := 0, min(int(d.U32(1)), max(len(d)-5, 0)/7)
	for lo < hi {
		m := (lo + hi) / 2
		r := 5 + 7*m
		switch {
		case int(g) < d.U16(r):
			hi = m
		case int(g) > d.U16(r+2):
			lo = m + 1
		default:
			b := d.At24(r + 4)
			var v [4]float32
			for i := range v {
				v[i] = float32(b.I16(1 + 2*i))
				if b.U8(0) == 2 {
					v[i] += w.delta(b.U32(9), i)
				}
			}
			return Rect{v[0], v[1], v[2], v[3]}, b != nil
		}
	}
	return Rect{}, false
}

func (w *painter) paint(d be.Data, m Affine, depth int) {
	if w.count++; d == nil || depth > maxPaintDepth || w.count > maxPaints {
		return
	}
	kind := d.U8(0)
	// The variable form of a table is the next one, with the index at its end.
	base := uint32(0xFFFFFFFF)
	i16 := func(at, i int) float32 { return float32(d.I16(at)) + w.delta(base, i) }
	f2 := func(at, i int) float32 { return (float32(d.I16(at)) + w.delta(base, i)) / (1 << 14) }
	u16 := func(at, i int) float32 { return float32(d.U16(at)) + w.delta(base, i) }
	move := func(x, y float32) Affine { return Affine{XX: 1, YY: 1, DX: x, DY: y} }
	around := func(x, y float32, t Affine) Affine { return move(x, y).Mul(t).Mul(move(-x, -y)) }
	child := func(t Affine) { w.paint(d.At24(1), m.Mul(t), depth+1) }
	varAt := func(at int) {
		if kind&1 != 0 {
			base = d.U32(at)
		}
	}
	switch kind {
	case 1:
		first := int(d.U32(2))
		for i := range d.U8(1) {
			if w.count > maxPaints {
				break
			}
			if n := first + i; n < int(w.f.color.layers.U32(0)) {
				w.paint(w.f.color.layers.At32(4+4*n), m, depth+1)
			}
		}
	case 2, 3:
		varAt(5)
		w.p.Fill(w.color(d.U16(1), f2(3, 0)))
	case 4, 5:
		varAt(16)
		x0, y0, x1, y1, x2, y2 := i16(4, 0), i16(6, 1), i16(8, 2), i16(10, 3), i16(12, 4), i16(14, 5)
		// The colours run across the line from P0 to P2.
		px, py := y2-y0, -(x2 - x0)
		if n := float32(px*px) + float32(py*py); n > 0 {
			t := (float32((x1-x0)*px) + float32((y1-y0)*py)) / n
			x1, y1 = x0+float32(t*px), y0+float32(t*py)
		}
		w.gradient(Gradient{Kind: Linear, P0: Point{x0, y0}, P1: Point{x1, y1}}, d.At24(1), kind&1 != 0, m)
	case 6, 7:
		varAt(16)
		w.gradient(Gradient{Kind: Radial, P0: Point{i16(4, 0), i16(6, 1)}, R0: u16(8, 2), P1: Point{i16(10, 3), i16(12, 4)}, R1: u16(14, 5)}, d.At24(1), kind&1 != 0, m)
	case 8, 9:
		varAt(12)
		w.gradient(Gradient{Kind: Sweep, P0: Point{i16(4, 0), i16(6, 1)}, Start: (f2(8, 2) + 1) * 180, End: (f2(10, 3) + 1) * 180}, d.At24(1), kind&1 != 0, m)
	case 10:
		w.p.PushClip(GID(d.U16(4)), m)
		child(Affine{XX: 1, YY: 1})
		w.p.PopClip()
	case 11:
		g := GID(d.U16(1))
		for _, s := range w.stack {
			if s == g {
				return
			}
		}
		if c := w.f.color.paint(g); c != nil {
			box, ok := w.clip(g)
			if ok {
				w.p.PushClipBox(box, m)
			}
			w.stack = append(w.stack, g)
			w.paint(c, m, depth+1)
			w.stack = w.stack[:len(w.stack)-1]
			if ok {
				w.p.PopClip()
			}
		}
	case 12, 13:
		t := d.At24(4)
		if kind == 13 {
			base = t.U32(24)
		}
		v := func(i int) float32 { return (float32(t.I32(4*i)) + w.delta(base, i)) / 65536 }
		child(Affine{v(0), v(1), v(2), v(3), v(4), v(5)})
	case 14, 15:
		varAt(8)
		child(move(i16(4, 0), i16(6, 1)))
	case 16, 17:
		varAt(8)
		child(Affine{XX: f2(4, 0), YY: f2(6, 1)})
	case 18, 19:
		varAt(12)
		child(around(i16(8, 2), i16(10, 3), Affine{XX: f2(4, 0), YY: f2(6, 1)}))
	case 20, 21:
		varAt(6)
		child(Affine{XX: f2(4, 0), YY: f2(4, 0)})
	case 22, 23:
		varAt(10)
		child(around(i16(6, 1), i16(8, 2), Affine{XX: f2(4, 0), YY: f2(4, 0)}))
	case 24, 25:
		varAt(6)
		child(rotate(f2(4, 0)))
	case 26, 27:
		varAt(10)
		child(around(i16(6, 1), i16(8, 2), rotate(f2(4, 0))))
	case 28, 29:
		varAt(8)
		child(skew(f2(4, 0), f2(6, 1)))
	case 30, 31:
		varAt(12)
		child(around(i16(8, 2), i16(10, 3), skew(f2(4, 0), f2(6, 1))))
	case 32:
		w.p.PushGroup()
		w.paint(d.At24(5), m, depth+1)
		w.p.PushGroup()
		w.paint(d.At24(1), m, depth+1)
		w.p.PopGroup(Composite(d.U8(4)))
		w.p.PopGroup(CompositeSrcOver)
	}
}

// rotate returns a rotation by a, where 1 is half a turn.
func rotate(a float32) Affine {
	s, c := math.Sincos(float64(a) * math.Pi)
	return Affine{float32(c), float32(s), float32(-s), float32(c), 0, 0}
}

func skew(x, y float32) Affine {
	return Affine{1, float32(math.Tan(float64(y) * math.Pi)), float32(-math.Tan(float64(x) * math.Pi)), 1, 0, 0}
}

func (w *painter) gradient(g Gradient, line be.Data, variable bool, m Affine) {
	size := 6
	if variable {
		size = 10
	}
	g.Extend = Extend(min(line.U8(0), 2))
	g.Stops = w.grad.Stops[:0]
	for i := range min(line.Count(1, 3, size), maxStops) {
		s := line[3+size*i:]
		base := uint32(0xFFFFFFFF)
		if variable {
			base = s.U32(6)
		}
		g.Stops = append(g.Stops, Stop{
			At:    (float32(s.I16(0)) + w.delta(base, 0)) / (1 << 14),
			Color: w.color(s.U16(2), (float32(s.I16(4))+w.delta(base, 1))/(1<<14)),
		})
	}
	// They are not always in order.
	for i := 1; i < len(g.Stops); i++ {
		for j := i; j > 0 && g.Stops[j].At < g.Stops[j-1].At; j-- {
			g.Stops[j], g.Stops[j-1] = g.Stops[j-1], g.Stops[j]
		}
	}
	w.grad = g
	if len(g.Stops) > 0 {
		w.p.FillGradient(&w.grad, m)
	}
}
