package shaping

import (
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/be"
	"github.com/timzifer/forma/internal/ucd"
)

// An applier applies lookups to the text.
type applier struct {
	b     *buffer
	f     *layoutFont
	t     *table
	pages pages
	run   uint64 // of all glyphs in the text now and before

	props     uint32
	mask      uint32
	syllable  bool // stay within the syllable
	random    bool
	forward   bool
	vertical  bool
	rand      uint32
	depth     int
	base      int // last base found for marks
	baseUntil int
	blockIn   uint16 // bits of info.uni of ignorables that cannot be skipped
	blockCtx  uint16

	at [maxNesting + 1][maxContext]int32 // places of the glyphs matched
}

func (c *applier) start(b *buffer, f *layoutFont, t *table, p pages, d Direction) {
	c.b, c.f, c.t, c.pages = b, f, t, p
	c.forward, c.vertical = d == LTR || d == TTB, d >= TTB
	c.rand, c.depth, c.run = 1, 0, 0
	for i := range b.info {
		c.run |= p.of(b.info[i].gid)
	}
}

// use sets the lookup to work with.
func (c *applier) use(props, mask uint32, zwnj, zwj, syllable, random bool) {
	c.props, c.mask, c.syllable, c.random = props, mask, syllable && !c.t.pos, random
	c.base, c.baseUntil = -1, 0
	c.blockIn, c.blockCtx = 0, 0
	if !c.t.pos {
		c.blockIn, c.blockCtx = uniHidden|uniZWNJ, uniHidden
		if !zwj {
			c.blockIn |= uniZWJ
		}
		if !zwnj {
			c.blockCtx |= uniZWNJ
		}
	} else if !zwj {
		c.blockIn = uniZWJ
	}
}

// string applies a lookup to all of the text. bit is its bit in the pages.
func (c *applier) string(l *lookup, bit uint64) {
	b := c.b
	c.props = l.props
	if l.reverse {
		for b.idx = len(b.info) - 1; b.idx >= 0; b.idx-- {
			if g := &b.info[b.idx]; c.pages.of(g.gid)&bit != 0 && g.mask&c.mask != 0 && c.fits(g, c.props) {
				c.lookup(l)
			}
		}
		b.idx = 0
		return
	}
	if l.pairs != nil && !c.vertical {
		c.kern(l, bit)
		return
	}
	if !c.t.pos {
		b.clearOut()
	} else {
		b.idx = 0
	}
	for {
		in, j := b.info, b.idx
		for j < len(in) && !(c.pages.of(in[j].gid)&bit != 0 && in[j].mask&c.mask != 0 && c.fits(&in[j], c.props)) {
			j++
		}
		if c.t.pos {
			b.idx = j
		} else if j > b.idx {
			b.next(j - b.idx)
		}
		if j >= len(in) || b.ops < 0 {
			break
		}
		if !c.lookup(l) {
			if c.t.pos {
				b.idx++
			} else {
				b.next1()
			}
		}
	}
	if !c.t.pos {
		b.swap()
	}
	b.idx = 0
}

// lookup applies the first rule that fits at the present glyph.
func (c *applier) lookup(l *lookup) bool {
	g := c.b.info[c.b.idx].gid
	for i := range l.subs {
		s := &l.subs[i]
		if !s.starts.maybe(g) {
			continue
		}
		if n := s.cov.index(g); n >= 0 && c.subtable(s, n) {
			return true
		}
	}
	return false
}

// fits reports whether a lookup with these flags sees the glyph.
func (c *applier) fits(g *info, props uint32) bool {
	if g.props&uint16(props)&flagIgnore != 0 {
		return false
	}
	if g.props&propMark != 0 && props&(flagSet|flagAttachment) != 0 {
		if props&flagSet != 0 {
			i := int(props >> 16)
			return i < len(c.f.sets) && c.f.sets[i].index(g.gid) >= 0
		}
		return uint16(props)&flagAttachment == g.props&flagAttachment
	}
	return true
}

