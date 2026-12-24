package shaping

import (
	"math/bits"
	"sync"
	"sync/atomic"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/be"
)

// Limits on what a font can make us do.
const (
	maxNesting    = 6
	maxContext    = 64
	maxSubtables  = 1024
	maxDecoded    = 4 << 20 // bytes of tables decoded for speed, for a font
	maxPlans      = 64      // of a font
	maxExtensions = 1 << 14
)

// A coverage maps some glyphs to the numbers from 0 on.
type coverage struct {
	d     be.Data
	first int
	dense []uint16 // number plus one, or zero
}

func (c *coverage) index(g font.GID) int {
	if c.dense != nil {
		if i := uint(int(g) - c.first); i < uint(len(c.dense)) {
			return int(c.dense[i]) - 1
		}
		return -1
	}
	return coverageIndex(c.d, g)
}

func coverageIndex(d be.Data, g font.GID) int {
	switch d.U16(0) {
	case 1:
		lo, hi := 0, d.Count(2, 4, 2)
		for lo < hi {
			m := int(uint(lo+hi) >> 1)
			if v := d.U16(4 + 2*m); v < int(g) {
				lo = m + 1
			} else if v > int(g) {
				hi = m
			} else {
				return m
			}
		}
	case 2:
		lo, hi := 0, d.Count(2, 4, 6)
		for lo < hi {
			m := int(uint(lo+hi) >> 1)
			if e := 4 + 6*m; d.U16(e+2) < int(g) {
				lo = m + 1
			} else if d.U16(e) > int(g) {
				hi = m
			} else {
				return (d.U16(e+4) + int(g) - d.U16(e)) & 0xFFFF
			}
		}
	}
	return -1
}

// each calls f for the glyphs of a coverage, or of the classes above zero in a
// class definition, with their numbers.
func eachCovered(d be.Data, f func(first, last, index int)) {
	switch d.U16(0) {
	case 1:
		for i := range d.Count(2, 4, 2) {
			g := d.U16(4 + 2*i)
			f(g, g, i)
		}
	case 2:
		for i := range d.Count(2, 4, 6) {
			if a, b := d.U16(4+6*i), d.U16(6+6*i); a <= b {
				f(a, b, d.U16(8+6*i))
			}
		}
	}
}

// A classDef puts glyphs into classes.
type classDef struct {
	d     be.Data
	first int
	dense []uint8
}

func (c *classDef) class(g font.GID) int {
	if c.dense != nil {
		if i := uint(int(g) - c.first); i < uint(len(c.dense)) {
			return int(c.dense[i])
		}
		return 0
	}
	return classOf(c.d, g)
}

func classOf(d be.Data, g font.GID) int {
	switch d.U16(0) {
	case 1:
		if i := int(g) - d.U16(2); i >= 0 && i < d.U16(4) {
			return d.U16(6 + 2*i)
		}
	case 2:
		lo, hi := 0, d.Count(2, 4, 6)
		for lo < hi {
			m := int(uint(lo+hi) >> 1)
			if e := 4 + 6*m; d.U16(e+2) < int(g) {
				lo = m + 1
			} else if d.U16(e) > int(g) {
				hi = m
			} else {
				return d.U16(e + 4)
			}
		}
	}
	return 0
}

func eachClass(d be.Data, f func(first, last, class int)) {
	switch d.U16(0) {
	case 1:
		at := d.U16(2)
		for i := range d.Count(4, 6, 2) {
			f(at+i, at+i, d.U16(6+2*i))
		}
	case 2:
		eachCovered(d, f)
	}
}

// layoutFont is what the shaper keeps of a font.
type layoutFont struct {
	font    *font.Font
	upem    int32
	left    atomic.Int64 // bytes that may still be decoded
	gsub    table
	gpos    table
	classes []uint16 // properties by glyph, from GDEF; nil without classes
	sets    []coverage
	store   font.VarStore
	hasVar  bool
	kern    kernTable
	aat     aatTables

	mu    sync.Mutex
	plans atomic.Pointer[[]*plan]
}

func layoutOf(f *font.Font) *layoutFont {
	return f.Attachment(func() any { return newLayout(f) }).(*layoutFont)
}

func newLayout(f *font.Font) *layoutFont {
	l := &layoutFont{font: f, upem: int32(f.UnitsPerEm())}
	l.left.Store(maxDecoded)
	l.gsub.init(l, f.Table("GSUB"), false)
	l.gpos.init(l, f.Table("GPOS"), true)
	l.readGDEF(f.Table("GDEF"))
	l.kern.init(f.Table("kern"))
	l.aat.init(l)
	l.plans.Store(new([]*plan))
	return l
}

