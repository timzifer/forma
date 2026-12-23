package raster

import (
	"cmp"
	"math"
	"slices"
	"unicode"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/stilus"
)

// maxFit is the size in pixels up to which glyphs are fitted.
const maxFit = 40

// A zone is a height at which many letters of a font end: flat ones like x, and round ones
// like o a bit further out.
type zone struct{ flat, round float32 }

// zones are those of a font, in ems.
type zones struct {
	at     []zone
	x      float32           // the x-height of round letters
	fits   map[font.GID]bool // of the characters
	others bool              // what comes from no character is fitted too
}

// A control is a height in ems and where it goes in pixels.
type control struct{ from, to float32 }

// fits returns the pixels per em to fit a glyph to, or zero, and the matrix with the baseline
// on a whole pixel.
func (r *Renderer) fits(f *font.Font, g font.GID, size float32, m stilus.Matrix) (float32, stilus.Matrix) {
	em := float64(size) * m[3]
	if m[1] != 0 || m[2] != 0 || !(m[0] > 0) || !(em >= 5 && em <= maxFit) {
		return 0, m
	}
	z := r.zones[f.ID()]
	if z == nil {
		if r.zones == nil || len(r.zones) >= 256 {
			r.zones = map[uint64]*zones{}
		}
		z = r.measure(f)
		r.zones[f.ID()] = z
	}
	if fits, ok := z.fits[g]; len(z.at) == 0 || ok && !fits || !ok && !z.others {
		return 0, m
	}
	m[5] = math.Floor(m[5] + 0.5)
	return float32(em), m
}

// measure finds the zones of a font.
func (r *Renderer) measure(f *font.Font) *zones {
	z := &zones{}
	scale := 1 / float32(f.UnitsPerEm())
	ends := func(c rune) (lo, hi float32, ok bool) {
		g := f.Glyph(c)
		b, ok := f.Extents(&r.outline, g)
		return float32(b.Y0) * scale, float32(b.Y1) * scale, ok && g != 0
	}
	add := func(flat, round rune, top bool) {
		a0, a1, ok := ends(flat)
		b0, b1, ok2 := ends(round)
		if !top {
			a1, b1 = a0, b0
		}
		if !ok || !ok2 || max(a1-b1, b1-a1) > 0.05 {
			b1 = a1
		}
		if ok {
			z.at = append(z.at, zone{a1, b1})
		}
	}
	_, x, ok := ends('x')
	if !ok || !(x > 0.1) {
		return z
	}
	add('x', 'o', false)
	add('x', 'o', true)
	z.x = z.at[1].round
	add('H', 'O', true)
	add('l', 'f', true)
	add('p', 'g', false)
	z.fits, z.others = map[font.GID]bool{}, true
	for c := range f.Characters() {
		ours := unicode.In(c, unicode.Latin, unicode.Greek, unicode.Cyrillic)
		if other := !ours && unicode.IsLetter(c) && !unicode.Is(unicode.Common, c); other {
			z.others = false
			z.fits[f.Glyph(c)] = false
		} else if g := f.Glyph(c); ours || c < 0x250 {
			z.fits[g] = true
		} else if _, ok := z.fits[g]; !ok {
			z.fits[g] = false
		}
	}
	return z
}

// fit moves the points of the outline up or down, so that the edges in the zones of the font
// are on whole pixels with an em of so many. What is between them is stretched.
func (r *Renderer) fit(f *font.Font, em float32) {
	z := r.zones[f.ID()]
	if z == nil {
		return
	}
	o := &r.outline
	units := float32(f.UnitsPerEm())
	// The x-height decides about the scale, and is rather made higher than lower.
	k := float32(math.Floor(float64(z.x*em)+0.625)) / (z.x * em)
	if !(k > 0.7) {
		k = 1
	}
	cs := r.controls[:0]
	const near = 0.004
	for _, a := range z.at {
		flat := round(a.flat * em * k)
		out := float32((a.round - a.flat) * em * k)
		switch d := max(out, -out); {
		case d < 0.5:
			out = 0
		case d < 0.75:
			out = float32(math.Copysign(0.5, float64(out)))
		default:
			out = round(out)
		}
		// Only for edges that the glyph has, so that a round one keeps its weight.
		for i := range o.Points {
			y := o.Points[i].Y / units
			if max(y-a.flat, a.flat-y) < near {
				cs = append(cs, control{y, flat})
			} else if max(y-a.round, a.round-y) < near {
				cs = append(cs, control{y, flat + out})
			}
		}
	}
	slices.SortFunc(cs, func(a, b control) int { return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(a.to, b.to)) })
	cs = slices.CompactFunc(cs, func(a, b control) bool { return a.from == b.from })
	r.controls = cs
	for i := 1; i < len(cs); i++ {
		cs[i].to = max(cs[i].to, cs[i-1].to)
	}
	for i := range o.Points {
		y := o.Points[i].Y / units
		v := y * em * k
		if n := len(cs); n > 0 {
			switch j := slices.IndexFunc(cs, func(c control) bool { return c.from >= y }); {
			case j == 0:
				v += cs[0].to - cs[0].from*em*k
			case j < 0:
				v += cs[n-1].to - cs[n-1].from*em*k
			default:
				a, b := cs[j-1], cs[j]
				v = a.to + (b.to-a.to)*(y-a.from)/(b.from-a.from)
			}
		}
		o.Points[i].Y = v / em * units
	}
}

func round(v float32) float32 { return float32(math.Floor(float64(v) + 0.5)) }
