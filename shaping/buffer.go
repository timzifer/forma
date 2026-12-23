package shaping

import (
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/ucd"
)

// info is a glyph while it is shaped. Before the characters are mapped it is
// the character r; gid follows from normalization on.
type info struct {
	r        rune
	cluster  int32
	mask     uint32 // bit 0 is the flag UnsafeToBreak, the others are features
	gid      font.GID
	props    uint16 // class in GDEF and what happened to the glyph
	uni      uint16
	lig      uint8
	syllable uint8
	cat      uint8 // category of the shaper of the script
	aux      uint8
}

// Bits of info.props. The low byte has the values of lookup flags, the high
// byte is the class of attachment of a mark.
const (
	propBase        = 1 << 1
	propLigature    = 1 << 2
	propMark        = 1 << 3
	propSubstituted = 1 << 4
	propLigated     = 1 << 5
	propMultiplied  = 1 << 6
	propKeep        = propSubstituted | propLigated | propMultiplied
)

// Bits of info.uni. The low five are the category; the high byte is the
// combining class of a mark and the kind of a space.
const (
	uniCategory     = 31
	uniIgnorable    = 1 << 5
	uniHidden       = 1 << 6
	uniContinuation = 1 << 7
	uniZWJ          = 1 << 8 // of format characters only
	uniZWNJ         = 1 << 9
)

const (
	unsafeToBreak = 1
	globalBit     = 1 << 31
)

type pos struct {
	xAdv, yAdv, xOff, yOff int32
	chain                  int16 // distance to the glyph this one hangs on
	kind                   uint8
}

func (g *info) category() ucd.Category { return ucd.Category(g.uni & uniCategory) }
func (g *info) uniMark() bool          { return g.category().Mark() }
func (g *info) zwj() bool              { return g.uni&(uniCategory|uniZWJ) == uint16(ucd.Cf)|uniZWJ }
func (g *info) zwnj() bool             { return g.uni&(uniCategory|uniZWNJ) == uint16(ucd.Cf)|uniZWNJ }
func (g *info) hidden() bool           { return g.uni&uniHidden != 0 }
func (g *info) mark() bool             { return g.props&propMark != 0 }
func (g *info) substituted() bool      { return g.props&propSubstituted != 0 }
func (g *info) ligated() bool          { return g.props&propLigated != 0 }
func (g *info) multiplied() bool       { return g.props&propMultiplied != 0 }
func (g *info) ligatedOnly() bool      { return g.props&(propLigated|propMultiplied) == propLigated }

// ignorable reports whether the glyph is of a character that is not seen. What
// a font puts in its place is.
func (g *info) ignorable() bool {
	return g.uni&uniIgnorable != 0 && g.props&propSubstituted == 0
}

// setCategory changes the category and clears the high byte.
func (g *info) setCategory(c ucd.Category) {
	g.uni = uint16(c) | g.uni&(0xFF&^uniCategory)
}

func (g *info) class() uint8 {
	if g.uniMark() {
		return uint8(g.uni >> 8)
	}
	return 0
}

func (g *info) setClass(c uint8) {
	if g.uniMark() {
		g.uni = uint16(c)<<8 | g.uni&0xFF
	}
}

func (g *info) setCluster(c int32, mask uint32) {
	if g.cluster != c {
		g.mask = g.mask&^unsafeToBreak | mask&unsafeToBreak
		g.cluster = c
	}
}

// The byte lig says which ligature a glyph is or belongs to, by a number from 1
// to 7, and how many components it has or to which it belongs.
const ligBase = 0x10

func (g *info) ligID() uint8 { return g.lig >> 5 }

func (g *info) ligComp() uint8 {
	if g.lig&ligBase != 0 {
		return 0
	}
	return g.lig & 15
}

func (g *info) ligComps() uint8 {
	if g.props&propLigature != 0 && g.lig&ligBase != 0 {
		return g.lig & 15
	}
	return 1
}

// ligCompsInput is ligComps for a glyph that becomes part of a ligature. The
// pieces of one glyph count once.
func (g *info) ligCompsInput() uint8 {
	if g.multiplied() && g.ligComp() != 0 {
		return 0
	}
	return g.ligComps()
}

// Things a buffer may have in it, so that most text can pass by the work.
const (
	hasFraction = 1 << iota
	hasIgnorables
	hasSpaceFallback
	hasAttachment
	hasCGJ
	hasBroken
	hasContinuations
	hasStretch
	hasDeleted
)

// A buffer is the text while it is shaped. Work on it goes from info[idx:] to
// out[:n]. As long as nothing makes the text longer, out is info itself.
type buffer struct {
	info  []info
	out   []info
	spare []info
	pos   []pos
	idx   int
	n     int
	apart bool      // out is not info
	dir   Direction // in which the glyphs are now

	has    uint32
	serial uint8
	ops    int // work left
	max    int // length allowed

	pre, post [5]rune // context, the nearest first
	npre      int
	npost     int
}