func (l *layoutFont) readGDEF(d be.Data) {
	if d.U16(0) != 1 || badGDEF(len(d), len(l.gsub.d), len(l.gpos.d)) {
		return
	}
	if c := d.At16(4); c != nil {
		l.classes = make([]uint16, l.font.NumGlyphs())
		eachClass(c, func(a, b, class int) {
			v := uint16(0)
			switch class {
			case 1:
				v = propBase
			case 2:
				v = propLigature
			case 3:
				v = propMark
			}
			for ; a <= b && a < len(l.classes); a++ {
				l.classes[a] = v
			}
		})
		eachClass(d.At16(10), func(a, b, class int) {
			for ; a <= b && a < len(l.classes); a++ {
				if l.classes[a] == propMark {
					l.classes[a] |= uint16(class&0xFF) << 8
				}
			}
		})
	}
	if d.U16(2) >= 2 {
		if s := d.At16(12); s.U16(0) == 1 {
			for i := range s.Count(2, 4, 4) {
				l.sets = append(l.sets, l.coverage(s.At32(4+4*i)))
			}
		}
	}
	if d.U16(2) >= 3 && l.font.Coords() != nil {
		if v := d.At32(14); v != nil {
			l.store, l.hasVar = l.font.VarStore(v), true
		}
	}
}

// badGDEF knows versions of Times New Roman, Tahoma and others, whose GDEF puts
// letters among the marks, by the sizes of their tables.
func badGDEF(gdef, gsub, gpos int) bool {
	switch [3]int{gdef, gsub, gpos} {
	case [3]int{442, 2874, 42038}, [3]int{430, 2874, 40662}, [3]int{442, 2874, 39116},
		[3]int{430, 2874, 39374}, [3]int{490, 3046, 41638}, [3]int{478, 3046, 41902},
		[3]int{898, 12554, 46470}, [3]int{910, 12566, 47732}, [3]int{928, 23298, 59332},
		[3]int{940, 23310, 60732}, [3]int{964, 23836, 60072}, [3]int{976, 23832, 61456},
		[3]int{994, 24474, 60336}, [3]int{1006, 24470, 61740}, [3]int{1006, 24576, 61346},
		[3]int{1018, 24572, 62828}, [3]int{1006, 24576, 61352}, [3]int{1018, 24572, 62834},
		[3]int{832, 7324, 47162}, [3]int{844, 7302, 45474}, [3]int{180, 13054, 7254},
		[3]int{192, 12638, 7254}, [3]int{192, 12690, 7254}, [3]int{188, 248, 3852},
		[3]int{188, 264, 3426}, [3]int{1058, 47032, 11818}, [3]int{1046, 47030, 12600},
		[3]int{1058, 71796, 16770}, [3]int{1046, 71790, 17862}, [3]int{1046, 71788, 17112},
		[3]int{1058, 71794, 17514}, [3]int{1330, 109904, 57938}, [3]int{1330, 109904, 58972},
		[3]int{1004, 59092, 14836}, [3]int{588, 5078, 14418}, [3]int{588, 5078, 14238},
		[3]int{894, 17162, 33960}, [3]int{894, 17154, 34472}, [3]int{816, 7868, 17052},
		[3]int{816, 7868, 17138}:
		return true
	}
	return false
}

func (l *layoutFont) glyphProps(g font.GID) uint16 {
	if int(g) < len(l.classes) {
		return l.classes[g]
	}
	return 0
}

// take asks for bytes to decode a table into.
func (l *layoutFont) take(n int) bool { return l.left.Add(-int64(n)) >= 0 }

func (l *layoutFont) coverage(d be.Data) coverage {
	c := coverage{d: d}
	lo, hi, n := 1<<16, -1, 0
	eachCovered(d, func(a, b, _ int) { lo, hi, n = min(lo, a), max(hi, b), n+1 })
	if span := hi - lo + 1; n > 0 && (span <= 256 || span <= 64*n) && l.take(2*span) {
		c.first, c.dense = lo, make([]uint16, span)
		eachCovered(d, func(a, b, i int) {
			for g := a; g <= b; g++ {
				if at := &c.dense[g-lo]; *at == 0 {
					*at = uint16(i + 1)
				}
				i++
			}
		})
	}
	return c
}

