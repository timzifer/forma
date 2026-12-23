package shaping

import "github.com/timzifer/forma/internal/ucd"

var hebrewModel = model{
	compose:  composeHebrew,
	reorder:  reorderHebrew,
	norm:     normMarks,
	zero:     zeroLate,
	fallback: true,
	gpos:     0x68656272, // hebr
}

// Letters with a dagesh, which has no place in the composition of Unicode.
var dagesh = [...]rune{
	0xFB30, 0xFB31, 0xFB32, 0xFB33, 0xFB34, 0xFB35, 0xFB36, 0, 0xFB38, 0xFB39, 0xFB3A, 0xFB3B, 0xFB3C, 0, 0xFB3E,
	0, 0xFB40, 0xFB41, 0, 0xFB43, 0xFB44, 0, 0xFB46, 0xFB47, 0xFB48, 0xFB49, 0xFB4A,
}

func composeHebrew(p *plan, a, b rune) (rune, bool) {
	if r, ok := ucd.Compose(a, b); ok || p.hasMark {
		return r, ok
	}
	switch b {
	case 0x5B4:
		if a == 0x5D9 {
			return 0xFB1D, true
		}
	case 0x5B7:
		if a == 0x5F2 {
			return 0xFB1F, true
		} else if a == 0x5D0 {
			return 0xFB2E, true
		}
	case 0x5B8:
		if a == 0x5D0 {
			return 0xFB2F, true
		}
	case 0x5B9:
		if a == 0x5D5 {
			return 0xFB4B, true
		}
	case 0x5BC:
		if 0x5D0 <= a && a <= 0x5EA {
			r := dagesh[a-0x5D0]
			return r, r != 0
		} else if a == 0xFB2A || a == 0xFB2B {
			return a + 2, true
		}
	case 0x5BF:
		switch a {
		case 0x5D1:
			return 0xFB4C, true
		case 0x5DB:
			return 0xFB4D, true
		case 0x5E4:
			return 0xFB4E, true
		}
	case 0x5C1, 0x5C2:
		if a == 0x5E9 {
			return 0xFB2A + b - 0x5C1, true
		} else if a == 0xFB49 {
			return 0xFB2C + b - 0x5C1, true
		}
	}
	return 0, false
}

func reorderHebrew(s *Shaper, start, end int) {
	in := s.b.info
	for i := start + 2; i < end; i++ {
		a, b, c := in[i-2].class(), in[i-1].class(), in[i].class()
		if (a == 20 || a == 21) && (b == markClass(0, 10) || b == markClass(0, 14)) && (c == markClass(0, 22) || c == below) {
			s.b.merge(i-1, i+1)
			in[i-1], in[i] = in[i], in[i-1]
			break
		}
	}
}

var hangulModel = model{
	fallback: true,
	collect: func(b *builder) {
		b.add("ljmo", 0, 1)
		b.add("vjmo", 0, 1)
		b.add("tjmo", 0, 1)
	},
	// The feature calt is not for jamos, but is for the rest.
	override: func(b *builder) { b.add("calt", 0, 1) },
	create: func(_ *layoutFont, p *plan) {
		p.masks = [8]uint32{p.one("calt"), p.one("ljmo"), p.one("vjmo"), p.one("tjmo")}
	},
	preprocess: (*Shaper).composeHangul,
	masks: func(s *Shaper) {
		for i := range s.b.info {
			g := &s.b.info[i]
			if g.aux != 0 {
				g.mask |= s.p.masks[g.aux]
			}
			if isL(g.r) || isV(g.r) || isT(g.r) {
				g.mask &^= s.p.masks[0]
			}
		}
	},
	norm: normNone,
	zero: zeroNone,
}

const (
	hangulL  = 0x1100
	hangulV  = 0x1161
	hangulT  = 0x11A7
	hangulS  = 0xAC00
	hangulNL = 19
	hangulNV = 21
	hangulNT = 28
	hangulNS = hangulNL * hangulNV * hangulNT
)

func isL(r rune) bool { return 0x1100 <= r && r <= 0x115F || 0xA960 <= r && r <= 0xA97C }
func isV(r rune) bool { return 0x1160 <= r && r <= 0x11A7 || 0xD7B0 <= r && r <= 0xD7C6 }
func isT(r rune) bool { return 0x11A8 <= r && r <= 0x11FF || 0xD7CB <= r && r <= 0xD7FB }

func composesT(r rune) bool { return hangulT < r && r < hangulT+hangulNT }