func (b *buffer) reset() {
	b.info, b.pos = b.info[:0], b.pos[:0]
	b.has, b.serial, b.idx, b.n, b.apart = 0, 0, 0, 0, false
	b.npre, b.npost = 0, 0
}

// clearOut starts a pass over the text.
func (b *buffer) clearOut() {
	b.out, b.n, b.idx, b.apart = b.info, 0, 0, false
}

// swap ends a pass.
func (b *buffer) swap() {
	b.next(len(b.info) - b.idx)
	if b.apart {
		b.info, b.spare = b.out[:b.n], b.info[:0]
		b.apart = false
	} else {
		b.info = b.info[:b.n]
	}
	b.out, b.idx = nil, 0
}

// room makes place for out more glyphs that replace in ones.
func (b *buffer) room(in, out int) {
	need := b.n + out
	if !b.apart {
		if need <= b.idx+in {
			return
		}
		if cap(b.spare) < need+len(b.info)-b.idx {
			b.spare = make([]info, 0, 2*(need+len(b.info)-b.idx)+16)
		}
		s := b.spare[:cap(b.spare)]
		copy(s, b.out[:b.n])
		b.out, b.apart = s, true
	}
	if need > len(b.out) {
		s := make([]info, 2*need+16)
		copy(s, b.out[:b.n])
		b.out, b.spare = s, s[:0]
	}
}

func (b *buffer) cur(i int) *info { return &b.info[b.idx+i] }
func (b *buffer) prev() *info     { return &b.out[b.n-1] }

// next copies n glyphs.
func (b *buffer) next(n int) {
	if b.apart || b.n != b.idx {
		b.room(n, n)
		copy(b.out[b.n:b.n+n], b.info[b.idx:b.idx+n])
	}
	b.n += n
	b.idx += n
}

// next1 copies a glyph.
func (b *buffer) next1() {
	if b.apart || b.n != b.idx {
		b.room(1, 1)
		b.out[b.n] = b.info[b.idx]
	}
	b.n++
	b.idx++
}

// insert puts a copy of the present glyph into the output.
func (b *buffer) insert() *info {
	var g info
	if b.idx < len(b.info) {
		g = b.info[b.idx]
	} else {
		g = b.out[b.n-1]
	}
	b.room(0, 1)
	b.out[b.n] = g
	b.n++
	return &b.out[b.n-1]
}

// replace puts characters in the place of n glyphs.
func (b *buffer) replace(n int, rs ...rune) {
	b.merge(b.idx, b.idx+n)
	g := b.info[b.idx]
	b.room(n, len(rs))
	for _, r := range rs {
		g.r = r
		b.out[b.n] = g
		b.n++
	}
	b.idx += n
}

// moveTo goes to the glyph that has i before it, back too.
func (b *buffer) moveTo(i int) {
	if b.n < i {
		n := min(i-b.n, len(b.info)-b.idx)
		b.ops -= n
		b.next(n)
	} else if b.n > i {
		n := b.n - i
		b.ops -= n
		if b.idx < n {
			// Only an output that grew is ahead of the input.
			add := n - b.idx
			l := len(b.info)
			b.ops -= l - b.idx
			b.info = append(b.info, make([]info, add)...)
			copy(b.info[b.idx+add:], b.info[b.idx:l])
			b.idx += add
		}
		b.idx -= n
		copy(b.info[b.idx:], b.out[b.n-n:b.n])
		b.n -= n
	}
}

// merge makes one cluster of the glyphs from start to end.
func (b *buffer) merge(start, end int) {
	if end-start < 2 {
		return
	}
	b.ops -= end - start
	in := b.info
	c := in[start].cluster
	for i := start + 1; i < end; i++ {
		c = min(c, in[i].cluster)
	}
	if c != in[end-1].cluster {
		for end < len(in) && in[end-1].cluster == in[end].cluster {
			end++
		}
	}
	if c != in[start].cluster {
		for b.idx < start && in[start-1].cluster == in[start].cluster {
			start--
		}
	}
	if b.idx == start && in[start].cluster != c && b.out != nil {
		for i, old := b.n, in[start].cluster; i != 0 && b.out[i-1].cluster == old; i-- {
			b.out[i-1].setCluster(c, 0)
		}
	}
	for i := start; i < end; i++ {
		in[i].setCluster(c, 0)
	}
}

