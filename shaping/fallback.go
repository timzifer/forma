package shaping

import (
	"math"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/ucd"
)

const (
	catNd = ucd.Nd
	catMn = ucd.Mn
)

func isLetter(c ucd.Category) bool {
	return c == ucd.Lu || c == ucd.Ll || c == ucd.Lt || c == ucd.Lm || c == ucd.Lo
}

func mirrored(r rune) (rune, bool) {
	if r < 0x80 {
		switch r {
		case '(', ')':
			return '(' + ')' - r, true
		case '<', '>':
			return '<' + '>' - r, true
		case '[', ']':
			return '[' + ']' - r, true
		case '{', '}':
			return '{' + '}' - r, true
		}
		return 0, false
	}
	return ucd.Mirror(r)
}

// spaces gives a width to spaces that the font does not have.
func (s *Shaper) spaces() {
	b, f, em := &s.b, s.f.font, s.f.upem
	for i := range b.info {
		g := &b.info[i]
		if g.category() != ucd.Zs || g.ligated() {
			continue
		}
		width := int32(-1)
		like := rune(0)
		switch k := g.uni >> 8; {
		case k == 0 || k == spacePlain:
			continue
		case k <= 16:
			width = (em + int32(k)/2) / int32(k)
		case k == space4Of18:
			width = em * 4 / 18
		case k == spaceFigure:
			for r := '0'; r <= '9' && like == 0; r++ {
				if f.Glyph(r) != 0 {
					like = r
				}
			}
		case k == spacePunctuation:
			if like = '.'; f.Glyph(like) == 0 {
				like = ','
			}
		case k == spaceNarrow:
			b.pos[i].xAdv /= 2
			b.pos[i].yAdv /= 2
			continue
		}
		if b.dir >= TTB {
			if like != 0 && f.Glyph(like) != 0 {
				width = int32(f.VAdvance(f.Glyph(like)))
			}
			if width >= 0 {
				b.pos[i].yAdv = -width
			}
			continue
		}
		if like != 0 && f.Glyph(like) != 0 {
			width = int32(f.Advance(f.Glyph(like)))
		}
		if width >= 0 {
			b.pos[i].xAdv = width
		}
	}
}

// Combining classes by place.
const (
	attachedBelowLeft  = 200
	attachedBelow      = 202
	attachedAbove      = 214
	attachedAboveRight = 216
	belowLeft          = 218
	below              = 220
	belowRight         = 222
	aboveLeft          = 228
	above              = 230
	aboveRight         = 232
	doubleBelow        = 233
	doubleAbove        = 234
)

// recategorize gives the marks that have a class of their own in Unicode one
// that says where they stand.
func (s *Shaper) recategorize() {
	for i := range s.b.info {
		if g := &s.b.info[i]; g.category() == ucd.Mn {
			g.setClass(placeClass(g.r, g.class()))
		}
	}
}

func placeClass(r rune, class uint8) uint8 {
	if class >= 200 {
		return class
	}
	if r&^0xFF == 0x0E00 {
		if class == 0 {
			switch r {
			case 0x0E31, 0x0E34, 0x0E35, 0x0E36, 0x0E37, 0x0E47, 0x0E4C, 0x0E4D, 0x0E4E:
				return aboveRight
			case 0x0EB1, 0x0EB4, 0x0EB5, 0x0EB6, 0x0EB7, 0x0EBB, 0x0ECC, 0x0ECD:
				return above
			case 0x0EBC:
				return below
			}
		} else if r == 0x0E3A {
			return belowRight
		}
	}
	switch class {
	case 22, 15, 16, 17, 23, 18, 19, 20, 21, 24, 25: // Hebrew points below
		return below
	case 13:
		return attachedAbove
	case 10:
		return aboveRight
	case 11, 14:
		return aboveLeft
	case 26, 28, 29, 31, 32, 27, 34, 35, 36: // Arabic and Syriac
		return above
	case 30, 33:
		return below
	case 3:
		return belowRight
	case 107:
		return aboveRight
	case 118, 129, 131:
		return below
	case 122, 132:
		return above
	}
	return class
}

type box struct{ x, y, w, h int32 } // from the top left; h is negative

func (s *Shaper) extents(g font.GID) (box, bool) {
	r, ok := s.f.font.Extents(&s.outline, g)
	if !ok {
		return box{}, false
	}
	x, y := int32(math.Floor(float64(r.X0))), int32(math.Ceil(float64(r.Y1)))
	return box{x, y, int32(math.Ceil(float64(r.X1))) - x, int32(math.Floor(float64(r.Y0))) - y}, true
}