func (l *layoutFont) classDef(d be.Data) classDef {
	c := classDef{d: d}
	lo, hi, n, top := 1<<16, -1, 0, 0
	eachClass(d, func(a, b, k int) {
		if k != 0 {
			lo, hi, n, top = min(lo, a), max(hi, b), n+1, max(top, k)
		}
	})
	if span := hi - lo + 1; n > 0 && top < 256 && (span <= 512 || span <= 128*n) && l.take(span) {
		c.first, c.dense = lo, make([]uint8, span)
		eachClass(d, func(a, b, k int) {
			for g := a; g <= b && k != 0; g++ {
				if g >= lo && g <= hi {
					c.dense[g-lo] = uint8(k)
				}
			}
		})
	}
	return c
}

// A table is GSUB or GPOS.
type table struct {
	d       be.Data
	pos     bool
	vars    int // the FeatureVariationRecord that holds, or -1
	lookups []atomic.Pointer[lookup]
	owner   *layoutFont
}

func (t *table) init(l *layoutFont, d be.Data, pos bool) {
	t.owner, t.pos, t.vars = l, pos, -1
	if d.U16(0) != 1 {
		return
	}
	t.d = d
	list := d.At16(8)
	t.lookups = make([]atomic.Pointer[lookup], list.Count(0, 2, 2))
	if d.U16(2) >= 1 {
		t.vars = findVariation(d.At32(10), l.font.Coords())
	}
}

// findVariation returns the first record whose conditions hold.
func findVariation(d be.Data, coords []int16) int {
	if d.U16(0) != 1 {
		return -1
	}
	n := min(int(d.U32(4)), (len(d)-8)/8)
records:
	for i := range max(n, 0) {
		set := d.At32(8 + 8*i)
		for j := range set.Count(0, 2, 4) {
			c := set.At32(2 + 4*j)
			v := 0
			if axis := c.U16(2); axis < len(coords) {
				v = int(coords[axis])
			}
			if c.U16(0) != 1 || v < c.I16(4) || v > c.I16(6) {
				continue records
			}
		}
		return i
	}
	return -1
}

func tag(s string) uint32 {
	return uint32(s[0])<<24 | uint32(s[1])<<16 | uint32(s[2])<<8 | uint32(s[3])
}

// find looks for a tag in a list of records of a tag and an offset.
func find(list be.Data, at int, want uint32) int {
	for i := range list.Count(at, at+2, 6) {
		if list.U32(at+2+6*i) == want {
			return i
		}
	}
	return -1
}

// script picks the table of the first of tags that the font has, or a default.
func (t *table) script(tags []uint32) (script be.Data, chosen uint32, found bool) {
	list := t.d.At16(4)
	for _, w := range tags {
		if i := find(list, 0, w); i >= 0 {
			return list.At16(6 + 6*i), w, true
		}
	}
	for _, w := range [...]uint32{tag("DFLT"), tag("dflt"), tag("latn")} {
		if i := find(list, 0, w); i >= 0 {
			return list.At16(6 + 6*i), w, false
		}
	}
	return nil, 0, false
}

// language picks the rules of the first of tags that a script has, or its own.
func language(script be.Data, tags []uint32) be.Data {
	for _, w := range tags {
		if i := find(script, 2, w); i >= 0 {
			return script.At16(8 + 6*i)
		}
	}
	if i := find(script, 2, tag("dflt")); i >= 0 {
		return script.At16(8 + 6*i)
	}
	return script.At16(0)
}

const none = -1

// feature returns the number of a feature in the rules of a language.
func (t *table) feature(lang be.Data, want uint32) int {
	list := t.d.At16(6)
	for i := range lang.Count(4, 6, 2) {
		if f := lang.U16(6 + 2*i); f < list.U16(0) && list.U32(2+6*f) == want {
			return f
		}
	}
	return none
}

func (t *table) required(lang be.Data) (feature int, name uint32) {
	list := t.d.At16(6)
	if f := lang.U16(2); lang != nil && f < list.U16(0) {
		return f, list.U32(2 + 6*f)
	}
	return none, 0
}

// featureLookups calls f with the lookups of a feature.
func (t *table) featureLookups(feature int, f func(int)) {
	d := t.d.At16(6)
	d = d.At16(6 + 6*feature)
	if t.vars >= 0 {
		v := t.d.At32(10)
		s := v.At32(12 + 8*t.vars)
		for i := range s.Count(4, 6, 6) {
			if s.U16(6+6*i) == feature {
				d = s.At32(8 + 6*i)
				break
			}
		}
	}
	for i := range d.Count(2, 4, 2) {
		if n := d.U16(4 + 2*i); n < len(t.lookups) {
			f(n)
		}
	}
}

// A lookup is a list of rules, the first of which that fits is applied.
type lookup struct {
	props   uint32 // flags, and in the high half the mark filtering set
	reverse bool
	subs    []subtable
	pairs   *pairCache // for one that only changes the advance of the first glyph
}

