package raster

import (
	"image"
	"image/color"
	"math"
	"slices"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/stilus"
)

var black = color.RGBA{A: 255}

// maxLayers limits the layers of a glyph.
const maxLayers = 64

// painter draws the parts of a coloured glyph on a canvas.
type painter struct {
	r      *Renderer
	f      *font.Font
	base   stilus.Matrix // units of the font to pixels
	text   color.RGBA
	layers []layer
	made   int

	// A clip to a glyph that nothing was drawn in yet. Mostly it is filled at
	// once, which costs less than a clip.
	waiting bool
	glyph   font.GID
	m       stilus.Matrix
}

type layer struct {
	c     *stilus.Canvas
	img   *image.RGBA // nil for the lowest
	clips []bool      // whether the canvas has them
}

func (p *painter) begin(r *Renderer, c *stilus.Canvas, f *font.Font, m stilus.Matrix, text color.RGBA) {
	*p = painter{r: r, f: f, base: m, text: text, layers: append(p.layers[:0], layer{c: c})}
}

func (p *painter) end() {
	for l := p.top(); len(l.clips) > 0; {
		p.PopClip()
	}
	clear(p.layers)
	p.r, p.f = nil, nil
}

func (p *painter) top() *layer { return &p.layers[len(p.layers)-1] }

func (p *painter) matrix(m font.Affine) stilus.Matrix {
	return stilus.Matrix{float64(m.XX), float64(m.YX), float64(m.XY), float64(m.YY), float64(m.DX), float64(m.DY)}.Mul(p.base)
}

// path returns the shape of a glyph for an em of 1, which place goes with.
func (p *painter) path(g font.GID) *stilus.Path {
	if path := p.r.path(p.f, shape{p.f.ID(), g, 0, 0}); path != nil {
		return path
	}
	return new(stilus.Path)
}

func (p *painter) place(m font.Affine) stilus.Matrix {
	em := float64(p.f.UnitsPerEm())
	return stilus.Scale(em, em).Mul(p.matrix(m))
}

// settle makes the waiting clip a real one.
func (p *painter) settle() {
	if p.waiting {
		p.waiting = false
		p.top().c.ClipPath(p.path(p.glyph), p.m, stilus.NonZero)
	}
}

func (p *painter) PushClip(g font.GID, m font.Affine) {
	p.settle()
	p.waiting, p.glyph, p.m = true, g, p.place(m)
	l := p.top()
	l.clips = append(l.clips, true)
}

func (p *painter) PushClipBox(b font.Rect, m font.Affine) {
	p.settle()
	l := p.top()
	l.c.ClipRect(stilus.Rect{X0: float64(b.X0), Y0: float64(b.Y0), X1: float64(b.X1), Y1: float64(b.Y1)}, p.matrix(m))
	l.clips = append(l.clips, true)
}

func (p *painter) PopClip() {
	l := p.top()
	if len(l.clips) == 0 {
		return
	}
	l.clips = l.clips[:len(l.clips)-1]
	if p.waiting {
		p.waiting = false
		return
	}
	l.c.PopClip()
}

func (p *painter) fill(paint *stilus.Paint) {
	c := p.top().c
	if p.waiting {
		c.Fill(p.path(p.glyph), p.m, stilus.NonZero, paint)
		return
	}
	if b := c.Clip(); !b.Empty() {
		c.Fill(p.r.rect(b), stilus.Identity, stilus.NonZero, paint)
	}
}

// ink is a colour, from 0 to 1.
type ink [4]float64

// mul multiplies the colour by its alpha.
func (c ink) mul() ink { return ink{c[0] * c[3], c[1] * c[3], c[2] * c[3], c[3]} }

func (c ink) rgba() color.RGBA {
	b := func(v float64) uint8 { return uint8(min(max(v, 0), 1)*255 + 0.5) }
	return color.RGBA{b(c[0]), b(c[1]), b(c[2]), b(c[3])}
}

func (p *painter) ink(c font.PaintColor) ink {
	v := func(x uint8) float64 { return float64(x) / 255 }
	if c.Text {
		return ink{v(p.text.R), v(p.text.G), v(p.text.B), float64(min(max(c.Alpha, 0), 1))}
	}
	return ink{v(c.R), v(c.G), v(c.B), v(c.A)}
}

func (p *painter) Fill(c font.PaintColor) {
	p.fill(&stilus.Paint{Color: p.ink(c).mul().rgba()})
}

