// Package ximage connects forma with golang.org/x/image: a Face is a font.Face for what
// draws text through that interface, and a Drawer puts a layout on any draw.Image.
//
// A font.Face draws one character at a time. That is enough for Latin, but joins no
// Arabic letters and moves no marks; only a layout does. So a Face is for libraries
// that ask for one, and Drawer for one's own drawing. Neither keeps glyphs that it has
// drawn, and both draw glyphs in colour as shapes or not at all. Package forma/raster does
// better.
package ximage

import (
	"image"
	"image/draw"
	"math"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/shaping"
	xfont "golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// A Face is a font.Face with the characters of one or more fonts. It must not be used by
// several goroutines at once.
type Face struct {
	size  float32
	fonts []*font.Font
	pen   pen

	engine forma.Engine
	layout forma.Layout
	style  forma.Style
	kerns  map[[2]rune]fixed.Int26_6
}

var _ xfont.Face = (*Face)(nil)

// NewFace returns a face with an em of size pixels. A size in points is size*DPI/72. The
// fallbacks are asked in order for characters that the font lacks; metrics are those of the
// font.
func NewFace(f *font.Font, size float32, fallback ...*font.Font) *Face {
	return &Face{size: size, fonts: append([]*font.Font{f}, fallback...), style: forma.Style{
		Font: f, Fallback: fallback, Size: size,
		Features: []shaping.Feature{{Tag: shaping.MakeTag("liga")}, {Tag: shaping.MakeTag("clig")}},
	}}
}

// Close does nothing.
func (f *Face) Close() error { return nil }

func (f *Face) find(r rune) (*font.Font, font.GID) {
	for _, x := range f.fonts {
		if g := x.Glyph(r); g != 0 {
			return x, g
		}
	}
	return f.fonts[0], 0
}

func toFixed(v float32) fixed.Int26_6 { return fixed.Int26_6(math.Floor(float64(v)*64 + 0.5)) }

func (f *Face) advance(x *font.Font, g font.GID) fixed.Int26_6 {
	return toFixed(float32(x.Advance(g)) * f.size / float32(x.UnitsPerEm()))
}

// Glyph returns the mask of a character with its origin at dot. The mask is
// overwritten by the next call. If no font has the character, it is the sign for that, and ok is
// false.
func (f *Face) Glyph(dot fixed.Point26_6, r rune) (dr image.Rectangle, mask image.Image, maskp image.Point, advance fixed.Int26_6, ok bool) {
	x, g := f.find(r)
	s := f.size / float32(x.UnitsPerEm())
	m := matrix{s, 0, 0, -s, float32(dot.X) / 64, float32(dot.Y) / 64}
	dr = f.pen.draw(x, g, 0, m, image.Rect(-1<<20, -1<<20, 1<<20, 1<<20))
	return dr, &f.pen.mask, image.Point{}, f.advance(x, g), g != 0
}

// GlyphBounds returns the rectangle around a character with its origin at 0, 0.
func (f *Face) GlyphBounds(r rune) (bounds fixed.Rectangle26_6, advance fixed.Int26_6, ok bool) {
	x, g := f.find(r)
	s := f.size / float32(x.UnitsPerEm())
	if e, some := x.Extents(&f.pen.outline, g); some {
		bounds.Min = fixed.Point26_6{X: toFixed(float32(e.X0) * s), Y: toFixed(-float32(e.Y1) * s)}
		bounds.Max = fixed.Point26_6{X: toFixed(float32(e.X1) * s), Y: toFixed(-float32(e.Y0) * s)}
	}
	return bounds, f.advance(x, g), g != 0
}

// GlyphAdvance returns how far the next character is.
func (f *Face) GlyphAdvance(r rune) (advance fixed.Int26_6, ok bool) {
	x, g := f.find(r)
	return f.advance(x, g), g != 0
}

// Kern returns by how much two characters are moved together or apart.
func (f *Face) Kern(r0, r1 rune) fixed.Int26_6 {
	x0, g0 := f.find(r0)
	x1, g1 := f.find(r1)
	if x0 != x1 || r0 < ' ' || r1 < ' ' {
		return 0
	}
	key := [2]rune{r0, r1}
	k, ok := f.kerns[key]
	if !ok {
		f.engine.Into(&f.layout, string(r0)+string(r1), f.style, nil, forma.Paragraph{Direction: forma.LTR})
		sum := float32(0)
		for _, run := range f.layout.Runs() {
			sum += run.Width
		}
		scale := f.size / float32(x0.UnitsPerEm())
		k = toFixed(sum - float32(x0.Advance(g0)+x1.Advance(g1))*scale)
		if f.kerns == nil || len(f.kerns) >= 4096 {
			f.kerns = map[[2]rune]fixed.Int26_6{}
		}
		f.kerns[key] = k
	}
	return k
}

// Metrics returns the measures of the first font.
func (f *Face) Metrics() xfont.Metrics {
	x := f.fonts[0]
	m := x.Metrics()
	s := f.size / float32(x.UnitsPerEm())
	return xfont.Metrics{
		Height: toFixed((m.Ascent - m.Descent + m.LineGap) * s), Ascent: toFixed(m.Ascent * s), Descent: toFixed(-m.Descent * s),
		XHeight: toFixed(m.XHeight * s), CapHeight: toFixed(m.CapHeight * s), CaretSlope: image.Pt(0, 1),
	}
}

// A Drawer draws layouts. The zero value is ready to use. It must not be used by several
// goroutines at once.
type Drawer struct{ pen pen }

// Draw draws a layout with its upper left corner at x, y. The text of span i has the colour or
// picture spans[i], and all other text src.
func (d *Drawer) Draw(dst draw.Image, l *forma.Layout, x, y float32, src image.Image, spans ...image.Image) {
	runs := l.Runs()
	for i := range runs {
		r := &runs[i]
		if r.Font == nil || !(r.Size > 0) {
			continue
		}
		c := src
		if r.Span >= 0 && r.Span < len(spans) && spans[r.Span] != nil {
			c = spans[r.Span]
		}
		s := r.Size / float32(r.Font.UnitsPerEm())
		wide := s * (1 - r.Squeeze)
		m := matrix{wide, 0, r.Slant * wide, -s, 0, 0}
		if l.Writing() != forma.Horizontal && !r.Upright {
			m = matrix{0, wide, s, r.Slant * wide, 0, 0} // turned to the right
		}
		for _, g := range r.Glyphs {
			px, py := l.ToPage(g.X, g.Y)
			m[4], m[5] = x+px, y+py
			if dr := d.pen.draw(r.Font, g.GID, r.Embolden, m, dst.Bounds()); !dr.Empty() {
				draw.DrawMask(dst, dr, c, dr.Min, &d.pen.mask, image.Point{}, draw.Over)
			}
		}
	}
}

// A matrix takes x, y to m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5].
type matrix [6]float32

type pen struct {
	outline font.Outline
	raster  vector.Rasterizer
	mask    image.Alpha
}

// draw makes the mask of a glyph and returns where on the picture it goes, within clip.
func (p *pen) draw(f *font.Font, g font.GID, bold float32, m matrix, clip image.Rectangle) image.Rectangle {
	p.mask.Pix, p.mask.Stride, p.mask.Rect = p.mask.Pix[:0], 0, image.Rectangle{}
	if !f.Outline(&p.outline, g) || len(p.outline.Points) == 0 {
		return image.Rectangle{}
	}
	if bold != 0 {
		p.outline.Embolden(bold * float32(f.UnitsPerEm()))
	}
	pts := p.outline.Points
	inf := float32(math.Inf(1))
	x0, y0, x1, y1 := inf, inf, -inf, -inf
	for i, q := range pts {
		x, y := float32(m[0]*q.X)+float32(m[2]*q.Y)+m[4], float32(m[1]*q.X)+float32(m[3]*q.Y)+m[5]
		pts[i].X, pts[i].Y = x, y
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	if !(x0 > -1<<20 && y0 > -1<<20 && x1 < 1<<20 && y1 < 1<<20) {
		return image.Rectangle{}
	}
	floor := func(v float32) int { return int(math.Floor(float64(v))) }
	dr := image.Rect(floor(x0), floor(y0), floor(x1)+1, floor(y1)+1)
	in := dr.Intersect(clip)
	if in.Empty() {
		return image.Rectangle{}
	}
	if in != dr && dr.Dx()*dr.Dy() > 1<<16 {
		dr = in // the rasterizer clips
	}
	w, h := dr.Dx(), dr.Dy()
	if w*h > 1<<28 {
		return image.Rectangle{} // more than any picture
	}
	if n := w * h; cap(p.mask.Pix) < n {
		p.mask.Pix = make([]uint8, n)
	} else {
		p.mask.Pix = p.mask.Pix[:n]
	}
	p.mask.Stride, p.mask.Rect = w, image.Rect(0, 0, w, h)
	r := &p.raster
	r.Reset(w, h)
	r.DrawOp = draw.Src
	dx, dy := float32(dr.Min.X), float32(dr.Min.Y)
	for i := range pts {
		pts[i].X -= dx
		pts[i].Y -= dy
	}
	// The rasterizer divides curves into fewer lines than small text needs, so they are
	// divided here.
	var at font.Point
	for _, op := range p.outline.Ops {
		switch op {
		case font.MoveTo:
			r.MoveTo(pts[0].X, pts[0].Y)
			at, pts = pts[0], pts[1:]
		case font.LineTo:
			r.LineTo(pts[0].X, pts[0].Y)
			at, pts = pts[0], pts[1:]
		case font.QuadTo:
			a, b, c := at, pts[0], pts[1]
			n := parts(12.5 * bend(a, b, c))
			for i := 1; i < n; i++ {
				t := float32(i) / float32(n)
				u := 1 - t
				r.LineTo(float32(u*u*a.X)+float32(2*u*t*b.X)+float32(t*t*c.X), float32(u*u*a.Y)+float32(2*u*t*b.Y)+float32(t*t*c.Y))
			}
			r.LineTo(c.X, c.Y)
			at, pts = c, pts[2:]
		case font.CubicTo:
			a, b, c, d := at, pts[0], pts[1], pts[2]
			n := parts(37.5 * max(bend(a, b, c), bend(b, c, d)))
			for i := 1; i < n; i++ {
				t := float32(i) / float32(n)
				u := 1 - t
				k0, k1, k2, k3 := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
				r.LineTo(float32(k0*a.X)+float32(k1*b.X)+float32(k2*c.X)+float32(k3*d.X), float32(k0*a.Y)+float32(k1*b.Y)+float32(k2*c.Y)+float32(k3*d.Y))
			}
			r.LineTo(d.X, d.Y)
			at, pts = d, pts[3:]
		case font.Close:
			r.ClosePath()
		}
	}
	r.Draw(&p.mask, p.mask.Rect, image.Opaque, image.Point{})
	return dr
}

// bend returns how far three points are from being evenly spaced on a line.
func bend(a, b, c font.Point) float64 {
	return math.Hypot(float64(a.X-2*b.X+c.X), float64(a.Y-2*b.Y+c.Y))
}

// parts returns into how many lines to divide a curve, so that none is further from it than a
// fiftieth of a pixel.
func parts(v float64) int { return min(int(math.Sqrt(v))+1, 256) }
