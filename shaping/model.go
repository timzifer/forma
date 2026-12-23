package shaping

import (
	"github.com/timzifer/forma/internal/ucd"
)

// When the marks lose their width.
const (
	zeroNone = iota
	zeroEarly
	zeroLate
)

// How the characters are composed and decomposed before the font is asked.
const (
	normNone = iota
	normDecomposed
	normMarks // compose letters with marks, and leave alone what the font has
	normFull  // decompose everything first
)

// A model is what the shaper does for a script beyond the font.
type model struct {
	collect    func(*builder)
	override   func(*builder)
	create     func(*layoutFont, *plan)
	preprocess func(*Shaper)
	decompose  func(rune) (a, b rune, ok bool)
	compose    func(p *plan, a, b rune) (rune, bool)
	masks      func(*Shaper)
	reorder    func(s *Shaper, start, end int) // of marks
	post       func(*Shaper)
	norm       uint8
	zero       uint8
	fallback   bool   // place marks and kern ourselves if the font does not
	gpos       uint32 // the script GPOS must have
}

var (
	defaultModel = model{norm: normMarks, zero: zeroLate, fallback: true}
	dumbModel    = model{norm: normMarks}
	zawgyiModel  = model{}
)

// modelFor picks the model for a script, given the script found in GSUB.
func modelFor(script uint32, horizontal bool, found uint32) *model {
	s := unpack(script)
	general := found == tag("DFLT") || found == tag("latn") || found == 0
	switch s {
	case "Arab", "Syrc":
		if horizontal && (s == "Arab" || found != tag("DFLT")) {
			return &arabicModel
		}
	case "Thai", "Laoo":
		return &thaiModel
	case "Hang":
		return &hangulModel
	case "Hebr":
		return &hebrewModel
	case "Beng", "Deva", "Gujr", "Guru", "Knda", "Mlym", "Orya", "Taml", "Telu":
		if general && found != 0 {
			return &defaultModel
		}
		if found&0xFF == '3' {
			return &useModel
		}
		return &indicModel
	case "Khmr":
		return &khmerModel
	case "Mymr":
		if general && found != 0 || found == tag("mymr") {
			return &defaultModel
		}
		return &myanmarModel
	case "Qaag":
		return &zawgyiModel
	default:
		if usesUSE(s) && !(general && found != 0) {
			return &useModel
		}
	}
	return &defaultModel
}

func unpack(t uint32) string {
	return string([]byte{byte(t >> 24), byte(t >> 16), byte(t >> 8), byte(t)})
}

func usesUSE(s string) bool {
	switch s {
	case "Tibt", "Mong", "Sinh", "Buhd", "Hano", "Tglg", "Tagb", "Limb", "Tale", "Bugi", "Khar", "Sylo", "Tfng",
		"Bali", "Nkoo", "Phag", "Cham", "Kali", "Lepc", "Rjng", "Saur", "Sund", "Egyp", "Java", "Kthi", "Mtei",
		"Lana", "Tavt", "Batk", "Brah", "Mand", "Cakm", "Plrd", "Shrd", "Takr", "Dupl", "Gran", "Khoj", "Sind",
		"Mahj", "Mani", "Modi", "Hmng", "Phlp", "Sidd", "Tirh", "Ahom", "Mult", "Adlm", "Bhks", "Marc", "Newa",
		"Gonm", "Soyo", "Zanb", "Dogr", "Gong", "Rohg", "Maka", "Medf", "Sogo", "Sogd", "Elym", "Nand", "Hmnp",
		"Wcho", "Chrs", "Diak", "Kits", "Yezi", "Cpmn", "Ougr", "Tnsa", "Toto", "Vith", "Kawi", "Nagm", "Gara",
		"Gukh", "Krai", "Onao", "Sunu", "Todr", "Tutg", "Berf", "Sidt", "Tayo", "Tols",
		"Jurc", "Pcun", "Seal":
		return true
	}
	return false
}

func (m *model) composes(p *plan, a, b rune) (rune, bool) {
	if m.compose != nil {
		return m.compose(p, a, b)
	}
	return ucd.Compose(a, b)
}

func (m *model) decomposes(r rune) (a, b rune, ok bool) {
	if m.decompose != nil {
		return m.decompose(r)
	}
	return ucd.Decompose(r)
}

// composeBase composes, but not a vowel that was taken apart.
func composeBase(_ *plan, a, b rune) (rune, bool) {
	if ucd.Lookup(a).Category.Mark() {
		return 0, false
	}
	return ucd.Compose(a, b)
}

// dottedCircles gives a dotted circle to each syllable of a kind that lacks its
// base. It comes after glyphs of a category that are for before the base.
func (s *Shaper) dottedCircles(kind, category uint8, before int, aux uint8) {
	b := &s.b
	if b.has&hasBroken == 0 {
		return
	}
	g := s.f.font.Glyph(0x25CC)
	if g == 0 {
		return
	}
	b.clearOut()
	last := uint8(0)
	for b.idx < len(b.info) {
		syl := b.info[b.idx].syllable
		if last == syl || syl&15 != kind {
			b.next1()
			continue
		}
		last = syl
		at := b.info[b.idx]
		for before >= 0 && b.idx < len(b.info) && b.info[b.idx].syllable == syl && int(b.info[b.idx].cat) == before {
			b.next1()
		}
		b.room(0, 1)
		b.out[b.n] = info{gid: g, cat: category, aux: aux, cluster: at.cluster, mask: at.mask, syllable: syl}
		b.n++
	}
	b.swap()
	s.a.run |= s.a.pages.of(g)
}

// syllable numbers for info.syllable: the kind in the low half.
func syllableSerial(n int) uint8 { return uint8(n%15+1) << 4 }

func move(in []info, from, to int) {
	g := in[from]
	if from < to {
		copy(in[from:to], in[from+1:to+1])
	} else {
		copy(in[to+1:from+1], in[to:from])
	}
	in[to] = g
}