func (p *painter) FillGradient(g *font.Gradient, m font.Affine) {
	inv, ok := p.matrix(m).Invert()
	if !ok {
		return
	}
	s := &gradient{inv: inv, extend: g.Extend}
	for _, x := range g.Stops {
		s.stops = append(s.stops, stop{float64(x.At), p.ink(x.Color)})
	}
	if s.set(g) {
		p.fill(&stilus.Paint{Shader: s})
	}
}

func (p *painter) PushGroup() {
	p.settle()
	p.made++
	b := p.top().c.Clip()
	if p.made > maxLayers {
		b = image.Rectangle{Min: b.Min, Max: b.Min}
	}
	img := image.NewRGBA(b)
	p.layers = append(p.layers, layer{c: stilus.NewCanvas(img), img: img})
}

func (p *painter) PopGroup(mode font.Composite) {
	for l := p.top(); len(l.clips) > 0; {
		p.PopClip()
	}
	n := len(p.layers) - 1
	if n < 1 {
		return
	}
	src := p.layers[n].img
	p.layers = p.layers[:n]
	if src.Rect.Empty() {
		return
	}
	if dst := p.layers[n-1].img; mode != font.CompositeSrcOver && dst != nil {
		composite(dst, src, mode)
		return
	}
	p.fill(&stilus.Paint{Shader: &stilus.LayerShader{Src: src, Alpha: 255}})
}

// gradient is a shader for the three kinds of gradients.
type gradient struct {
	inv    stilus.Matrix // pixels to units of the font
	extend font.Extend
	stops  []stop
	kind   font.GradientKind

	x0, y0, r0, dx, dy, dr float64 // of a radial one
	a, b, c                float64 // of a linear one: t = ax + by + c
	start, end             float64 // of a sweep, in turns
}

type stop struct {
	at  float64
	ink ink
}

// set returns false if the gradient paints nothing.
func (g *gradient) set(s *font.Gradient) bool {
	slices.SortStableFunc(g.stops, func(a, b stop) int {
		switch {
		case a.at < b.at:
			return -1
		case a.at > b.at:
			return 1
		}
		return 0
	})
	n := len(g.stops)
	// Nothing can be repeated if all stops are in the same place.
	if n == 0 || g.extend != font.Pad && !(g.stops[0].at < g.stops[n-1].at) {
		return false
	}
	g.kind = s.Kind
	g.x0, g.y0 = float64(s.P0.X), float64(s.P0.Y)
	g.dx, g.dy = float64(s.P1.X)-g.x0, float64(s.P1.Y)-g.y0
	switch s.Kind {
	case font.Linear:
		d := g.dx*g.dx + g.dy*g.dy
		if !(d > 0) {
			return false
		}
		g.a, g.b = g.dx/d, g.dy/d
		g.c = -g.x0*g.a - g.y0*g.b
	case font.Radial:
		g.r0 = float64(s.R0)
		g.dr = float64(s.R1) - g.r0
		return g.dx != 0 || g.dy != 0 || g.dr != 0
	case font.Sweep:
		g.start, g.end = float64(s.Start)/360, float64(s.End)/360
		return g.start != g.end || g.extend == font.Pad
	}
	return true
}

// at returns the place of a point in the gradient.
func (g *gradient) at(x, y float64) (float64, bool) {
	switch g.kind {
	case font.Linear:
		return g.a*x + g.b*y + g.c, true
	case font.Radial:
		// The largest t whose circle, with a radius of at least 0, meets x, y.
		x, y = x-g.x0, y-g.y0
		a := g.dx*g.dx + g.dy*g.dy - g.dr*g.dr
		b, c := x*g.dx+y*g.dy+g.r0*g.dr, x*x+y*y-g.r0*g.r0
		if a == 0 {
			t := c / (2 * b)
			return t, b != 0 && g.r0+t*g.dr >= 0
		}
		d := b*b - a*c
		if d < 0 {
			return 0, false
		}
		d = math.Sqrt(d)
		t, other := (b+d)/a, (b-d)/a
		if t < other {
			t, other = other, t
		}
		if g.r0+t*g.dr >= 0 {
			return t, true
		}
		return other, g.r0+other*g.dr >= 0
	}
	turn := math.Atan2(y-g.y0, x-g.x0) / (2 * math.Pi)
	if turn < 0 {
		turn++
	}
	if g.start == g.end {
		return math.Copysign(math.Inf(1), turn-g.start), true
	}
	return (turn - g.start) / (g.end - g.start), true
}