// How glyphs are compared with a rule.
type matcher struct {
	d     be.Data // numbers of glyphs or classes
	at    int
	class *classDef
	covs  []coverage
}

func (m *matcher) match(i int, g font.GID) bool {
	if m.covs != nil {
		return m.covs[i].index(g) >= 0
	}
	v := m.d.U16(m.at + 2*i)
	if m.class != nil {
		return m.class.class(g) == v
	}
	return int(g) == v
}

// peek returns the glyph after the present one that the lookup does not skip.
// A rule for more than one glyph can only fit if it has this one second. If
// that is not so, because the glyph can be skipped by some rules, sure is false.
// At the end of the text g is -1.
func (c *applier) peek() (g int, sure bool) {
	in := c.b.info
	for i := c.b.idx + 1; i < len(in); i++ {
		if p := &in[i]; c.fits(p, c.props) {
			return int(p.gid), !p.ignorable() || p.uni&c.blockIn != 0 && p.uni&c.blockCtx != 0
		}
	}
	return -1, true
}

// next returns the first glyph after i that the lookup does not skip, if it is
// the k-th of m, or else -1. Without m every glyph is.
func (c *applier) next(i, k int, m *matcher) int {
	in, syl := c.b.info, uint8(0)
	if c.syllable {
		syl = in[c.b.idx].syllable
	}
	for i++; i < len(in); i++ {
		g := &in[i]
		if !c.fits(g, c.props) {
			continue
		}
		maybe := g.ignorable() && g.uni&c.blockIn == 0
		if g.mask&c.mask != 0 && (syl == 0 || syl == g.syllable) {
			if m == nil && !maybe || m != nil && m.match(k, g.gid) {
				return i
			}
		}
		if !maybe {
			break
		}
	}
	return -1
}

// back returns the last glyph before i that the lookup does not skip, or -1.
func (c *applier) back(i int, props uint32) int {
	in := c.b.info
	for i--; i >= 0; i-- {
		g := &in[i]
		if !c.fits(g, props) || g.ignorable() && g.uni&c.blockIn == 0 {
			continue
		}
		if g.mask&c.mask == 0 {
			break
		}
		return i
	}
	return -1
}

// ahead matches n glyphs after i, all of the context, and returns the place
// after the last.
func (c *applier) ahead(i, n int, m *matcher) (int, bool) {
	in, syl := c.b.info, uint8(0)
	if c.syllable {
		syl = in[c.b.idx].syllable
	}
	for k := 0; k < n; k++ {
		for i++; ; i++ {
			if i >= len(in) {
				return 0, false
			}
			g := &in[i]
			if !c.fits(g, c.props) {
				continue
			}
			if (syl == 0 || syl == g.syllable) && m.match(k, g.gid) {
				break
			}
			if !g.ignorable() || g.uni&c.blockCtx != 0 {
				return 0, false
			}
		}
	}
	return i + 1, true
}

// behind matches n glyphs before the present one, the nearest first, and
// returns the place of the last.
func (c *applier) behind(n int, m *matcher) (int, bool) {
	b := c.b
	in, i, syl := b.info, b.idx, uint8(0)
	if b.out != nil {
		in, i = b.out[:b.n], b.n
	}
	if c.syllable {
		syl = b.info[b.idx].syllable
	}
	for k := 0; k < n; k++ {
		for i--; ; i-- {
			if i < 0 {
				return 0, false
			}
			g := &in[i]
			if !c.fits(g, c.props) {
				continue
			}
			if (syl == 0 || syl == g.syllable) && m.match(k, g.gid) {
				break
			}
			if !g.ignorable() || g.uni&c.blockCtx != 0 {
				return 0, false
			}
		}
	}
	return i, true
}