// placeMarks puts marks over and under the letters, for fonts that do not say
// where they go.
func (s *Shaper) placeMarks(adjust bool) {
	b := &s.b
	in := b.info
	if b.has&hasContinuations == 0 {
		return
	}
	for i := 0; i < len(in); i++ {
		if in[i].uniMark() {
			continue
		}
		j := i + 1
		for j < len(in) && (in[j].uniMark() || in[j].hidden() || in[j].ignorable()) {
			j++
		}
		if j > i+1 {
			s.placeAround(i, j, adjust)
		}
		i = j - 1
	}
}

func (s *Shaper) placeAround(base, end int, adjust bool) {
	b := &s.b
	in, p := b.info, b.pos
	b.unsafe(base, end)
	bb, ok := s.extents(in[base].gid)
	if !ok {
		for i := base + 1; i < end; i++ {
			if in[i].category() == ucd.Mn {
				if adjust {
					p[i].xOff -= p[i].xAdv
					p[i].yOff -= p[i].yAdv
				}
				p[i].xAdv, p[i].yAdv = 0, 0
			}
		}
		return
	}
	bb.y += p[base].yOff
	bb.x, bb.w = 0, int32(s.f.font.Advance(in[base].gid))
	id, comps := in[base].ligID(), int32(in[base].ligComps())
	forward := b.dir&1 == 0
	var x, y int32
	if forward {
		x, y = -p[base].xAdv, -p[base].yAdv
	}
	rtl := s.p.key.direction == RTL
	if s.p.key.direction >= TTB {
		d, _ := scriptDirection(s.p.key.script)
		rtl = d == RTL
	}
	part, lastComp, lastClass, cluster := bb, int32(-1), uint8(255), bb
	for i := base + 1; i < end; i++ {
		class := in[i].class()
		if class == 0 {
			if forward {
				x, y = x-p[i].xAdv, y-p[i].yAdv
			} else {
				x, y = x+p[i].xAdv, y+p[i].yAdv
			}
			continue
		}
		if comps > 1 {
			comp := int32(in[i].ligComp()) - 1
			if id == 0 || id != in[i].ligID() || comp < 0 || comp >= comps {
				comp = comps - 1
			}
			if comp != lastComp {
				lastComp, lastClass, part = comp, 255, bb
				if rtl {
					comp = comps - 1 - comp
				}
				part.x += comp * part.w / comps
				part.w /= comps
			}
		}
		if class != lastClass {
			lastClass, cluster = class, part
		}
		s.placeMark(&cluster, i, class)
		p[i].xAdv, p[i].yAdv = 0, 0
		p[i].xOff += x
		p[i].yOff += y
	}
}

// placeMark puts a mark around a base and makes the base larger by it.
func (s *Shaper) placeMark(bb *box, i int, class uint8) {
	m, ok := s.extents(s.b.info[i].gid)
	if !ok {
		return
	}
	gap := s.f.upem / 16
	p := &s.b.pos[i]
	p.yOff = 0
	switch class {
	case attachedBelowLeft, belowLeft, aboveLeft:
		p.xOff = bb.x - m.x
	case attachedAboveRight, belowRight, aboveRight:
		p.xOff = bb.x + bb.w - m.w - m.x
	case doubleBelow, doubleAbove:
		if s.b.dir == LTR {
			p.xOff = bb.x + bb.w - m.w/2 - m.x
			break
		} else if s.b.dir == RTL {
			p.xOff = bb.x - m.w/2 - m.x
			break
		}
		fallthrough
	default:
		p.xOff = bb.x + (bb.w-m.w)/2 - m.x
	}
	switch class {
	case doubleBelow, belowLeft, below, belowRight:
		bb.h -= gap
		fallthrough
	case attachedBelowLeft, attachedBelow:
		p.yOff = bb.y + bb.h - m.y
		if p.yOff > 0 {
			// Never up.
			bb.h -= p.yOff
			p.yOff = 0
		}
		bb.h += m.h
	case doubleAbove, aboveLeft, above, aboveRight:
		bb.y += gap
		bb.h -= gap
		fallthrough
	case attachedAbove, attachedAboveRight:
		p.yOff = bb.y - (m.y + m.h)
		if p.yOff <= 0 {
			// Not far down.
			d := -p.yOff / 2
			bb.y += d
			bb.h -= d
			p.yOff += d
		}
		bb.y -= m.h
		bb.h += m.h
	}
}
