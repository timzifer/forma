package forma

import (
	"unicode/utf8"

	"github.com/timzifer/forma/bidi"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/ucd"
	"github.com/timzifer/forma/shaping"
)

// A stance is how characters stand on a line.
type stance uint8

const (
	lying    stance = iota // along the line, as always in horizontal text
	upright                // one below the other
	combined               // side by side in the place of one character
)

// stand returns how a character stands on a vertical line, as in UAX #50.
func (e *Engine) stand(st *style, f *font.Font, r rune) stance {
	switch {
	case st.Combine:
		return combined
	case st.Orientation == Upright:
		return upright
	case st.Orientation == Sideways:
		return lying
	}
	switch p := ucd.Lookup(r); {
	case p.Flags&ucd.Upright != 0:
		return upright
	case p.Flags&ucd.Turns != 0 && f != nil && e.turned(f, r):
		return upright
	}
	return lying
}

// pose returns the stance of a character, and its level, which is even if all of the
// style is upright: that goes from top to bottom in any script.
func (e *Engine) pose(i int, f *font.Font, r rune, level bidi.Level) (stance, bidi.Level) {
	st := &e.l.styles[i]
	s := e.stand(st, f, r)
	if s != lying && st.Orientation == Upright {
		level = (level + 1) &^ 1
	}
	return s, level
}

type turn struct {
	font uint64
	r    rune
}

// turned reports whether a font has a glyph of its own for a character in vertical
// text, such as a bracket that opens downwards.
func (e *Engine) turned(f *font.Font, r rune) bool {
	k := turn{f.ID(), r}
	yes, ok := e.turns[k]
	if !ok {
		if e.turns == nil || len(e.turns) >= 1024 {
			e.turns = map[turn]bool{}
		}
		g := f.Glyph(r)
		yes = shaping.Substitute(f, g, "vert") != g
		e.turns[k] = yes
	}
	return yes
}

// advance returns how far the text goes on after a glyph.
func (it *item) advance(g *shaping.Glyph) int64 {
	if it.stance == upright {
		return -int64(g.YAdvance)
	}
	return int64(g.XAdvance)
}

var (
	alone  = [...]shaping.Tag{shaping.MakeTag("init"), shaping.MakeTag("medi"), shaping.MakeTag("fina"), shaping.MakeTag("rlig"), shaping.MakeTag("liga")}
	narrow = [...]shaping.Tag{shaping.MakeTag("hwid"), shaping.MakeTag("twid"), shaping.MakeTag("qwid")}
)

// combine shapes text for the place of one character, with narrow glyphs of the font
// if it is too wide and there are some.
func (e *Engine) combine(it *item, st *style, in *shaping.Input) []shaping.Glyph {
	first := e.cache.shape(e, in)
	if utf8.RuneCountInString(in.Text) < 2 || it.width(first) <= float64(st.Size) {
		return first
	}
	n := len(e.feats)
	for _, t := range narrow {
		e.feats = append(e.feats[:n], shaping.Feature{Tag: t, Value: 1})
		in.Features = e.feats
		if gs := e.cache.shape(e, in); it.width(gs) <= float64(st.Size) {
			return gs
		}
	}
	return first
}

func (it *item) width(gs []shaping.Glyph) float64 {
	sum := int64(0)
	for i := range gs {
		sum += it.advance(&gs[i])
	}
	return float64(sum) * it.scale
}

// place puts the glyphs of a cluster that do not lie on the line at x.
func (e *Engine) place(it *item, st *style, r *Run, c *cluster, x, baseline float64) {
	pc := &e.pieces[c.piece]
	gs := pc.glyphs[c.g0:c.g1]
	sum, scale := int64(0), it.scale
	for k := range gs {
		sum += it.advance(&gs[k])
	}
	if it.stance == combined {
		if w := float64(sum) * scale; w > float64(st.Size) {
			r.Squeeze = float32(1 - float64(st.Size)/w)
			scale = float64(float64(st.Size)/w) * scale
		}
		x += float64(st.Size)/2 + st.middle()
	} else if r.Level&1 != 0 {
		x += c.adv - float64(float64(sum)*scale) // added space comes after the character
	}
	if c.flags&isTrimmed != 0 {
		x -= e.front(c)
	}
	units := int64(0)
	for k := range gs {
		g := &gs[k]
		at := c.start
		if c.flags&isExtra == 0 {
			at = pc.start + g.Cluster
		}
		gl := Glyph{GID: g.GID, Cluster: at, Advance: float32(float64(it.advance(g)) * scale)}
		if it.stance == upright {
			gl.X = float32(x + float64(float64(units-int64(g.YOffset))*scale))
			gl.Y = float32(baseline - float64(float64(g.XOffset)*scale))
		} else {
			gl.X = float32(x - float64(float64(g.YOffset)*it.scale))
			gl.Y = float32(baseline + float64((float64(sum)/2-float64(units+int64(g.XOffset)))*scale))
		}
		e.l.glyphs = append(e.l.glyphs, gl)
		units += it.advance(g)
	}
}

// middle returns how far the middle of the text is above its baseline.
func (s *style) middle() float64 {
	f := s.Font
	if f == nil && len(s.Fallback) > 0 {
		f = s.Fallback[0]
	}
	if f == nil {
		return 0
	}
	m := f.Metrics()
	return float64(m.Ascent+m.Descent) / 2 * float64(s.Size) / float64(f.UnitsPerEm())
}

// height returns how far a style goes above and below the baseline of the line.
func (e *Engine) height(s *style, f *font.Font) (ascent, descent float32) {
	ascent, descent = s.height(f)
	if e.central {
		half := (ascent + descent) / 2
		return half + s.Shift, half - s.Shift
	}
	return ascent, descent
}

// stack puts the lines on top of each other, the first at the bottom, so that they go
// from left to right once they are turned.
func (l *Layout) stack() {
	for i := range l.lines {
		ln := &l.lines[i]
		d := l.height - ln.Top() - ln.Bottom()
		ln.Baseline += d
		for k := range ln.Runs {
			r := &ln.Runs[k]
			r.Baseline += d
			for g := range r.Glyphs {
				r.Glyphs[g].Y += d
			}
		}
	}
}

// Writing returns how the lines go over the page.
func (l *Layout) Writing() Writing { return l.writing }

// ToPage returns where a position in the layout is on the page. Vertical text is turned
// to the right by a quarter, and horizontal text stays as it is. On the page the
// layout begins at 0, 0 too, and a vertical one is Metrics.Height wide.
func (l *Layout) ToPage(x, y float32) (px, py float32) {
	if l.writing == Horizontal {
		return x, y
	}
	return l.height - y, x
}

// FromPage is the opposite of ToPage, such as for HitTest.
func (l *Layout) FromPage(px, py float32) (x, y float32) {
	if l.writing == Horizontal {
		return px, py
	}
	return py, l.height - px
}

// ToPage returns where a rectangle in a layout is on the page.
func (r Rect) ToPage(l *Layout) Rect {
	if l.writing == Horizontal {
		return r
	}
	return Rect{l.height - r.Y1, r.X0, l.height - r.Y0, r.X1}
}