// input matches n glyphs from the present one on; m knows those after the
// first. It keeps their places and returns the place after the last, and the
// number of components of a ligature of them.
func (c *applier) input(n int, m *matcher) (end int, comps uint8, ok bool) {
	b := c.b
	at := &c.at[c.depth]
	first := &b.info[b.idx]
	at[0] = int32(b.idx)
	comps = first.ligComps()
	if n == 1 {
		return b.idx + 1, comps, true
	}
	if n > maxContext {
		return 0, 0, false
	}
	// Glyphs that belong to different components of a ligature, as marks do,
	// are not to be matched together, except if the ligature itself is skipped
	// by this lookup, or if a mark meets the ligature it belongs to.
	id, comp := first.ligID(), first.ligComp()
	checked, skips := false, false
	i := b.idx
	for k := 1; k < n; k++ {
		if i = c.next(i, k-1, m); i < 0 {
			return 0, 0, false
		}
		at[k] = int32(i)
		g := &b.info[i]
		id2, comp2 := g.ligID(), g.ligComp()
		if id != 0 && comp != 0 {
			if id != id2 || comp != comp2 {
				if !checked {
					checked = true
					if b.out != nil {
						out := b.out[:b.n]
						for j := len(out) - 1; j >= 0 && out[j].ligID() == id; j-- {
							if out[j].ligComp() == 0 {
								skips = !c.fits(&out[j], c.props)
								break
							}
						}
					}
				}
				if !skips {
					return 0, 0, false
				}
			}
		} else if id2 != 0 && comp2 != 0 && id2 != id {
			return 0, 0, false
		}
		comps += g.ligCompsInput()
	}
	return i + 1, comps, true
}

// context applies a rule for the glyphs of m without what is around them.
// Its actions are n records at an offset of d.
func (c *applier) context(count int, m *matcher, n int, d be.Data, at int) bool {
	end, _, ok := c.input(count, m)
	if !ok {
		return false
	}
	c.b.unsafe(c.b.idx, end)
	c.actions(count, n, d, at, end)
	return true
}

func (c *applier) chain(nb int, mb *matcher, count int, mi *matcher, na int, ma *matcher, n int, d be.Data, at int) bool {
	end, _, ok := c.input(count, mi)
	if !ok {
		return false
	}
	last, ok := c.ahead(end-1, na, ma)
	if !ok {
		return false
	}
	first, ok := c.behind(nb, mb)
	if !ok {
		return false
	}
	c.b.unsafeOut(first, last)
	c.actions(count, n, d, at, end)
	return true
}

// actions applies the lookups that a rule names to the glyphs it matched.
func (c *applier) actions(count, n int, d be.Data, off, end int) {
	b := c.b
	at := &c.at[c.depth]
	done := b.idx
	if b.out != nil {
		done = b.n
	}
	// From here on places are counted in the output.
	delta := done - b.idx
	end += delta
	for i := range count {
		at[i] += int32(delta)
	}
	length := func() int {
		if b.out != nil {
			return b.n + len(b.info) - b.idx
		}
		return len(b.info)
	}
	for r := range n {
		i, l := d.U16(off+4*r), d.U16(off+4*r+2)
		if i >= count {
			continue
		}
		before := length()
		if int(at[i]) >= before {
			continue
		}
		c.move(int(at[i]))
		if b.ops <= 0 {
			break
		}
		if !c.nested(l) {
			continue
		}
		delta := length() - before
		if delta == 0 {
			continue
		}
		// The lookup changed the length. If it was a ligature that took glyphs
		// beyond this rule, the rule ends there.
		end += delta
		if end < int(at[i]) {
			delta += int(at[i]) - end
			end = int(at[i])
		}
		next := i + 1
		if delta > 0 {
			if delta+count > maxContext {
				break
			}
		} else {
			delta = max(delta, next-count)
			next -= delta
		}
		copy(at[next+delta:], at[next:count])
		next += delta
		count += delta
		for j := i + 1; j < next; j++ {
			at[j] = at[j-1] + 1
		}
		for ; next < count; next++ {
			at[next] += int32(delta)
		}
	}
	c.move(end)
}

func (c *applier) move(i int) {
	if c.b.out != nil {
		c.b.moveTo(i)
	} else {
		c.b.idx = i
	}
}