type subtable struct {
	kind   uint8
	format uint8
	size1  uint8 // of value records, in bytes
	size2  uint8
	v1, v2 uint16
	n      int // of what is counted
	n2     int
	at     int
	at2    int
	d      be.Data
	cov    coverage // which glyphs it can start with
	cov2   coverage
	class1 classDef // backtrack of chains, first glyph of pairs
	class2 classDef // input, second glyph of pairs
	class3 classDef // lookahead
	covs   []coverage
	nb, ni int    // how many of covs are for backtrack and input
	starts digest // of cov
	second digest // of ligatures
}

// A digest says quickly for most glyphs that they are not in a set.
type digest [2]uint64

func (s *digest) add(g int) {
	s[0] |= 1 << (g & 63)
	s[1] |= 1 << (g >> 6 & 63)
}

// addRange adds the glyphs from a to b, which are in order.
func (s *digest) addRange(a, b int) {
	for g := a; g <= min(b, a+63); g++ {
		s[0] |= 1 << (g & 63)
	}
	for g := a >> 6; g <= min(b>>6, a>>6+63); g++ {
		s[1] |= 1 << (g & 63)
	}
}

func (s *digest) maybe(g font.GID) bool {
	return s[0]>>(g&63)&(s[1]>>(g>>6&63))&1 != 0
}

// seconds collects the second glyphs of ligatures in n sets.
func seconds(d be.Data, n int) (s digest) {
	left := 1 << 16
	for i := range n {
		set := d.At16(6 + 2*i)
		for j := range set.Count(0, 2, 2) {
			l := set.At16(2 + 2*j)
			if left--; left < 0 || l.U16(2) == 1 {
				return digest{1<<64 - 1, 1<<64 - 1}
			}
			s.add(l.U16(4))
		}
	}
	return s
}

// Kinds of subtables.
const (
	subSingle = iota + 1
	subMultiple
	subAlternate
	subLigature
	subContext
	subChain
	_
	subReverse
	posSingle
	posPair
	posCursive
	posMarkBase
	posMarkLig
	posMarkMark
	posContext
	posChain
)

const (
	flagRTL        = 1 << 0
	flagBase       = 1 << 1
	flagLigature   = 1 << 2
	flagMarks      = 1 << 3
	flagSet        = 1 << 4
	flagAttachment = 0xFF00
	flagIgnore     = flagBase | flagLigature | flagMarks
)

// lookup returns a lookup, decoded when it is used first.
func (t *table) lookup(i int) *lookup {
	if i >= len(t.lookups) {
		return nil
	}
	if l := t.lookups[i].Load(); l != nil {
		return l
	}
	list := t.d.At16(8)
	l := t.owner.decode(list.At16(2+2*i), t.pos)
	if !t.lookups[i].CompareAndSwap(nil, l) {
		return t.lookups[i].Load()
	}
	return l
}

func (f *layoutFont) decode(d be.Data, pos bool) *lookup {
	l := &lookup{props: uint32(d.U16(2))}
	kind := d.U16(0)
	n := min(d.Count(4, 6, 2), maxSubtables)
	if l.props&flagSet != 0 {
		l.props |= uint32(d.U16(6+2*d.U16(4))) << 16
	}
	ext := 7
	if pos {
		ext = 9
	}
	for i := range n {
		s, k := d.At16(6+2*i), kind
		if k == ext {
			k, s = s.U16(2), s.At32(4)
		}
		if s == nil || k < 1 || k > 8 || k == ext {
			continue
		}
		if pos {
			k += 8
		}
		l.reverse = l.reverse || k == subReverse
		if st, ok := f.subtable(s, k); ok {
			l.subs = append(l.subs, st)
		}
	}
	if l.kerns() && f.take(pairCacheSize*8) {
		l.pairs = new(pairCache)
	}
	return l
}

