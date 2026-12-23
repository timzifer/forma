package font

import (
	"iter"
	"slices"
	"sync/atomic"

	"github.com/timzifer/forma/internal/be"
)

// cmap maps characters to glyphs. Characters up to U+FFFF are kept in pages of
// 128, made when first used.
type cmap struct {
	sub    be.Data
	format int
	symbol bool // the characters are at U+F000
	arabic int  // or at places of their own: the column of arabicSymbols
	mac    bool // the characters are those of Mac OS Roman
	vars   be.Data
	pages  [512]atomic.Pointer[[128]GID]
}

func (c *cmap) init(t, os2 be.Data) {
	find := func(platform, encoding int) bool { return c.find(t, platform, encoding) }
	// The order of preference of HarfBuzz.
	switch {
	case find(3, 0):
		page := 0
		if os2.U16(0) == 0 {
			page = os2.U16(62) & 0xFF00
		}
		switch page {
		case 0:
			c.symbol = true
		case 0xB200:
			c.arabic = 1
		case 0xB300:
			c.arabic = 2
		}
	case find(3, 10), find(0, 6), find(0, 4), find(3, 1), find(0, 3), find(0, 2), find(0, 1), find(0, 0):
	case find(1, 0):
		c.mac = true
	}
	for i := range t.Count(2, 4, 8) {
		if t.U16(4+8*i) == 0 && t.U16(6+8*i) == 5 {
			if s := t.At32(8 + 8*i); s.U16(0) == 14 {
				c.vars = s
			}
		}
	}
}

// find looks for a subtable of t.
func (c *cmap) find(t be.Data, platform, encoding int) bool {
	for i := range t.Count(2, 4, 8) {
		if t.U16(4+8*i) == platform && t.U16(6+8*i) == encoding {
			s := t.At32(8 + 8*i)
			switch s.U16(0) {
			case 0, 4, 6, 10, 12, 13:
				c.sub, c.format = s, s.U16(0)
				return true
			}
		}
	}
	return false
}

// Glyph returns the glyph for a character, 0 if there is none.
func (f *Font) Glyph(r rune) GID {
	if uint32(r) >= 0x10000 {
		return f.checked(f.cmap.glyph(r))
	}
	p := f.cmap.pages[r>>7].Load()
	if p == nil {
		p = f.page(int(r >> 7))
	}
	return p[r&127]
}

func (f *Font) checked(g int) GID {
	if g >= f.glyphs {
		return 0
	}
	return GID(g)
}

var noGlyphs [128]GID

func (f *Font) page(n int) *[128]GID {
	p := new([128]GID)
	any := false
	for i := range p {
		p[i] = f.checked(f.cmap.glyph(rune(n<<7 | i)))
		any = any || p[i] != 0
	}
	if !any {
		p = &noGlyphs
	}
	f.cmap.pages[n].Store(p)
	return p
}

func (c *cmap) glyph(r rune) int {
	if c.sub == nil || r < 0 || r > 0x10FFFF {
		return 0
	}
	if c.mac {
		if r >= 0x80 {
			b, ok := macRoman(r)
			if !ok {
				return 0
			}
			r = rune(b)
		}
		return c.lookup(int(r))
	}
	g := c.lookup(int(r))
	if g == 0 && c.arabic != 0 && r <= 0xFFFF {
		i, ok := slices.BinarySearchFunc(arabicSymbols[:], uint16(r), func(a [3]uint16, b uint16) int { return int(a[0]) - int(b) })
		if ok && arabicSymbols[i][c.arabic] != 0 {
			return c.lookup(int(arabicSymbols[i][c.arabic]))
		}
	}
	if g == 0 && c.symbol && r <= 0xFF {
		return c.lookup(0xF000 + int(r))
	}
	return g
}

func (c *cmap) lookup(r int) int {
	s := c.sub
	switch c.format {
	case 0:
		if r < 256 {
			return s.U8(6 + r)
		}
	case 4:
		if r > 0xFFFF {
			return 0
		}
		n := s.U16(6) / 2
		n = min(n, max(len(s)-16, 0)/8)
		lo, hi := 0, n
		for lo < hi {
			m := (lo + hi) / 2
			if s.U16(14+2*m) < r {
				lo = m + 1
			} else {
				hi = m
			}
		}
		if lo == n {
			return 0
		}
		start := s.U16(16 + 2*n + 2*lo)
		if r < start {
			return 0
		}
		delta, at := s.U16(16+4*n+2*lo), 16+6*n+2*lo
		off := s.U16(at)
		if off == 0 {
			return (r + delta) & 0xFFFF
		}
		if off == 0xFFFF { // in some broken fonts
			return 0
		}
		if g := s.U16(at + off + 2*(r-start)); g != 0 {
			return (g + delta) & 0xFFFF
		}
	case 6:
		if i := r - s.U16(6); i >= 0 && i < s.U16(8) {
			return s.U16(10 + 2*i)
		}
	case 10:
		if i := r - int(s.U32(12)); i >= 0 && i < int(s.U32(16)) {
			return s.U16(20 + 2*i)
		}
	case 12, 13:
		n := min(int(s.U32(12)), max(len(s)-16, 0)/12)
		lo, hi := 0, n
		for lo < hi {
			m := (lo + hi) / 2
			if int(s.U32(20+12*m)) < r {
				lo = m + 1
			} else {
				hi = m
			}
		}
		if lo < n {
			start := int(s.U32(16 + 12*lo))
			if r >= start {
				g := int(s.U32(24 + 12*lo))
				if c.format == 12 {
					g += r - start
				}
				return g
			}
		}
	}
	return 0
}

