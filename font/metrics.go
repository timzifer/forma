package font

import (
	"strings"
	"unicode/utf16"

	"github.com/timzifer/forma/internal/be"
)

// Metrics are the measures of a font in units, above the baseline positive.
type Metrics struct {
	Ascent, Descent, LineGap float32
	CapHeight, XHeight       float32
	// The position of a line is its top for UnderlinePosition and
	// StrikeoutPosition.
	UnderlinePosition, UnderlineThickness float32
	StrikeoutPosition, StrikeoutThickness float32
	// ItalicAngle is in degrees, negative for letters that lean to the right.
	ItalicAngle float32
}

// Metrics returns the measures of the font.
func (f *Font) Metrics() Metrics { return f.metrics }

func (f *Font) readMetrics() {
	os2, hhea, post := f.Table("OS/2"), f.Table("hhea"), f.Table("post")
	em := float32(f.upem)
	m := Metrics{}
	v := func(t be.Data, at int, tag string) float32 {
		return float32(t.I16(at)) + f.metricDelta(tag)
	}
	typo := func() {
		m.Ascent, m.Descent, m.LineGap = v(os2, 68, "hasc"), v(os2, 70, "hdsc"), v(os2, 72, "hlgp")
	}
	if len(os2) >= 74 && os2.U16(62)&(1<<7) != 0 {
		typo()
	} else if m.Ascent, m.Descent, m.LineGap = v(hhea, 4, "hasc"), v(hhea, 6, "hdsc"), v(hhea, 8, "hlgp"); m.Ascent == 0 && m.Descent == 0 && len(os2) >= 78 {
		if typo(); m.Ascent == 0 && m.Descent == 0 {
			m.Ascent, m.Descent, m.LineGap = float32(os2.U16(74))+f.metricDelta("hcla"), -float32(os2.U16(76))-f.metricDelta("hcld"), 0
		}
	}
	if m.Descent > 0 { // the sign is forgotten in some fonts
		m.Descent = -m.Descent
	}
	if m.Ascent == 0 && m.Descent == 0 {
		m.Ascent, m.Descent = 0.8*em, -0.2*em
	}
	if len(os2) >= 90 && os2.U16(0) >= 2 {
		m.XHeight, m.CapHeight = v(os2, 86, "xhgt"), v(os2, 88, "cpht")
	}
	var o Outline
	if m.XHeight <= 0 {
		m.XHeight = f.heightOf(&o, 'x', 0.5*em)
	}
	if m.CapHeight <= 0 {
		m.CapHeight = f.heightOf(&o, 'H', 0.7*em)
	}
	m.UnderlinePosition, m.UnderlineThickness = v(post, 8, "undo"), v(post, 10, "unds")
	if m.UnderlineThickness <= 0 {
		m.UnderlineThickness = em / 20
	}
	if m.UnderlinePosition == 0 {
		m.UnderlinePosition = -em / 10
	}
	m.StrikeoutThickness, m.StrikeoutPosition = v(os2, 26, "strs"), v(os2, 28, "stro")
	if m.StrikeoutThickness <= 0 {
		m.StrikeoutThickness = m.UnderlineThickness
	}
	if m.StrikeoutPosition == 0 {
		m.StrikeoutPosition = (m.XHeight + m.StrikeoutThickness) / 2
	}
	m.ItalicAngle = float32(post.I32(4)) / 65536
	f.metrics = m
}

func (f *Font) heightOf(o *Outline, r rune, def float32) float32 {
	if g := f.Glyph(r); g != 0 {
		if b, ok := f.Extents(o, g); ok && b.Y1 > 0 {
			return b.Y1
		}
	}
	return def
}

// metricDelta returns what the position of a variable font adds to a metric.
func (f *Font) metricDelta(name string) float32 {
	if f.coords == nil || f.mvarT == nil {
		return 0
	}
	t, size := f.mvarT, max(f.mvarT.U16(6), 8)
	want := tag(name)
	for i := range t.Count(8, 12, size) {
		if t.U32(12+size*i) == want {
			return f.mvarS.delta(t.U16(16+size*i), t.U16(18+size*i), f.mvar)
		}
	}
	return 0
}

// Weight returns the weight class of the font, 400 for a regular one and 700 for a
// bold one.
func (f *Font) Weight() int {
	if w, ok := f.position("wght"); ok {
		return int(w)
	}
	if t := f.Table("OS/2"); len(t) >= 6 {
		if w := t.U16(4); w > 0 && w <= 1000 {
			return w
		}
	}
	if f.Table("head").U16(44)&1 != 0 {
		return 700
	}
	return 400
}

// Stretch returns the width of the font in percent of a normal one.
func (f *Font) Stretch() float32 {
	if w, ok := f.position("wdth"); ok {
		return w
	}
	if t := f.Table("OS/2"); len(t) >= 8 {
		if w := t.U16(6); w >= 1 && w <= 9 {
			return [...]float32{50, 62.5, 75, 87.5, 100, 112.5, 125, 150, 200}[w-1]
		}
	}
	return 100
}

// Italic reports whether the letters are slanted.
func (f *Font) Italic() bool {
	if v, ok := f.position("ital"); ok && v > 0 {
		return true
	}
	if v, ok := f.position("slnt"); ok && v != 0 {
		return true
	}
	if t := f.Table("OS/2"); len(t) >= 64 {
		return t.U16(62)&(1|1<<9) != 0
	}
	return f.Table("head").U16(44)&2 != 0
}

// Monospaced reports whether the font says that all characters have the same
// width.
func (f *Font) Monospaced() bool { return f.Table("post").U32(12) != 0 }

// Family returns the name of the family, such as "Noto Sans".
func (f *Font) Family() string {
	if s := f.Name(16); s != "" {
		return s
	}
	return f.Name(1)
}

// Style returns the name of the style within the family, such as "Bold".
func (f *Font) Style() string {
	if s := f.Name(17); s != "" {
		return s
	}
	return f.Name(2)
}

// Name returns an entry of the name table by its number, in English if it is
// there.
func (f *Font) Name(id int) string {
	t := f.Table("name")
	text := t.At16(4)
	best, score := "", 0
	for i := range t.Count(2, 6, 12) {
		r := 6 + 12*i
		if t.U16(r+6) != id {
			continue
		}
		platform, encoding, lang := t.U16(r), t.U16(r+2), t.U16(r+4)
		s, wide := 0, true
		switch {
		case platform == 3 && encoding <= 10 && lang == 0x409:
			s = 4
		case platform == 0:
			s = 3
		case platform == 1 && encoding == 0 && lang == 0:
			s, wide = 2, false
		case platform == 3 && encoding <= 10:
			s = 1
		}
		if s <= score {
			continue
		}
		if b := text.Slice(t.U16(r+10), t.U16(r+8)); b != nil {
			best, score = decodeName(b, wide), s
		}
	}
	return best
}

func decodeName(b be.Data, wide bool) string {
	if !wide {
		high := []rune(macRomanHigh)
		var s strings.Builder
		for _, c := range b {
			if c < 0x80 {
				s.WriteByte(c)
			} else {
				s.WriteRune(high[c-0x80])
			}
		}
		return s.String()
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b.U16(2 * i))
	}
	return string(utf16.Decode(u))
}