func (f *layoutFont) subtable(d be.Data, kind int) (s subtable, ok bool) {
	format := d.U16(0)
	s = subtable{kind: uint8(kind), format: uint8(format), d: d}
	top := 3
	switch kind {
	case subSingle, posSingle, posPair:
		top = 2
	case subMultiple, subAlternate, subLigature, subReverse, posCursive, posMarkBase, posMarkLig, posMarkMark:
		top = 1
	}
	if format < 1 || format > top {
		return s, false
	}
	switch kind {
	case posContext:
		s.kind = subContext
	case posChain:
		s.kind = subChain
	}
	if format != 3 {
		s.cov = f.coverage(d.At16(2))
	}
	switch s.kind {
	case subSingle:
		s.n = d.Count(4, 6, 2)
		s.at = d.I16(4)
	case subMultiple, subAlternate:
		s.n = d.Count(4, 6, 2)
	case subLigature:
		s.n = d.Count(4, 6, 2)
		s.second = seconds(d, s.n)
	case subContext:
		switch format {
		case 1:
			s.n = d.Count(4, 6, 2)
		case 2:
			s.class2 = f.classDef(d.At16(4))
			s.n = d.Count(6, 8, 2)
		case 3:
			s.ni = d.Count(2, 6, 2)
			s.n = d.U16(4)
			s.at = 6 + 2*s.ni
			s.covs = f.coverages(nil, d, 6, s.ni)
		}
	case subChain:
		switch format {
		case 1:
			s.n = d.Count(4, 6, 2)
		case 2:
			s.class1 = f.classDef(d.At16(4))
			s.class2 = f.classDef(d.At16(6))
			s.class3 = f.classDef(d.At16(8))
			s.n = d.Count(10, 12, 2)
		case 3:
			s.nb = d.Count(2, 4, 2)
			s.covs = f.coverages(nil, d, 4, s.nb)
			at := 4 + 2*s.nb
			s.ni = d.Count(at, at+2, 2)
			s.covs = f.coverages(s.covs, d, at+2, s.ni)
			at += 2 + 2*s.ni
			nl := d.Count(at, at+2, 2)
			s.covs = f.coverages(s.covs, d, at+2, nl)
			at += 2 + 2*nl
			s.n, s.at = d.U16(at), at+2
		}
	case subReverse:
		s.nb = d.Count(4, 6, 2)
		s.covs = f.coverages(nil, d, 6, s.nb)
		at := 6 + 2*s.nb
		nl := d.Count(at, at+2, 2)
		s.covs = f.coverages(s.covs, d, at+2, nl)
		at += 2 + 2*nl
		s.n, s.at = d.Count(at, at+2, 2), at+2
	case posSingle:
		s.v1 = uint16(d.U16(4))
		s.size1 = valueSize(s.v1)
		if s.at = 6; format == 2 {
			s.n, s.at = d.U16(6), 8
		}
	case posPair:
		s.v1, s.v2 = uint16(d.U16(4)), uint16(d.U16(6))
		s.size1, s.size2 = valueSize(s.v1), valueSize(s.v2)
		if format == 1 {
			s.n = d.Count(8, 10, 2)
		} else {
			s.class1, s.class2 = f.classDef(d.At16(8)), f.classDef(d.At16(10))
			s.n, s.n2, s.at = d.U16(12), d.U16(14), 16
		}
	case posCursive:
		s.n = d.Count(4, 6, 4)
	case posMarkBase, posMarkLig, posMarkMark:
		s.cov2 = f.coverage(d.At16(4))
		s.n = d.U16(6)
		s.at, s.at2 = d.U16(8), d.U16(10)
	}
	if format == 3 {
		if s.ni == 0 {
			return s, false
		}
		s.cov = s.covs[s.nb]
	}
	eachCovered(s.cov.d, func(a, b, _ int) { s.starts.addRange(a, b) })
	return s, true
}

func (f *layoutFont) coverages(dst []coverage, d be.Data, at, n int) []coverage {
	for i := range n {
		dst = append(dst, f.coverage(d.At16(at+2*i)))
	}
	return dst
}

func valueSize(format uint16) uint8 { return uint8(2 * bits.OnesCount16(format)) }

// pages say for each glyph which of up to 64 kinds of lookups can start with
// it. Glyphs in pages without any share one.
type pages [][]uint64

const pageGlyphs = 64

var emptyPage = make([]uint64, pageGlyphs)

func (p pages) of(g font.GID) uint64 {
	if i := int(g) / pageGlyphs; i < len(p) {
		return p[i][g%pageGlyphs]
	}
	return 0
}

func newPages(glyphs int) pages {
	p := make(pages, (glyphs+pageGlyphs-1)/pageGlyphs)
	for i := range p {
		p[i] = emptyPage
	}
	return p
}

func (p *pages) add(l *lookup, bit uint64) {
	for i := range l.subs {
		eachCovered(l.subs[i].cov.d, func(a, b, _ int) {
			for g := a; g <= b; g++ {
				for g/pageGlyphs >= len(*p) {
					*p = append(*p, emptyPage) // glyphs the font does not have
				}
				q := &(*p)[g/pageGlyphs]
				if &(*q)[0] == &emptyPage[0] {
					*q = make([]uint64, pageGlyphs)
				}
				(*q)[g%pageGlyphs] |= bit
			}
		})
	}
}