func (c *applier) nested(i int) bool {
	c.b.ops--
	l := c.t.lookup(i)
	if l == nil || c.depth >= maxNesting {
		return false
	}
	props := c.props
	c.depth++
	c.props = l.props
	ok := c.lookup(l)
	c.props = props
	c.depth--
	return ok
}

func (c *applier) subtable(s *subtable, i int) bool {
	b, d := c.b, s.d
	switch s.kind {
	case subSingle:
		g := int(b.info[b.idx].gid) + s.at
		if s.format == 2 {
			if i >= s.n {
				return false
			}
			g = d.U16(6 + 2*i)
		}
		c.substitute(font.GID(g))
		return true
	case subMultiple:
		return i < s.n && c.multiple(d.At16(6+2*i))
	case subAlternate:
		return i < s.n && c.alternate(d.At16(6+2*i))
	case subLigature:
		if i >= s.n {
			return false
		}
		g, sure := c.peek()
		if sure && (g < 0 && s.second[0]+1 != 0 || g >= 0 && !s.second.maybe(font.GID(g))) {
			return false
		}
		return c.ligatures(d.At16(6+2*i), g, sure)
	case subContext:
		return c.contexts(s, i)
	case subChain:
		return c.chains(s, i)
	case subReverse:
		if c.depth > 0 || i >= s.n {
			return false
		}
		first, ok := c.behind(s.nb, &matcher{covs: s.covs[:s.nb]})
		if !ok {
			return false
		}
		last, ok := c.ahead(b.idx, len(s.covs)-s.nb, &matcher{covs: s.covs[s.nb:]})
		if !ok {
			return false
		}
		b.unsafeOut(first, last)
		g := font.GID(d.U16(s.at + 2*i))
		c.setGlyph(g, 0, false, false)
		b.info[b.idx].gid = g
		return true
	}
	return c.position(s, i)
}

func (c *applier) contexts(s *subtable, i int) bool {
	d, m := s.d, matcher{}
	at := 6 + 2*i
	switch s.format {
	case 2:
		i = s.class2.class(c.b.info[c.b.idx].gid)
		at = 8 + 2*i
		m.class = &s.class2
	case 3:
		m.covs = s.covs[1:]
		if s.ni == 1 {
			m.covs = nil
		}
		if g, sure := c.peek(); s.ni > 1 && sure && (g < 0 || s.covs[1].index(font.GID(g)) < 0) {
			return false
		}
		return c.context(s.ni, &m, s.n, d, s.at)
	}
	if i >= s.n {
		return false
	}
	set := d.At16(at)
	second, sure := c.peek()
	if m.class != nil && second >= 0 {
		second = m.class.class(font.GID(second))
	}
	for j := range set.Count(0, 2, 2) {
		r := set.At16(2 + 2*j)
		n := r.U16(0)
		if n == 0 || n > maxContext || sure && n > 1 && r.U16(4) != second {
			continue
		}
		m.d, m.at = r, 4
		if c.context(n, &m, r.U16(2), r, 2+2*n) {
			return true
		}
	}
	return false
}