// mergeOut is merge for the output.
func (b *buffer) mergeOut(start, end int) {
	if end-start < 2 {
		return
	}
	out := b.out[:b.n]
	c := out[start].cluster
	for i := start + 1; i < end; i++ {
		c = min(c, out[i].cluster)
	}
	for start != 0 && out[start-1].cluster == out[start].cluster {
		start--
	}
	for end < len(out) && out[end-1].cluster == out[end].cluster {
		end++
	}
	if end == len(out) {
		for i, old := b.idx, out[end-1].cluster; i < len(b.info) && b.info[i].cluster == old; i++ {
			b.info[i].setCluster(c, 0)
		}
	}
	for i := start; i < end; i++ {
		out[i].setCluster(c, 0)
	}
}

// delete drops the present glyph.
func (b *buffer) delete() {
	c := b.info[b.idx].cluster
	last := b.idx+1 == len(b.info)
	switch {
	case !last && b.info[b.idx+1].cluster == c || b.n != 0 && b.out[b.n-1].cluster == c:
	case b.n != 0:
		if old := b.out[b.n-1].cluster; c < old {
			m := b.info[b.idx].mask
			for i := b.n; i != 0 && b.out[i-1].cluster == old; i-- {
				b.out[i-1].setCluster(c, m)
			}
		}
	case !last:
		b.merge(b.idx, b.idx+2)
	}
	b.idx++
}

// drop drops glyphs, before or after positioning.
func (b *buffer) drop(which func(*info) bool) {
	in, j := b.info, 0
	placed := len(b.pos) > 0
	b.idx = 0
	for i := range in {
		if !which(&in[i]) {
			in[j] = in[i]
			if placed {
				b.pos[j] = b.pos[i]
			}
			j++
			continue
		}
		c := in[i].cluster
		if i+1 < len(in) && in[i+1].cluster == c {
			continue
		}
		if j != 0 {
			if old := in[j-1].cluster; c < old {
				for k := j; k != 0 && in[k-1].cluster == old; k-- {
					in[k-1].setCluster(c, in[i].mask)
				}
			}
			continue
		}
		if i+1 < len(in) {
			b.merge(i, i+2)
		}
	}
	b.info = in[:j]
	if placed {
		b.pos = b.pos[:j]
	}
}

// unsafe marks the glyphs from start to end as ones that depend on each other,
// so that a line cannot end between them without shaping them again.
func (b *buffer) unsafe(start, end int) {
	end = min(end, len(b.info))
	if n := end - start; n < 2 || n > 255 {
		return
	}
	in := b.info[start:end]
	b.setUnsafe(in, min(in[0].cluster, in[len(in)-1].cluster))
}

// unsafeOut is unsafe from a place in the output to one in the input.
func (b *buffer) unsafeOut(start, end int) {
	if b.out == nil {
		b.unsafe(start, end)
		return
	}
	end = min(end, len(b.info))
	if end-start > 255 {
		return
	}
	out, in := b.out[start:b.n], b.info[b.idx:end]
	c := int32(1<<31 - 1)
	if len(in) > 0 {
		c = min(in[0].cluster, in[len(in)-1].cluster)
	}
	if len(out) > 0 {
		c = min(c, out[0].cluster, out[len(out)-1].cluster)
	}
	b.setUnsafe(out, c)
	b.setUnsafe(in, c)
}

func (b *buffer) setUnsafe(in []info, c int32) {
	if len(in) == 0 {
		return
	}
	b.ops -= len(in)
	first, last := in[0].cluster, in[len(in)-1].cluster
	switch c {
	case first:
		for i := len(in); i > 0 && in[i-1].cluster != first; i-- {
			in[i-1].mask |= unsafeToBreak
		}
	case last:
		for i := 0; i < len(in) && in[i].cluster != last; i++ {
			in[i].mask |= unsafeToBreak
		}
	default:
		for i := range in {
			if in[i].cluster != c {
				in[i].mask |= unsafeToBreak
			}
		}
	}
}

func reverse(in []info) {
	for i, j := 0, len(in)-1; i < j; i, j = i+1, j-1 {
		in[i], in[j] = in[j], in[i]
	}
}

func (b *buffer) reversePos() {
	p := b.pos
	for i, j := 0, len(p)-1; i < j; i, j = i+1, j-1 {
		p[i], p[j] = p[j], p[i]
	}
}

// reverseGraphemes turns the text around but leaves the order in each grapheme.
func (b *buffer) reverseGraphemes() {
	if len(b.info) == 0 {
		return
	}
	start := 0
	for i := 1; i <= len(b.info); i++ {
		if i < len(b.info) && b.info[i].uni&uniContinuation != 0 {
			continue
		}
		b.merge(start, i)
		reverse(b.info[start:i])
		start = i
	}
	reverse(b.info)
}

