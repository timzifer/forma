package shaping

import (
	"cmp"
	"slices"
	"sync/atomic"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/ucd"
)

var indicModel = model{
	collect: func(b *builder) {
		b.pause(func(s *Shaper) { s.findSyllables(&indicMachine, indicBrokenCluster) })
		b.enable("locl", perSyllable)
		b.enable("ccmp", perSyllable)
		b.pause((*Shaper).reorderIndic)
		for _, f := range [...]string{"nukt", "akhn", "rphf", "rkrf", "pref", "blwf", "abvf", "half", "pstf", "vatu", "cjct"} {
			flags := uint8(manualJoiners | perSyllable)
			switch f {
			case "nukt", "akhn", "rkrf", "vatu", "cjct":
				flags |= everywhere
			}
			b.add(f, flags, 1)
			b.pause(nil)
		}
		b.pause((*Shaper).finishIndic)
		b.add("init", manualJoiners|perSyllable, 1)
		for _, f := range [...]string{"pres", "abvs", "blws", "psts", "haln"} {
			b.enable(f, manualJoiners|perSyllable)
		}
	},
	override: func(b *builder) {
		b.add("liga", everywhere, 0)
		b.pause(nil)
	},
	create:     newIndicPlan,
	preprocess: (*Shaper).constrainVowels,
	decompose: func(r rune) (rune, rune, bool) {
		switch r {
		case 0x0931, 0x09DC, 0x09DD, 0x0B94:
			return 0, 0, false
		}
		return ucd.Decompose(r)
	},
	compose: func(p *plan, a, b rune) (rune, bool) {
		if a == 0x09AF && b == 0x09BC {
			return 0x09DF, true
		}
		return composeBase(p, a, b)
	},
	masks: (*Shaper).indicCategories,
	norm:  normFull,
	zero:  zeroNone,
}

// How a script writes the letter Ra at the start of a syllable.
const (
	rephImplicit = iota // from Ra, Halant
	rephExplicit        // from Ra, Halant, ZWJ
	rephLogical         // from a character of its own
)

type indicConfig struct {
	script   string
	virama   rune
	reph     uint8 // where it goes
	mode     uint8
	postOnly bool // the feature blwf is only for what follows the base
}

var indicConfigs = [...]indicConfig{
	{"Deva", 0x094D, posBeforePost, rephImplicit, false},
	{"Beng", 0x09CD, posAfterSub, rephImplicit, false},
	{"Guru", 0x0A4D, posBeforeSub, rephImplicit, false},
	{"Gujr", 0x0ACD, posBeforePost, rephImplicit, false},
	{"Orya", 0x0B4D, posAfterMain, rephImplicit, false},
	{"Taml", 0x0BCD, posAfterPost, rephImplicit, false},
	{"Telu", 0x0C4D, posAfterPost, rephExplicit, true},
	{"Knda", 0x0CCD, posAfterPost, rephImplicit, true},
	{"Mlym", 0x0D4D, posAfterMain, rephLogical, false},
}

type indicPlan struct {
	indicConfig
	old    bool // the script tag is the first one, for which other rules hold
	alone  bool
	virama font.GID

	rphf, pref, blwf, pstf, vatu, abvf, half, init uint32

	// Lookups to ask which form a letter has.
	doRphf, doPref, doBlwf, doPstf, doVatu []planLookup
	// The answers, by glyph: the glyph and the position.
	known [256]atomic.Uint32
}

func newIndicPlan(f *layoutFont, p *plan) {
	i := &indicPlan{indicConfig: indicConfig{reph: posBeforePost}}
	name := unpack(p.key.script)
	for _, c := range indicConfigs {
		if c.script == name {
			i.indicConfig = c
			i.old = p.script[0]&0xFF != '2'
			i.virama = f.font.Glyph(c.virama)
		}
	}
	i.alone = !i.old && name != "Mlym"
	i.rphf, i.pref, i.blwf, i.pstf = p.one("rphf"), p.one("pref"), p.one("blwf"), p.one("pstf")
	i.abvf, i.half, i.init = p.one("abvf"), p.one("half"), p.one("init")
	i.doRphf, i.doPref, i.doBlwf = p.stageLookups("rphf"), p.stageLookups("pref"), p.stageLookups("blwf")
	i.doPstf, i.doVatu = p.stageLookups("pstf"), p.stageLookups("vatu")
	p.indic = i
}

const (
	indicConsonants = 1<<indicC | 1<<indicCS | 1<<indicRa | 1<<indicCM | 1<<indicV | 1<<indicPLACEHOLDER | 1<<indicDOTTEDCIRCLE
	indicJoiners    = 1<<indicZWJ | 1<<indicZWNJ
	indicMatras     = 1<<indicM | 1<<indicMPst
)

