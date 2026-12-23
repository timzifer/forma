package font

import (
	"math"
	"strings"
	"sync"

	"github.com/timzifer/forma/internal/be"
)

// bare is what a program without tables has in their place.
type bare struct {
	once   sync.Once
	widths []int32
}

// advance returns the width of a glyph, which only the programs of the glyphs
// say. All are read at the first call.
func (b *bare) advance(f *Font, g GID) int {
	b.once.Do(func() {
		var o Outline
		b.widths = make([]int32, f.glyphs)
		for g := range b.widths {
			var w float32
			if f.cff != nil {
				w = f.cff.width(f, &o, GID(g))
			} else {
				w = f.t1.width(&o, GID(g))
			}
			b.widths[g] = int32(max(-1<<30, min(math.Round(float64(w)), 1<<30)))
		}
	})
	return int(b.widths[g])
}

func (c *cffFont) width(f *Font, o *Outline, g GID) float32 {
	if o.cff == nil {
		o.cff = new(charstring)
	}
	s := o.cff
	s.measure = true
	ok := c.outline(f, o, g)
	s.measure = false
	if !ok {
		return 0
	}
	return c.dictOf(g).shape.wide(s.advance)
}

// ParseCFF reads a CFF program that is not in an OpenType font, as PDF files
// embed it. It has no characters and no measures of lines, only glyphs: see
// GlyphByName, GlyphByCode and GlyphByCID. The font keeps data, which must not
// change.
func ParseCFF(data []byte) (*Font, error) {
	d := be.Data(data)
	if len(d) < 4 || d[0] != 1 {
		return nil, errNotCFF
	}
	c := readCFF(d, false, 1<<16-1)
	if c == nil {
		return nil, errDamaged
	}
	top, hasTop := matrixOf(c.top)
	upem := top.em()
	for i := range c.private {
		m := top
		if c.fdArray.n > 0 {
			if own, ok := matrixOf(c.fdArray.get(i)); ok {
				m = own
				if both := own.times(&top); hasTop && both.plausible() {
					m = both
				} // else a font that says a thousandth twice and means it once
			}
			if i == 0 {
				upem = m.em()
			}
		}
		c.private[i].shape = m.shape(upem)
	}
	c.glyphs = min(c.chars.n, c.glyphs)
	return newBare(&program{data: d, whole: true, upem: upem, glyphs: c.glyphs, cff: c}), nil
}

func newBare(p *program) *Font {
	p.bare = new(bare)
	f := &Font{program: p, id: ids.Add(1)}
	f.readMetrics()
	return f
}

// A matrix takes the points of a program to ems.
type matrix [6]float64

var thousandth = matrix{0.001, 0, 0, 0.001, 0, 0}

func matrixOf(d be.Data) (m matrix, ok bool) {
	m = thousandth
	dict(d, func(op int, v []float64) {
		if op == 12<<8|7 && len(v) == 6 {
			copy(m[:], v)
			ok = true
		}
	})
	return m, ok
}