// sort orders the glyphs from start to end by a key, stably, and merges the
// clusters of what it moves.
func (b *buffer) sort(start, end int, key func(*info) uint8) {
	in := b.info
	for i := start + 1; i < end; i++ {
		k, j := key(&in[i]), i
		for j > start && key(&in[j-1]) > k {
			j--
		}
		if i == j {
			continue
		}
		b.merge(j, i+1)
		g := in[i]
		copy(in[j+1:i+1], in[j:i])
		in[j] = g
	}
}

// ligature returns a number for a new ligature.
func (b *buffer) ligature() uint8 {
	b.serial++
	if b.serial&7 == 0 {
		b.serial++
	}
	return b.serial & 7
}

// syllables calls f for each syllable.
func (b *buffer) syllables(f func(start, end int)) {
	for i := 0; i < len(b.info); {
		j := b.syllableEnd(i)
		f(i, j)
		i = j
	}
}

func (b *buffer) syllableEnd(i int) int {
	s := b.info[i].syllable
	for i++; i < len(b.info) && b.info[i].syllable == s; i++ {
	}
	return i
}

// setUni reads the properties of the character of g.
func (b *buffer) setUni(g *info) {
	r := g.r
	p := ucd.Lookup(r)
	u := uint16(p.Category)
	if r >= 0x80 {
		if ignorable(r) {
			b.has |= hasIgnorables
			u |= uniIgnorable
			switch {
			case r == 0x200C:
				u |= uniZWNJ
			case r == 0x200D:
				u |= uniZWJ
			case 0x180B <= r && r <= 0x180D || r == 0x180F || 0xE0020 <= r && r <= 0xE007F:
				// Fonts for Mongolian and flags match these.
				u |= uniHidden
			case r == 0x034F:
				b.has |= hasCGJ
				u |= uniHidden
			}
		}
		if p.Category.Mark() {
			b.has |= hasContinuations
			u |= uniContinuation | uint16(markClass(r, p.Class))<<8
		}
	}
	g.uni = u
}

// ignorable reports whether r is not seen and takes no space. The characters
// that Unicode calls so and that fonts show, as the fillers of Hangul, are not
// among them.
func ignorable(r rune) bool {
	switch r >> 8 {
	case 0:
		return r == 0xAD
	case 0x03:
		return r == 0x34F
	case 0x06:
		return r == 0x61C
	case 0x17:
		return r == 0x17B4 || r == 0x17B5
	case 0x18:
		return 0x180B <= r && r <= 0x180F
	case 0x20:
		return 0x200B <= r && r <= 0x200F || 0x202A <= r && r <= 0x202E || 0x2060 <= r && r <= 0x206F
	case 0xFE:
		return 0xFE00 <= r && r <= 0xFE0F || r == 0xFEFF
	case 0xFF:
		return 0xFFF0 <= r && r <= 0xFFF8
	case 0x1D1:
		return 0x1D173 <= r && r <= 0x1D17A
	}
	return r>>12 == 0xE0
}

func variationSelector(r rune) bool {
	return 0xFE00 <= r && r <= 0xFE0F || 0xE0100 <= r && r <= 0xE01EF
}

func regional(r rune) bool { return 0x1F1E6 <= r && r <= 0x1F1FF }

// prepare reads the properties of all characters, sets the mask of the features
// that are on everywhere, and finds the graphemes.
func (b *buffer) prepare(mask uint32) {
	in := b.info
	for i := 0; i < len(in); i++ {
		g := &in[i]
		g.mask = mask
		b.setUni(g)
		if g.r < 0x80 {
			continue
		}
		switch r := g.r; {
		case 0x1F3FB <= r && r <= 0x1F3FF, 0xFF9E <= r && r <= 0xFF9F, 0xE0020 <= r && r <= 0xE007F:
			b.continues(g)
		case i != 0 && regional(r):
			if regional(in[i-1].r) && in[i-1].uni&uniContinuation == 0 {
				b.continues(g)
			}
		case r == 0x200D:
			b.continues(g)
			if i+1 < len(in) && ucd.Lookup(in[i+1].r).Flags&ucd.Pictographic != 0 {
				i++
				in[i].mask = mask
				b.setUni(&in[i])
				b.continues(&in[i])
			}
		case r == 0x2044:
			b.has |= hasFraction
		}
	}
}

func (b *buffer) continues(g *info) {
	b.has |= hasContinuations
	g.uni |= uniContinuation
}

// graphemes makes a cluster of each grapheme.
func (b *buffer) graphemes() {
	if b.has&hasContinuations == 0 {
		return
	}
	start := 0
	for i := 1; i <= len(b.info); i++ {
		if i == len(b.info) || b.info[i].uni&uniContinuation == 0 {
			b.merge(start, i)
			start = i
		}
	}
}