// Characters goes through the characters the font has a glyph for, in order.
func (f *Font) Characters() iter.Seq[rune] {
	return func(yield func(rune) bool) {
		c := &f.cmap
		next := 0
		// Glyphs asks for each character from first to last.
		glyphs := func(first, last int) bool {
			for r := max(first, next); r <= min(last, 0x10FFFF); r++ {
				next = r + 1
				if f.checked(c.glyph(rune(r))) != 0 && !yield(rune(r)) {
					return false
				}
			}
			return true
		}
		s := c.sub
		switch {
		case s == nil:
			return
		case c.symbol || c.mac || c.arabic != 0:
			// Characters stand for others here.
			if !glyphs(0, 0xFFFF) {
				return
			}
		}
		switch c.format {
		case 0:
			glyphs(0, 255)
		case 4:
			n := min(s.U16(6)/2, max(len(s)-16, 0)/8)
			for i := range n {
				if !glyphs(s.U16(16+2*n+2*i), s.U16(14+2*i)) {
					return
				}
			}
		case 6:
			glyphs(s.U16(6), s.U16(6)+s.U16(8)-1)
		case 10:
			first := int(s.U32(12))
			glyphs(first, first+int(s.U32(16))-1)
		case 12, 13:
			for i := range min(int(s.U32(12)), max(len(s)-16, 0)/12) {
				if !glyphs(int(s.U32(16+12*i)), int(s.U32(20+12*i))) {
					return
				}
			}
		}
	}
}

// GlyphVariation returns the glyph for a character with a variation selector.
// ok is false if the font does not know the combination.
func (f *Font) GlyphVariation(r, selector rune) (g GID, ok bool) {
	t := f.cmap.vars
	if t == nil {
		return 0, false
	}
	n := min(int(t.U32(6)), max(len(t)-10, 0)/11)
	lo, hi := 0, n
	for lo < hi {
		m := (lo + hi) / 2
		if t.U24(10+11*m) < int(selector) {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo == n || t.U24(10+11*lo) != int(selector) {
		return 0, false
	}
	def, other := t.At32(13+11*lo), t.At32(17+11*lo)
	for lo, hi := 0, min(int(def.U32(0)), max(len(def)-4, 0)/4); lo < hi; {
		m := (lo + hi) / 2
		start := def.U24(4 + 4*m)
		switch {
		case int(r) < start:
			hi = m
		case int(r) > start+def.U8(7+4*m):
			lo = m + 1
		default:
			g := f.Glyph(r)
			return g, g != 0
		}
	}
	for lo, hi := 0, min(int(other.U32(0)), max(len(other)-4, 0)/5); lo < hi; {
		m := (lo + hi) / 2
		switch c := other.U24(4 + 5*m); {
		case int(r) < c:
			hi = m
		case int(r) > c:
			lo = m + 1
		default:
			g := f.checked(other.U16(7 + 5*m))
			return g, g != 0
		}
	}
	return 0, false
}

// Symbolic reports whether the font numbers its characters itself, as fonts of
// pictures did before Unicode.
func (f *Font) Symbolic() bool { return f.cmap.symbol }

// macRoman is the upper half of Mac OS Roman.
const macRomanHigh = "ÄÅÇÉÑÖÜáàâäãåçéèêëíìîïñóòôöõúùûü†°¢£§•¶ß®©™´¨≠ÆØ∞±≤≥¥µ∂∑∏π∫ªºΩæø¿¡¬√ƒ≈∆«»…\u00a0ÀÃÕŒœ–—“”‘’÷◊ÿŸ⁄€‹›ﬁﬂ‡·‚„‰ÂÊÁËÈÍÎÏÌÓÔ\uf8ffÒÚÛÙıˆ˜¯˘˙˚¸˝˛ˇ"

func macRoman(r rune) (byte, bool) {
	i := 0x80
	for _, x := range macRomanHigh {
		if x == r {
			return byte(i), true
		}
		i++
	}
	return 0, false
}