// color returns the straight colour at a place. Mixing straight colours is what
// the browsers do.
func (g *gradient) color(t float64) ink {
	lo, hi := g.stops[0].at, g.stops[len(g.stops)-1].at
	if g.extend != font.Pad {
		turn := (t - lo) / (hi - lo)
		n := math.Floor(turn)
		turn -= n
		if g.extend == font.Reflect && math.Mod(n, 2) != 0 {
			turn = 1 - turn
		}
		t = lo + turn*(hi-lo)
	}
	i := 0
	for i < len(g.stops) && g.stops[i].at <= t {
		i++
	}
	if i == 0 {
		return g.stops[0].ink
	}
	if i == len(g.stops) {
		return g.stops[i-1].ink
	}
	a, b := g.stops[i-1], g.stops[i]
	f := (t - a.at) / (b.at - a.at)
	for c := range a.ink {
		a.ink[c] += (b.ink[c] - a.ink[c]) * f
	}
	return a.ink
}

func (g *gradient) ShadeSpan(y, x int, dst []uint32) {
	for i := range dst {
		dst[i] = 0
		if t, ok := g.at(g.inv.Apply(float64(x+i)+0.5, float64(y)+0.5)); ok && !math.IsNaN(t) {
			dst[i] = stilus.PackRGBA(g.color(t).mul().rgba())
		}
	}
}

var blends = [...]stilus.BlendMode{
	stilus.BlendScreen, stilus.BlendOverlay, stilus.BlendDarken, stilus.BlendLighten, stilus.BlendColorDodge, stilus.BlendColorBurn,
	stilus.BlendHardLight, stilus.BlendSoftLight, stilus.BlendDifference, stilus.BlendExclusion, stilus.BlendMultiply, stilus.BlendHue,
	stilus.BlendSaturation, stilus.BlendColor, stilus.BlendLuminosity,
}

// composite puts src on dst. Where src is not, it is transparent.
func composite(dst, src *image.RGBA, mode font.Composite) {
	blend, blended := stilus.BlendNormal, false
	if i := int(mode) - int(font.CompositeScreen); i >= 0 && i < len(blends) {
		blend, blended = blends[i], true
	}
	for y := dst.Rect.Min.Y; y < dst.Rect.Max.Y; y++ {
		for x := dst.Rect.Min.X; x < dst.Rect.Max.X; x++ {
			sc, dc := src.RGBAAt(x, y), dst.RGBAAt(x, y)
			s := ink{float64(sc.R) / 255, float64(sc.G) / 255, float64(sc.B) / 255, float64(sc.A) / 255}
			d := ink{float64(dc.R) / 255, float64(dc.G) / 255, float64(dc.B) / 255, float64(dc.A) / 255}
			fs, fd := shares(mode, s[3], d[3])
			var out ink
			for c := range out {
				out[c] = s[c]*fs + d[c]*fd
			}
			if blended && s[3] > 0 && d[3] > 0 {
				var cs, cd [3]float64
				for c := range cs {
					cs[c], cd[c] = s[c]/s[3], d[c]/d[3]
				}
				for c, b := range stilus.Blend(blend, cd, cs) {
					out[c] = s[c]*(1-d[3]) + d[c]*(1-s[3]) + s[3]*d[3]*b
				}
			}
			dst.SetRGBA(x, y, out.rgba())
		}
	}
}

// shares returns how much of the source and of what is below it remains.
func shares(mode font.Composite, s, d float64) (float64, float64) {
	switch mode {
	case font.CompositeClear:
		return 0, 0
	case font.CompositeSrc:
		return 1, 0
	case font.CompositeDest:
		return 0, 1
	case font.CompositeDestOver:
		return 1 - d, 1
	case font.CompositeSrcIn:
		return d, 0
	case font.CompositeDestIn:
		return 0, s
	case font.CompositeSrcOut:
		return 1 - d, 0
	case font.CompositeDestOut:
		return 0, 1 - s
	case font.CompositeSrcAtop:
		return d, 1 - s
	case font.CompositeDestAtop:
		return 1 - d, s
	case font.CompositeXor:
		return 1 - d, 1 - s
	case font.CompositePlus:
		return 1, 1
	}
	return 1, 1 - s
}