// composeHangul puts syllables together if the font has them whole, and takes
// them apart otherwise. Tone marks go before the syllable.
func (s *Shaper) composeHangul() {
	b, f := &s.b, s.f.font
	has := func(r rune) bool { return f.Glyph(r) != 0 }
	narrow := func(r rune) bool { g := f.Glyph(r); return g != 0 && f.Advance(g) == 0 }
	b.clearOut()
	start, end := 0, 0
	for i := range b.info {
		b.info[i].aux = 0
	}
	for b.idx < len(b.info) {
		r := b.info[b.idx].r
		rest := len(b.info) - b.idx
		if r == 0x302E || r == 0x302F {
			if start < end && end == b.n {
				b.unsafeOut(start, b.idx)
				b.next1()
				if !narrow(r) {
					b.mergeOut(start, end+1)
					move(b.out, end, start)
				}
			} else if has(0x25CC) {
				if narrow(r) {
					b.replace(1, 0x25CC, r)
				} else {
					b.replace(1, r, 0x25CC)
				}
			} else {
				b.next1()
			}
			start, end = b.n, b.n
			continue
		}
		start = b.n
		if isL(r) && rest > 1 && isV(b.info[b.idx+1].r) {
			v, t, n := b.info[b.idx+1].r, rune(0), 2
			if rest > 2 && isT(b.info[b.idx+2].r) {
				t, n = b.info[b.idx+2].r, 3
			}
			b.unsafe(b.idx, b.idx+n)
			if r < hangulL+hangulNL && hangulV <= v && v < hangulV+hangulNV && (t == 0 || composesT(t)) {
				c := hangulS + ((r-hangulL)*hangulNV+v-hangulV)*hangulNT
				if t != 0 {
					c += t - hangulT
				}
				if has(c) {
					b.replace(n, c)
					end = start + 1
					continue
				}
			}
			for k := range n {
				b.info[b.idx].aux = uint8(k + 1)
				b.next1()
			}
			end = start + n
			b.mergeOut(start, end)
			continue
		} else if hangulS <= r && r < hangulS+hangulNS {
			whole := has(r)
			l, v, t := (r-hangulS)/hangulNV/hangulNT, (r-hangulS)/hangulNT%hangulNV, (r-hangulS)%hangulNT
			more := t == 0 && rest > 1 && isT(b.info[b.idx+1].r)
			if more && composesT(b.info[b.idx+1].r) {
				if c := r + b.info[b.idx+1].r - hangulT; has(c) {
					b.replace(2, c)
					end = start + 1
					continue
				}
				b.unsafe(b.idx, b.idx+2)
			}
			if !whole || more {
				if has(hangulL+l) && has(hangulV+v) && (t == 0 || has(hangulT+t)) {
					n := 2
					if t != 0 {
						b.replace(1, hangulL+l, hangulV+v, hangulT+t)
						n = 3
					} else {
						b.replace(1, hangulL+l, hangulV+v)
					}
					if whole && t == 0 {
						b.next1()
						n++
					}
					for k := range n {
						b.out[start+k].aux = uint8(k + 1)
					}
					end = start + n
					b.mergeOut(start, end)
					continue
				}
				if more {
					b.unsafe(b.idx, b.idx+2)
				}
			}
			if whole {
				end = start + 1
			}
		}
		b.next1()
	}
	b.swap()
}

var thaiModel = model{
	preprocess: (*Shaper).splitSaraAm,
	norm:       normMarks,
	zero:       zeroLate,
}

func aboveThai(r rune) bool {
	r &^= 0x80
	return 0xE34 <= r && r <= 0xE37 || 0xE47 <= r && r <= 0xE4E || r == 0xE31 || r == 0xE3B
}

// splitSaraAm takes the vowel AM of Thai and Lao apart, and puts the ring that
// is part of it before the tone marks.
func (s *Shaper) splitSaraAm() {
	b := &s.b
	b.clearOut()
	for b.idx < len(b.info) {
		r := b.info[b.idx].r
		if r&^0x80 != 0xE33 {
			b.next1()
			continue
		}
		ring := b.insert()
		ring.r = r + 0x1A
		b.setUni(ring)
		b.continues(ring)
		ring.setCategory(ucd.Mn)
		b.info[b.idx].r = r - 1
		b.setUni(&b.info[b.idx])
		b.next1()
		end := b.n
		start := end - 2
		for start > 0 && aboveThai(b.out[start-1].r) {
			start--
		}
		if start+2 < end {
			b.mergeOut(start, end)
			move(b.out, end-2, start)
		}
		if start != 0 {
			b.mergeOut(start-1, end)
		}
	}
	b.swap()
	if s.p.key.script == tag("Thai") && !s.p.found[0] {
		s.privateThai()
	}
}

