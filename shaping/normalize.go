package shaping

import (
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/ucd"
)

const maxMarks = 32 // that are sorted

// normalize maps the characters to glyphs. On the way it composes and
// decomposes them so that the font can show as many as possible.
func (s *Shaper) normalize() {
	b, f, m := &s.b, s.f.font, s.p.model
	if len(b.info) == 0 {
		return
	}
	always := m.norm == normNone
	short := always || m.norm != normDecomposed && m.norm != normFull

	// Take apart what the font lacks, or everything.
	simple := true
	b.clearOut()
	count := len(b.info)
	for {
		end := b.idx + 1
		for end < count && !b.info[end].uniMark() {
			end++
		}
		if end < count {
			end-- // it stays with its marks
		}
		if short {
			i := b.idx
			for ; i < end; i++ {
				if b.info[i].gid = f.Glyph(b.info[i].r); b.info[i].gid == 0 {
					break
				}
			}
			b.next(i - b.idx)
		}
		for b.idx < end {
			s.decomposeOne(short)
		}
		if b.idx == count {
			break
		}
		simple = false
		for end = b.idx + 1; end < count && b.info[end].uniMark(); end++ {
		}
		s.decomposeCluster(end, always)
		if b.idx == count {
			break
		}
	}
	b.swap()

	if !simple {
		// Order the marks.
		for i := 0; i < len(b.info); i++ {
			if b.info[i].class() == 0 {
				continue
			}
			end := i + 1
			for end < len(b.info) && b.info[end].class() != 0 {
				end++
			}
			if end-i <= maxMarks {
				b.sort(i, end, (*info).class)
				if m.reorder != nil {
					m.reorder(s, i, end)
				}
			}
			i = end
		}
	}
	if b.has&hasCGJ != 0 {
		// A joiner that kept no marks in order is not to be seen by the font.
		for i := 1; i+1 < len(b.info); i++ {
			if b.info[i].r == 0x34F && (b.info[i+1].class() == 0 || b.info[i-1].class() <= b.info[i+1].class()) {
				b.info[i].uni &^= uniHidden
			}
		}
	}
	if simple || m.norm != normMarks && m.norm != normFull {
		return
	}

	// Put together what the font has.
	b.clearOut()
	count = len(b.info)
	starter := 0
	b.next1()
	for b.idx < count {
		if g := &b.info[b.idx]; g.uniMark() && (starter == b.n-1 || b.prev().class() < g.class()) {
			if r, ok := m.composes(s.p, b.out[starter].r, g.r); ok {
				if gid := f.Glyph(r); gid != 0 {
					b.next1()
					b.mergeOut(starter, b.n)
					b.n--
					st := &b.out[starter]
					st.r, st.gid = r, gid
					b.setUni(st)
					continue
				}
			}
		}
		b.next1()
		if b.prev().class() == 0 {
			starter = b.n - 1
		}
	}
	b.swap()
}

func (s *Shaper) outputChar(r rune, g font.GID) {
	o := s.b.insert()
	o.r, o.gid = r, g
	s.b.setUni(o)
}

func (s *Shaper) nextChar(g font.GID) {
	s.b.info[s.b.idx].gid = g
	s.b.next1()
}

// decompose writes the parts of r and returns how many there are, if the font
// has them.
func (s *Shaper) decompose(short bool, r rune) int {
	f := s.f.font
	a, b, ok := s.p.model.decomposes(r)
	if !ok {
		return 0
	}
	var gb font.GID
	if b != 0 {
		if gb = f.Glyph(b); gb == 0 {
			return 0
		}
	}
	ga := f.Glyph(a)
	n := 0
	if !(short && ga != 0) {
		// Vowels of Khmer decompose to themselves with another before them.
		if a != r {
			n = s.decompose(short, a)
		}
	}
	if n == 0 {
		if ga == 0 {
			return 0
		}
		s.outputChar(a, ga)
		n = 1
	}
	if b != 0 {
		s.outputChar(b, gb)
		n++
	}
	return n
}