func (c *applier) chains(s *subtable, i int) bool {
	d := s.d
	var b, in, a matcher
	at := 6 + 2*i
	switch s.format {
	case 2:
		i = s.class2.class(c.b.info[c.b.idx].gid)
		at = 12 + 2*i
		b.class, in.class, a.class = &s.class1, &s.class2, &s.class3
	case 3:
		b.covs, in.covs, a.covs = s.covs[:s.nb], s.covs[s.nb+1:s.nb+s.ni], s.covs[s.nb+s.ni:]
		if len(s.covs) > s.nb+1 {
			if g, sure := c.peek(); sure && (g < 0 || s.covs[s.nb+1].index(font.GID(g)) < 0) {
				return false
			}
		}
		return c.chain(s.nb, &b, s.ni, &in, len(a.covs), &a, s.n, d, s.at)
	}
	if i >= s.n {
		return false
	}
	set := d.At16(at)
	second, sure := c.peek()
	after := second
	if in.class != nil && second >= 0 {
		g := font.GID(second)
		second, after = in.class.class(g), a.class.class(g)
	}
	for j := range set.Count(0, 2, 2) {
		r := set.At16(2 + 2*j)
		nb := r.U16(0)
		at := 2 + 2*nb
		n := r.U16(at)
		b.d, b.at, in.d, in.at = r, 2, r, at+2
		at += 2 * n
		na := r.U16(at)
		a.d, a.at = r, at+2
		at += 2 + 2*na
		if n == 0 || n > maxContext || at > len(r) {
			continue
		}
		if sure && (n > 1 && r.U16(in.at) != second || n == 1 && na > 0 && r.U16(a.at) != after) {
			continue
		}
		if c.chain(nb, &b, n, &in, na, &a, r.U16(at), r, at+2) {
			return true
		}
	}
	return false
}

// setGlyph changes the properties of the present glyph for the one that takes
// its place.
func (c *applier) setGlyph(g font.GID, class uint16, ligature, component bool) {
	c.run |= c.pages.of(g)
	in := &c.b.info[c.b.idx]
	p := in.props | propSubstituted
	if ligature {
		p = p&^propMultiplied | propLigated
	}
	if component {
		p |= propMultiplied
	}
	if c.f.classes != nil {
		p = p&propKeep | c.f.glyphProps(g)
	} else if class != 0 {
		p = p&propKeep | class
	}
	in.props = p
}

func (c *applier) substitute(g font.GID) {
	c.setGlyph(g, 0, false, false)
	c.b.info[c.b.idx].gid = g
	if c.b.out != nil {
		c.b.next1()
	} else {
		c.b.idx++
	}
}

func (c *applier) multiple(d be.Data) bool {
	b := c.b
	n := d.Count(0, 2, 2)
	switch {
	case d == nil:
		return false
	case n == 0:
		b.delete()
		return true
	case n == 1:
		c.substitute(font.GID(d.U16(2)))
		return true
	case b.n+len(b.info)-b.idx+n > b.max:
		return false
	}
	in := &b.info[b.idx]
	class := uint16(0)
	if in.props&propLigature != 0 {
		class = propBase
	}
	id := in.ligID()
	for i := range n {
		g := font.GID(d.U16(2 + 2*i))
		if id == 0 {
			b.info[b.idx].lig = uint8(i) & 15
		}
		c.setGlyph(g, class, false, true)
		b.insert().gid = g
	}
	b.idx++
	return true
}

func (c *applier) alternate(d be.Data) bool {
	n := uint32(d.Count(0, 2, 2))
	if n == 0 {
		return false
	}
	v := (c.b.info[c.b.idx].mask & c.mask) / (c.mask & -c.mask)
	if v == maxValue && c.random {
		c.b.unsafeOut(0, len(c.b.info))
		// HarfBuzz lets this overflow, and so the choice is the same.
		c.rand = c.rand * 48271 % 2147483647
		v = c.rand%n + 1
	}
	if v == 0 || v > n {
		return false
	}
	c.substitute(font.GID(d.U16(2 * int(v))))
	return true
}

func (c *applier) ligatures(d be.Data, second int, sure bool) bool {
	n := d.Count(0, 2, 2)
	if n == 0 {
		return false
	}
	for i := range n {
		l := d.At16(2 + 2*i)
		g, count := font.GID(l.U16(0)), l.U16(2)
		if count == 1 {
			c.substitute(g)
			return true
		}
		if count == 0 || count > maxContext {
			continue
		}
		// Most often the second glyph fits none of them.
		if sure && second != l.U16(4) {
			continue
		}
		m := matcher{d: l, at: 4}
		if end, comps, ok := c.input(count, &m); ok {
			c.ligate(count, end, g, comps)
			return true
		}
	}
	return false
}