func (g *info) consonant() bool { return g.is(indicConsonants) }
func (g *info) joiner() bool    { return g.is(indicJoiners) }
func (g *info) halant() bool    { return g.is(1 << indicH) }
func (g *info) matra() bool     { return 1<<g.cat&uint64(indicMatras) != 0 }

// position asks the font for the place of a consonant after a halant. Fonts
// have the two in either order, whatever the specification says.
func (p *indicPlan) position(f *layoutFont, g font.GID) uint8 {
	slot := &p.known[g&255]
	if v := slot.Load(); v != 0 && font.GID(v>>8) == g {
		return uint8(v)
	}
	forms := func(ls []planLookup) bool {
		return f.wouldAny(ls, p.alone, p.virama, g) || f.wouldAny(ls, p.alone, g, p.virama)
	}
	pos := uint8(posBaseC)
	if forms(p.doBlwf) || forms(p.doVatu) {
		pos = posBelowC
	} else if forms(p.doPstf) || forms(p.doPref) {
		pos = posPostC
	}
	slot.Store(uint32(g)<<8 | uint32(pos))
	return pos
}

func (s *Shaper) reorderIndic() {
	b, p := &s.b, s.p.indic
	if p.virama != 0 {
		for i := range b.info {
			if g := &b.info[i]; g.aux == posBaseC {
				g.aux = p.position(s.f, g.gid)
			}
		}
	}
	s.dottedCircles(indicBrokenCluster, indicDOTTEDCIRCLE, indicRepha, posEnd)
	for i := 0; i < len(b.info); {
		j := b.syllableEnd(i)
		switch b.info[i].syllable & 15 {
		case indicVowelSyllable, indicConsonantSyllable, indicBrokenCluster, indicStandaloneCluster:
			s.reorderIndicSyllable(i, j)
		}
		i = j
	}
}

// indicBase finds the consonant that the others stand around, and whether the
// syllable starts with a reph.
func (s *Shaper) indicBase(start, end int) (base int, reph bool) {
	p, in := s.p.indic, s.b.info
	base = end
	limit := start
	if p.rphf != 0 && start+3 <= end &&
		(p.mode == rephImplicit && !in[start+2].joiner() || p.mode == rephExplicit && in[start+2].cat == indicZWJ) {
		a, h := in[start].gid, in[start+1].gid
		if s.f.wouldAny(p.doRphf, p.alone, a, h) ||
			p.mode == rephExplicit && s.f.wouldAny(p.doRphf, p.alone, a, h, in[start+2].gid) {
			limit += 2
			reph = true
		}
	} else if p.mode == rephLogical && in[start].cat == indicRepha {
		limit++
		reph = true
	}
	if reph {
		for limit < end && in[limit].joiner() {
			limit++
		}
		base = start
	}
	// From the end, look for a consonant that has no form for after the base.
	below := false
	for i := end - 1; i >= limit; i-- {
		g := &in[i]
		if g.consonant() {
			base = i
			if g.aux != posBelowC && (g.aux != posPostC || below) {
				break
			}
			below = below || g.aux == posBelowC
		} else if start < i && g.cat == indicZWJ && in[i-1].cat == indicH {
			// This asks for a half form.
			break
		}
	}
	if reph && base == start && limit-base <= 2 {
		reph = false
	}
	return base, reph
}

func (s *Shaper) reorderIndicSyllable(start, end int) {
	b, p, in := &s.b, s.p.indic, s.b.info
	if p.script == "Knda" && start+3 <= end && in[start].is(1<<indicRa) && in[start+1].halant() && in[start+2].is(1<<indicZWJ) {
		// Old text has the joiner after the halant.
		b.merge(start+1, start+3)
		in[start+1], in[start+2] = in[start+2], in[start+1]
	}
	base, reph := s.indicBase(start, end)
	for i := start; i < base; i++ {
		in[i].aux = min(posPreC, in[i].aux)
	}
	if base < end {
		in[base].aux = posBaseC
	}
	if reph {
		in[start].aux = posReph
	}
	if p.old {
		// The first halant after the base goes behind the last consonant.
		single := p.script == "Knda"
		for i := base + 1; i < end; i++ {
			if in[i].cat != indicH {
				continue
			}
			j := end - 1
			for j > i && !in[j].consonant() && !(single && in[j].cat == indicH) {
				j--
			}
			if in[j].cat != indicH && j > i {
				move(in, i, j)
			}
			break
		}
	}

	// Marks move with what they are on.
	last := uint8(posStart)
	for i := start; i < end; i++ {
		g := &in[i]
		if 1<<g.cat&uint64(indicJoiners|1<<indicN|1<<indicRS|1<<indicCM|1<<indicH) != 0 {
			g.aux = last
			if g.cat == indicH && last == posPreM {
				// But not the halant with a vowel that goes to the left.
				for j := i; j > start; j-- {
					if in[j-1].aux != posPreM {
						g.aux = in[j-1].aux
						break
					}
				}
			}
		} else if g.aux != posSMVD {
			if g.cat == indicMPst && i > start && in[i-1].cat == indicSM {
				in[i-1].aux = g.aux
			}
			last = g.aux
		}
	}
	// A consonant after the base owns what is before it.
	prev := base
	for i := base + 1; i < end; i++ {
		if in[i].consonant() {
			for j := prev + 1; j < i; j++ {
				if in[j].aux < posSMVD {
					in[j].aux = in[i].aux
				}
			}
			prev = i
		} else if in[i].matra() {
			prev = i
		}
	}
	base = s.sortIndic(start, end)
	s.maskIndic(start, base, end)
}