// Old fonts have marks at other places as characters for private use, of
// Windows or of the Mac.
const (
	thaiNothing = iota
	thaiDown
	thaiLeft
	thaiDownLeft
	thaiNoTail // for the letter, not the mark
)

var thaiPrivate = [...][]struct{ r, win, mac rune }{
	thaiDown: {{0xE48, 0xF70A, 0xF88B}, {0xE49, 0xF70B, 0xF88E}, {0xE4A, 0xF70C, 0xF891}, {0xE4B, 0xF70D, 0xF894},
		{0xE4C, 0xF70E, 0xF897}, {0xE38, 0xF718, 0xF89B}, {0xE39, 0xF719, 0xF89C}, {0xE3A, 0xF71A, 0xF89D}},
	thaiLeft: {{0xE48, 0xF713, 0xF88A}, {0xE49, 0xF714, 0xF88D}, {0xE4A, 0xF715, 0xF890}, {0xE4B, 0xF716, 0xF893},
		{0xE4C, 0xF717, 0xF896}, {0xE31, 0xF710, 0xF884}, {0xE34, 0xF701, 0xF885}, {0xE35, 0xF702, 0xF886},
		{0xE36, 0xF703, 0xF887}, {0xE37, 0xF704, 0xF888}, {0xE47, 0xF712, 0xF889}, {0xE4D, 0xF711, 0xF899}},
	thaiDownLeft: {{0xE48, 0xF705, 0xF88C}, {0xE49, 0xF706, 0xF88F}, {0xE4A, 0xF707, 0xF892}, {0xE4B, 0xF708, 0xF895},
		{0xE4C, 0xF709, 0xF898}},
	thaiNoTail: {{0xE0D, 0xF70F, 0xF89A}, {0xE10, 0xF700, 0xF89E}},
}

func (s *Shaper) privateThai() {
	b, f := &s.b, s.f.font
	private := func(r *rune, action int) {
		for _, m := range thaiPrivate[action] {
			if m.r == *r {
				if f.Glyph(m.win) != 0 {
					*r = m.win
				} else if f.Glyph(m.mac) != 0 {
					*r = m.mac
				}
				return
			}
		}
	}
	type step struct{ action, next uint8 }
	// By what is there already and the kind of mark: a vowel above, one below,
	// or a tone.
	aboves := [4][3]step{
		{{thaiNothing, 3}, {thaiNothing, 0}, {thaiDown, 3}},
		{{thaiLeft, 2}, {thaiNothing, 1}, {thaiDownLeft, 2}},
		{{thaiNothing, 3}, {thaiNothing, 2}, {thaiLeft, 3}},
		{{thaiNothing, 3}, {thaiNothing, 3}, {thaiNothing, 3}},
	}
	belows := [3][3]step{
		{{thaiNothing, 0}, {thaiNothing, 2}, {thaiNothing, 0}},
		{{thaiNothing, 1}, {thaiNoTail, 2}, {thaiNothing, 1}},
		{{thaiNothing, 2}, {thaiDown, 2}, {thaiNothing, 2}},
	}
	above, below, base := uint8(3), uint8(2), 0
	for i := range b.info {
		r, kind := b.info[i].r, 0
		switch {
		case r == 0xE31 || 0xE34 <= r && r <= 0xE37 || r == 0xE47 || r == 0xE4D || r == 0xE4E:
		case 0xE38 <= r && r <= 0xE3A:
			kind = 1
		case 0xE48 <= r && r <= 0xE4C:
			kind = 2
		default:
			base, above, below = i, 3, 2
			switch {
			case r == 0xE1B || r == 0xE1D || r == 0xE1F:
				above, below = 1, 0
			case r == 0xE0D || r == 0xE10:
				above, below = 0, 1
			case r == 0xE0E || r == 0xE0F:
				above, below = 0, 2
			case 0xE01 <= r && r <= 0xE2E:
				above, below = 0, 0
			}
			continue
		}
		up, down := aboves[above][kind], belows[below][kind]
		above, below = up.next, down.next
		action := down.action
		if up.action != thaiNothing {
			action = up.action
		}
		b.unsafe(base, i)
		if action == thaiNoTail {
			private(&b.info[base].r, thaiNoTail)
		} else {
			private(&b.info[i].r, int(action))
		}
	}
}