// ligate puts g in the place of the glyphs that were matched, and lets the
// marks between and after them know to which component they belong.
func (c *applier) ligate(count, end int, g font.GID, comps uint8) {
	b := c.b
	at := &c.at[c.depth]
	b.merge(b.idx, end)
	// A base with marks stays a base. Marks alone stay a mark, and keep the
	// ligature they belong to.
	base := b.info[at[0]].props&propBase != 0
	mark := b.info[at[0]].mark()
	for i := 1; i < count && (base || mark); i++ {
		if !b.info[at[i]].mark() {
			base, mark = false, false
		}
	}
	lig := !base && !mark
	class, id := uint16(0), uint8(0)
	if lig {
		class, id = propLigature, b.ligature()
	}
	cur := &b.info[b.idx]
	lastID, last := cur.ligID(), cur.ligComps()
	sum := last
	if lig {
		cur.lig = id<<5 | ligBase | comps&15
		if cur.category() == ucd.Mn {
			cur.setCategory(ucd.Lo)
		}
	}
	c.setGlyph(g, class, true, false)
	cur.gid = g
	b.next1()
	component := func(g *info) uint8 {
		k := g.ligComp()
		if k == 0 {
			k = last
		}
		return id<<5 | (sum-last+min(k, last))&15
	}
	for i := 1; i < count; i++ {
		for b.idx < int(at[i]) {
			if lig {
				b.info[b.idx].lig = component(&b.info[b.idx])
			}
			b.next1()
		}
		lastID, last = b.info[b.idx].ligID(), b.info[b.idx].ligCompsInput()
		sum += last
		b.idx++
	}
	if !mark && lastID != 0 {
		for i := b.idx; i < len(b.info) && b.info[i].ligID() == lastID && b.info[i].ligComp() != 0; i++ {
			b.info[i].lig = component(&b.info[i])
		}
	}
}

// would reports whether a lookup would change exactly these glyphs. With alone
// rules that look at what is around do not count.
func (f *layoutFont) would(l *lookup, gs []font.GID, alone bool) bool {
	for i := range l.subs {
		if s := &l.subs[i]; s.would(gs, alone) {
			return true
		}
	}
	return false
}

func (s *subtable) would(gs []font.GID, alone bool) bool {
	i := s.cov.index(gs[0])
	if i < 0 {
		return false
	}
	match := func(n int, m matcher) bool {
		if n != len(gs) {
			return false
		}
		for k, g := range gs[1:] {
			if !m.match(k, g) {
				return false
			}
		}
		return true
	}
	d := s.d
	switch s.kind {
	case subSingle, subMultiple, subAlternate, subReverse:
		return len(gs) == 1
	case subLigature:
		if i >= s.n {
			return false
		}
		set := d.At16(6 + 2*i)
		for j := range set.Count(0, 2, 2) {
			if l := set.At16(2 + 2*j); match(l.U16(2), matcher{d: l, at: 4}) {
				return true
			}
		}
	case subContext, subChain:
		chain := s.kind == subChain
		m := matcher{}
		at := 6 + 2*i
		switch s.format {
		case 2:
			i = s.class2.class(gs[0])
			if at = 8 + 2*i; chain {
				at = 12 + 2*i
			}
			m.class = &s.class2
		case 3:
			if s.ni != len(gs) || alone && len(s.covs) != s.ni {
				return false
			}
			for k, g := range gs {
				if s.covs[s.nb+k].index(g) < 0 {
					return false
				}
			}
			return true
		}
		if i >= s.n {
			return false
		}
		set := d.At16(at)
		for j := range set.Count(0, 2, 2) {
			r := set.At16(2 + 2*j)
			if !chain {
				m.d, m.at = r, 4
				if match(r.U16(0), m) {
					return true
				}
				continue
			}
			nb := r.U16(0)
			n := r.U16(2 + 2*nb)
			if alone && (nb != 0 || r.U16(2+2*n) != 0) {
				continue
			}
			m.d, m.at = r, 4+2*nb
			if match(n, m) {
				return true
			}
		}
	}
	return false
}