func (m *matrix) times(n *matrix) matrix {
	return matrix{
		m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

// plausible reports whether the font has from 16 to 16384 units per em, and
// leans by less than 60 degrees.
func (m *matrix) plausible() bool {
	size := func(v float64) bool { return math.Abs(v) >= 1.0/16385 && math.Abs(v) <= 1.0/15 }
	return size(m[0]) && size(m[3]) && math.Abs(m[1]) < 2*math.Abs(m[3]) && math.Abs(m[2]) < 2*math.Abs(m[0])
}

// em returns the units per em.
func (m *matrix) em() int {
	if !m.plausible() {
		return 1000
	}
	return min(max(int(math.Round(1/math.Abs(m[3]))), 16), 16384)
}

// A shape takes the points of a program to units. It is nil where they are the
// same.
type shape [6]float32

func (m *matrix) shape(upem int) *shape {
	if !m.plausible() {
		m = &thousandth
	}
	var s shape
	same := true
	for i := range s {
		v := m[i] * float64(upem)
		s[i] = float32(v)
		same = same && math.Abs(v-[6]float64{1, 0, 0, 1, 0, 0}[i]) < 1e-4
	}
	if same {
		return nil
	}
	return &s
}

func (s *shape) apply(o *Outline) {
	if s == nil {
		return
	}
	for i, p := range o.Points {
		o.Points[i] = Point{
			X: float32(s[0]*p.X) + float32(s[2]*p.Y) + s[4],
			Y: float32(s[1]*p.X) + float32(s[3]*p.Y) + s[5],
		}
	}
}

func (s *shape) wide(advance float32) float32 {
	if s == nil {
		return advance
	}
	return advance * s[0]
}

// naming is what is found by name and by code, made when first asked for.
type naming struct {
	once   sync.Once
	byName map[string]GID
	codes  sync.Once
	byCode *[256]GID
	cids   sync.Once
	byCID  map[int]GID
	post   func(GID) string
	posts  sync.Once
}

var standardNames = sync.OnceValue(func() []string { return strings.Fields(standardStrings) })
var macNames = sync.OnceValue(func() []string { return strings.Fields(macGlyphs) })

// GlyphName returns what the font calls a glyph, or "" if it has no name.
func (f *Font) GlyphName(g GID) string {
	switch {
	case int(g) >= f.glyphs:
		return ""
	case f.t1 != nil:
		return f.t1.names[g]
	case f.cff != nil && !f.cff.two:
		return f.cff.name(g)
	}
	f.names.posts.Do(func() { f.names.post = readPost(f.Table("post")) })
	return f.names.post(g)
}

// readPost returns a function for the names in the table post.
func readPost(t be.Data) func(GID) string {
	mac := macNames()
	switch t.U32(0) {
	case 0x00010000:
		return func(g GID) string {
			if int(g) < len(mac) {
				return mac[g]
			}
			return ""
		}
	case 0x00020000:
		n := t.Count(32, 34, 2)
		var own []be.Data
		for at := 34 + 2*n; at < len(t); {
			size := t.U8(at)
			own = append(own, t.Slice(at+1, size))
			at += 1 + size
		}
		return func(g GID) string {
			if int(g) >= n {
				return ""
			}
			i := t.U16(34 + 2*int(g))
			if i < len(mac) {
				return mac[i]
			}
			if i -= len(mac); i < len(own) {
				return string(own[i])
			}
			return ""
		}
	case 0x00025000: // how far each glyph is from its place in the order of the Mac
		n := t.Count(32, 34, 1)
		return func(g GID) string {
			if int(g) < n {
				if i := int(g) + int(int8(t.U8(34+int(g)))); i >= 0 && i < len(mac) {
					return mac[i]
				}
			}
			return ""
		}
	}
	return func(GID) string { return "" }
}

// GlyphByName returns the first glyph that has a name.
func (f *Font) GlyphByName(name string) (g GID, ok bool) {
	f.names.once.Do(func() {
		m := make(map[string]GID, f.glyphs)
		for g := f.glyphs - 1; g >= 0; g-- {
			if n := f.GlyphName(GID(g)); n != "" {
				m[n] = GID(g)
			}
		}
		f.names.byName = m
	})
	g, ok = f.names.byName[name]
	return g, ok
}

// GlyphByCode returns the glyph of a byte in the encoding that is built into a
// CFF or Type 1 font. For others it is the glyph that the character map for Mac
// OS Roman, if there is one, has for the byte, whatever the character is.
func (f *Font) GlyphByCode(code byte) (g GID, ok bool) {
	f.names.codes.Do(func() {
		switch {
		case f.t1 != nil:
			f.names.byCode = f.t1.codes(f)
		case f.cff != nil:
			f.names.byCode = f.cff.codes()
		default:
			c := new([256]GID)
			if m := (cmap{}); m.find(f.Table("cmap"), 1, 0) {
				for i := range c {
					c[i] = f.checked(m.lookup(i))
				}
			}
			f.names.byCode = c
		}
	})
	g = f.names.byCode[code]
	return g, g != 0
}

// GlyphByCID returns the glyph of a character identifier in a CID-keyed CFF
// font. It is the opposite of CID.
func (f *Font) GlyphByCID(cid int) (g GID, ok bool) {
	if f.cff == nil || !f.cff.cid {
		return 0, false
	}
	f.names.cids.Do(func() {
		n := min(f.glyphs, f.cff.chars.n)
		m := make(map[int]GID, n)
		for g := n - 1; g >= 0; g-- {
			if c := f.cff.sid(GID(g)); c != 0 || g == 0 {
				m[c] = GID(g)
			}
		}
		f.names.byCID = m
	})
	g, ok = f.names.byCID[cid]
	return g, ok
}

// CIDKeyed reports whether the font is a CFF font that numbers its characters
// itself instead of naming its glyphs.
func (f *Font) CIDKeyed() bool { return f.cff != nil && f.cff.cid }

// HasCharacters reports whether the font says which characters its glyphs show.
func (f *Font) HasCharacters() bool { return f.cmap.sub != nil }
