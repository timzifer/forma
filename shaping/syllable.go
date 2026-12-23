package shaping

import "github.com/timzifer/forma/font"

//go:generate go run ./gen

// categories is what the shapers of scripts with syllables know of a character.
type categories struct {
	indic uint8 // for Indic scripts, Khmer and Myanmar
	pos   uint8
	use   uint8
	first bool // of invalidVowels
}

func categoriesOf(r rune) *categories {
	if uint32(r) < 0x20000 {
		return &categoryRecords[categoryBlocks[int(categoryIndex[r>>6])<<6|int(r&63)]]
	}
	switch {
	case 0xE0100 <= r && r <= 0xE01EF:
		return &categories{0, posEnd, useCGJ, false}
	case 0xE0000 <= r && r <= 0xE0FFF:
		return &categories{0, posEnd, useWJ, false}
	}
	return &categories{0, posEnd, useO, false}
}

// A machine finds syllables. State 0 is the end and state 1 the start.
type machine struct {
	width  int
	column string // of a category
	accept string // the kind of syllable plus one, for each state
	next   string
}

const (
	skipped  = 0x80 // in info.cat: the machine does not see the glyph
	maxAhead = 64   // glyphs that a machine reads to find a longer syllable
)

// findSyllables numbers the syllables. One is not to be broken.
func (s *Shaper) findSyllables(m *machine, broken uint8) {
	b := &s.b
	in := b.info
	i := 0
	for i < len(in) && in[i].cat&skipped != 0 {
		in[i].syllable = 0
		i++
	}
	for serial := 0; i < len(in); serial++ {
		state, kind, end := 1, uint8(0), i+1
		for j := i; j < len(in) && j-end < maxAhead; j++ {
			c := in[j].cat
			if c&skipped != 0 {
				continue
			}
			state = int(m.next[state*m.width+int(m.column[c])])
			if state == 0 {
				break
			}
			if a := m.accept[state]; a != 0 {
				kind, end = a-1, j+1
			}
		}
		for end < len(in) && in[end].cat&skipped != 0 {
			end++
		}
		if kind == broken {
			b.has |= hasBroken
		}
		v := syllableSerial(serial) | kind
		for j := i; j < end; j++ {
			in[j].syllable = v
		}
		b.unsafe(i, end)
		i = end
	}
}

// constrainVowels puts a dotted circle between vowels that would look like
// another vowel.
func (s *Shaper) constrainVowels() {
	b := &s.b
	b.clearOut()
	for b.idx+1 < len(b.info) {
		r := b.info[b.idx].r
		n := 0
		if categoriesOf(r).first {
			n = b.invalid()
		}
		if n == 0 {
			b.next1()
			continue
		}
		b.next(n)
		g := b.insert()
		g.r = 0x25CC
		b.setUni(g)
		b.next1()
	}
	b.swap()
}

// invalid returns after how many characters a dotted circle is to be.
func (b *buffer) invalid() int {
	r := [3]rune{b.info[b.idx].r, b.info[b.idx+1].r}
	if b.idx+2 < len(b.info) {
		r[2] = b.info[b.idx+2].r
	}
	lo, hi := 0, len(invalidVowels)
	for lo < hi {
		if m := (lo + hi) / 2; invalidVowels[m][0] < r[0] {
			lo = m + 1
		} else {
			hi = m
		}
	}
	for ; lo < len(invalidVowels) && invalidVowels[lo][0] == r[0]; lo++ {
		if v := &invalidVowels[lo]; v[1] == r[1] {
			if v[2] == 0 {
				return 1
			} else if v[2] == r[2] {
				return 2
			}
		}
	}
	return 0
}

// is reports whether the category of a glyph is one of a set. A ligature is
// nothing.
func (g *info) is(set uint64) bool { return !g.ligated() && 1<<g.cat&set != 0 }

func (s *Shaper) indicCategories() {
	in := s.b.info
	for i := range in {
		c := categoriesOf(in[i].r)
		in[i].cat, in[i].aux = c.indic, c.pos
	}
}

// would reports whether one of the lookups of a stage changes these glyphs.
func (f *layoutFont) wouldAny(ls []planLookup, alone bool, gs ...font.GID) bool {
	for i := range ls {
		if f.would(ls[i].l, gs, alone) {
			return true
		}
	}
	return false
}