func (s *Shaper) decomposeOne(short bool) {
	b, f := &s.b, s.f.font
	r := b.info[b.idx].r
	g := f.Glyph(r)
	if short && g != 0 {
		s.nextChar(g)
		return
	}
	if s.decompose(short, r) != 0 {
		b.idx++
		return
	}
	if g == 0 && b.info[b.idx].category() == ucd.Zs {
		if k := spaceKind(r); k != 0 {
			if sp := f.Glyph(' '); sp != 0 {
				in := &b.info[b.idx]
				in.uni = uint16(k)<<8 | in.uni&0xFF
				b.has |= hasSpaceFallback
				s.nextChar(sp)
				return
			}
		}
	}
	if g == 0 && r == 0x2011 {
		g = f.Glyph(0x2010)
	}
	s.nextChar(g)
}

func (s *Shaper) decomposeCluster(end int, short bool) {
	b := &s.b
	for i := b.idx; i < end; i++ {
		if variationSelector(b.info[i].r) {
			s.selectors(end)
			return
		}
	}
	for b.idx < end {
		s.decomposeOne(short)
	}
}

// selectors maps a cluster in which a character is asked to look in some way.
func (s *Shaper) selectors(end int) {
	b, f := &s.b, s.f.font
	for b.idx < end-1 {
		r := b.info[b.idx].r
		if !variationSelector(b.info[b.idx+1].r) {
			s.nextChar(f.Glyph(r))
			continue
		}
		if g, ok := f.GlyphVariation(r, b.info[b.idx+1].r); ok {
			b.info[b.idx].gid = g
			b.replace(2, r)
		} else {
			// Let the font see them.
			s.nextChar(f.Glyph(r))
			v := &b.info[b.idx]
			v.uni = v.uni&uniIgnorable | uint16(ucd.Cf)
			s.nextChar(f.Glyph(v.r))
		}
		for b.idx < end && variationSelector(b.info[b.idx].r) {
			s.nextChar(f.Glyph(b.info[b.idx].r))
		}
	}
	if b.idx < end {
		s.nextChar(f.Glyph(b.info[b.idx].r))
	}
}

// Kinds of spaces. Those up to 16 are parts of an em.
const (
	space4Of18 = iota + 17
	spacePlain
	spaceFigure
	spacePunctuation
	spaceNarrow
)

func spaceKind(r rune) uint8 {
	switch r {
	case 0x20, 0xA0:
		return spacePlain
	case 0x2000, 0x2002:
		return 2
	case 0x2001, 0x2003, 0x3000:
		return 1
	case 0x2004:
		return 3
	case 0x2005:
		return 4
	case 0x2006:
		return 6
	case 0x2007:
		return spaceFigure
	case 0x2008:
		return spacePunctuation
	case 0x2009:
		return 5
	case 0x200A:
		return 16
	case 0x202F:
		return spaceNarrow
	case 0x205F:
		return space4Of18
	}
	return 0
}

// markClass returns the combining class of a mark, changed so that marks come
// in the order that fonts want.
func markClass(r rune, class uint8) uint8 {
	switch r {
	case 0x1A60, 0x0FC6:
		return 254
	case 0x0F39:
		return 127
	}
	switch {
	case 10 <= class && class <= 35:
		return markClasses[class-10]
	case class == 84:
		return 4
	case class == 91:
		return 5
	case class == 103:
		return 3
	case class == 130:
		return 132
	case class == 132:
		return 131
	}
	return class
}

var markClasses = [...]uint8{
	// Hebrew, in the order of the SBL manual.
	22, 15, 16, 17, 23, 18, 19, 20, 21, 14, 24, 12, 25, 13, 10, 11, 26,
	// Arabic, with shadda before the others.
	28, 29, 30, 31, 32, 33, 27, 34, 35,
}