// sortIndic puts the glyphs in the order of their positions and returns where
// the base is now. For a while info.syllable is where a glyph was.
func (s *Shaper) sortIndic(start, end int) (base int) {
	b, in := &s.b, s.b.info
	syllable := in[start].syllable
	for i := start; i < end; i++ {
		in[i].syllable = uint8(i - start)
	}
	slices.SortStableFunc(in[start:end], func(a, b info) int { return cmp.Compare(a.aux, b.aux) })
	flipMatras(in[start:end], indicMatras)
	base = start
	for base < end && in[base].aux != posBaseC {
		base++
	}
	if s.p.indic.old || end-start > 127 {
		b.merge(base, end)
	} else {
		// Merge what changed places.
		for i := base; i < end; i++ {
			if in[i].syllable == 255 {
				continue
			}
			lo, hi := i, i
			for j := start + int(in[i].syllable); j != i; {
				lo, hi = min(lo, j), max(hi, j)
				next := start + int(in[j].syllable)
				in[j].syllable = 255
				j = next
			}
			b.merge(max(base, lo), hi+1)
		}
	}
	for i := start; i < end; i++ {
		in[i].syllable = syllable
	}
	return base
}

func (s *Shaper) maskIndic(start, base, end int) {
	p, in := s.p.indic, s.b.info
	for i := start; i < end && in[i].aux == posReph; i++ {
		in[i].mask |= p.rphf
	}
	m := p.half
	if !p.old && !p.postOnly {
		m |= p.blwf
	}
	for i := start; i < base; i++ {
		in[i].mask |= m
	}
	for i := base + 1; i < end; i++ {
		in[i].mask |= p.blwf | p.abvf | p.pstf
	}
	if p.old && p.script == "Deva" {
		// Ra may be below half forms too, but not if a joiner asks for its own.
		for i := start; i+1 < base; i++ {
			if in[i].cat == indicRa && in[i+1].cat == indicH && (i+2 == base || in[i+2].cat != indicZWJ) {
				in[i].mask |= p.blwf
				in[i+1].mask |= p.blwf
			}
		}
	}
	if p.pref != 0 && base+2 < end {
		for i := base + 1; i+1 < end; i++ {
			if s.f.wouldAny(p.doPref, p.alone, in[i].gid, in[i+1].gid) {
				in[i].mask |= p.pref
				in[i+1].mask |= p.pref
				break
			}
		}
	}
	for i := start + 1; i < end; i++ {
		if in[i].is(1 << indicZWNJ) {
			// It forbids half forms.
			for j := i - 1; ; j-- {
				in[j].mask &^= p.half
				if j <= start || in[j].consonant() {
					break
				}
			}
		}
	}
}

func (s *Shaper) finishIndic() {
	b := &s.b
	for i := 0; i < len(b.info); {
		j := b.syllableEnd(i)
		s.finishIndicSyllable(i, j)
		i = j
	}
}

// indicBaseAgain finds the base after the basic features. It also reports
// whether a letter was made to go before it.
func (s *Shaper) indicBaseAgain(start, end int) (base int, pref bool) {
	p, in := s.p.indic, s.b.info
	pref = p.pref != 0
	base = start
	for base < end && in[base].aux < posBaseC {
		base++
	}
	if base < end {
		if pref {
			for i := base + 1; i < end; i++ {
				if in[i].mask&p.pref == 0 {
					continue
				}
				if !(in[i].substituted() && in[i].ligatedOnly()) {
					// It could have been one, but the font did nothing, so the base is here.
					for base = i; base < end && in[base].halant(); {
						base++
					}
					if base < end {
						in[base].aux = posBaseC
					}
					pref = false
				}
				break
			}
		}
		if p.script == "Mlym" {
			for i := base + 1; i < end; i++ {
				for i < end && in[i].joiner() {
					i++
				}
				if i == end || !in[i].halant() {
					break
				}
				i++
				for i < end && in[i].joiner() {
					i++
				}
				if i < end && in[i].consonant() && in[i].aux == posBelowC {
					base = i
					in[base].aux = posBaseC
				}
			}
		}
		if start < base && (base == end || in[base].aux > posBaseC) {
			base--
		}
	}
	if base == end && start < base && in[base-1].is(1<<indicZWJ) {
		base--
	}
	if base < end {
		for start < base && in[base].is(1<<indicN|1<<indicH) {
			base--
		}
	}
	return base, pref
}

func (s *Shaper) finishIndicSyllable(start, end int) {
	b, p, in := &s.b, s.p.indic, s.b.info
	if p.virama != 0 {
		for i := start; i < end; i++ {
			if g := &in[i]; g.gid == p.virama && g.ligated() && g.multiplied() {
				g.cat = indicH
				g.props &^= propLigated | propMultiplied
			}
		}
	}
	base, pref := s.indicBaseAgain(start, end)
	halves := p.script != "Mlym" && p.script != "Taml"

	// The vowel on the left goes after the last halant that is still there.
	if start+1 < end && start < base {
		to := base - 1
		if base == end {
			to--
		}
		if halves {
			for {
				for to > start && !in[to].is(indicMatras|1<<indicH) {
					to--
				}
				if !in[to].halant() || in[to].aux == posPreM {
					to = start
				} else if to+1 < end && in[to+1].cat == indicZWJ && to > start {
					to--
					continue
				}
				break
			}
		}
		if start < to && in[to].aux != posPreM {
			for i := to; i > start; i-- {
				if in[i-1].aux != posPreM {
					continue
				}
				if i-1 < base && base <= to {
					base--
				}
				move(in, i-1, to)
				b.merge(to, min(end, base+1))
				to--
			}
		} else {
			for i := start; i < base; i++ {
				if in[i].aux == posPreM {
					b.merge(i, min(end, base+1))
					break
				}
			}
		}
	}

	// The reph goes to its place if the font made one.
	if start+1 < end && in[start].aux == posReph && (in[start].cat == indicRepha) != in[start].ligatedOnly() {
		to := s.rephPlace(start, base, end)
		b.merge(start, to+1)
		move(in, start, to)
		if start < base && base <= to {
			base--
		}
	}

	if pref && base+1 < end {
		for i := base + 1; i < end; i++ {
			if in[i].mask&p.pref == 0 {
				continue
			}
			if in[i].ligatedOnly() {
				to := base
				if halves {
					for to > start && !in[to-1].is(indicMatras|1<<indicH) {
						to--
					}
				}
				if to > start && in[to-1].halant() && to < end && in[to].joiner() {
					to++
				}
				b.merge(to, i+1)
				move(in, i, to)
			}
			break
		}
	}

	if in[start].aux == posPreM {
		if start == 0 || !wordCategory(in[start-1].category()) {
			in[start].mask |= p.init
		} else {
			b.unsafe(start-1, start+1)
		}
	}
}

// wordCategory reports whether a vowel after such a character is not at the
// start of a word.
func wordCategory(c ucd.Category) bool {
	switch c {
	case ucd.Cf, ucd.Cn, ucd.Co, ucd.Cs, ucd.Ll, ucd.Lm, ucd.Lo, ucd.Lt, ucd.Lu, ucd.Mc, ucd.Me, ucd.Mn:
		return true
	}
	return false
}

func (s *Shaper) rephPlace(start, base, end int) int {
	p, in := s.p.indic, s.b.info
	// After the first halant that is still there, whatever the script.
	to := start + 1
	for to < base && !in[to].halant() {
		to++
	}
	if to < base {
		if to+1 < base && in[to+1].joiner() {
			to++
		}
		return to
	}
	switch p.reph {
	case posAfterMain:
		for to = base; to+1 < end && in[to+1].aux <= posAfterMain; {
			to++
		}
		if to < end {
			return to
		}
	case posAfterSub:
		for to = base; to+1 < end && 1<<in[to+1].aux&(1<<posPostC|1<<posAfterPost|1<<posSMVD) == 0; {
			to++
		}
		if to < end {
			return to
		}
	}
	to = end - 1
	for to > start && in[to].aux == posSMVD {
		to--
	}
	if in[to].halant() {
		// Not after the halant of a vowel, so that it can be on the vowel.
		for i := base + 1; i < to; i++ {
			if in[i].matra() {
				to--
			}
		}
	}
	return to
}
