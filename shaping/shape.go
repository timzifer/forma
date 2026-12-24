// Package shaping turns text into the glyphs of a font, by the rules of the
// font and of the script.
//
// It handles text of one font, one script and one direction at a time. Package
// forma splits text into such runs.
//
// The rules for scripts follow HarfBuzz, and so do the results; see NOTICE.
package shaping

import (
	"unicode/utf8"

	"github.com/timzifer/forma/font"
)

// Direction is the direction in which glyphs follow each other.
type Direction uint8

const (
	LTR Direction = iota // left to right
	RTL                  // right to left
	TTB                  // top to bottom
	BTT                  // bottom to top
)

// A Tag names a feature or a script by four letters.
type Tag uint32

// MakeTag makes a tag of a string, filling up with spaces.
func MakeTag(s string) Tag {
	if len(s) < 4 {
		s = (s + "    ")[:4]
	}
	return Tag(tag(s))
}

// String returns the letters of a tag.
func (t Tag) String() string { return unpack(uint32(t)) }

// A Feature turns a feature of the font on, with a value of one or the number
// of an alternative, or off with zero, for the characters from Start up to End.
// With End zero it holds for all of the text.
type Feature struct {
	Tag        Tag
	Value      uint32
	Start, End int
}

func (f *Feature) whole() bool { return f.End == 0 }

// Input is what to shape.
type Input struct {
	Font *font.Font
	// Text is the text, of which the part from Start to End is shaped. What is
	// around it can have an influence on the glyphs. End zero is the end.
	Text       string
	Start, End int

	Direction Direction
	Script    Tag    // as in ISO 15924, such as Latn
	Language  string // as in BCP 47, such as en
	Features  []Feature
	// Size is the size in points, for the few fonts that want space between
	// glyphs by it. Zero is 12.
	Size float32
}

// A Glyph is a glyph with its place. All measures are in units of the font, and
// y grows upwards. Glyphs come in the order from left to right or from top to
// bottom, whatever the direction.
type Glyph struct {
	GID   font.GID
	Flags Flags
	// Cluster is the offset in the text of the first character that the glyph
	// and others with the same offset are for.
	Cluster            int32
	XAdvance, YAdvance int32 // how far to go on after the glyph
	XOffset, YOffset   int32 // how far from there the glyph itself is
}

// Flags of a glyph.
type Flags uint16

// UnsafeToBreak says that before the cluster of this glyph text cannot be cut in
// two without shaping the parts again.
const UnsafeToBreak Flags = 1

// A Shaper shapes text. It reuses its memory, so that after a while it needs no
// more. It must not be used by two goroutines at the same time.
type Shaper struct {
	b       buffer
	a       applier
	f       *layoutFont
	p       *plan
	outline font.Outline
	size    float32
	aat     aatWork
}

const (
	minOps = 16384
	perOps = 1024
	minLen = 16384
	perLen = 64
)

// Shape appends the glyphs for a text to dst.
func (s *Shaper) Shape(dst []Glyph, in *Input) []Glyph {
	start, end := max(in.Start, 0), in.End
	if end == 0 {
		end = len(in.Text)
	}
	end = min(end, len(in.Text))
	if in.Font == nil || start >= end || len(in.Text) > 1<<31-1 {
		return dst
	}
	s.f = layoutOf(in.Font)
	s.p = s.f.plan(&planKey{uint32(in.Script), in.Language, in.Direction, in.Features})
	b := &s.b
	b.reset()
	b.read(in.Text, start, end)
	n := len(b.info)
	b.ops, b.max = max(n*perOps, minOps), max(n*perLen, minLen)
	b.dir = in.Direction
	b.prepare(s.p.global)
	if start == 0 && b.info[0].uniMark() && in.Font.Glyph(0x25CC) != 0 {
		// A mark with nothing before it gets something to stand on.
		b.info = append(b.info, info{})
		copy(b.info[1:], b.info)
		b.info[0] = info{r: 0x25CC, cluster: b.info[1].cluster, mask: b.info[1].mask}
		b.setUni(&b.info[0])
	}
	b.graphemes()
	s.native()
	if f := s.p.model.preprocess; f != nil {
		f(s)
	}
	s.mirror()
	s.normalize()
	s.masks(in)
	if s.p.fallbackMarks {
		s.recategorize()
	}
	s.classes()
	if s.p.morx {
		s.substituteAAT(in)
	} else {
		s.apply(0)
	}
	s.size = in.Size
	s.place()
	if s.p.morx && !s.p.gpos {
		s.dropDeleted()
	}
	s.hide()
	if f := s.p.model.post; f != nil {
		f(s)
	}
	s.spreadFlags()
	for i := range b.info {
		g, p := &b.info[i], &b.pos[i]
		dst = append(dst, Glyph{g.gid, Flags(g.mask & unsafeToBreak), g.cluster, p.xAdv, p.yAdv, p.xOff, p.yOff})
	}
	return dst
}

func (b *buffer) read(text string, start, end int) {
	for i := start; i < end; {
		r, n := rune(text[i]), 1
		if r >= utf8.RuneSelf {
			r, n = utf8.DecodeRuneInString(text[i:end])
		}
		b.info = append(b.info, info{r: r, cluster: int32(i)})
		i += n
	}
	for i := start; i > 0 && b.npre < len(b.pre); b.npre++ {
		r, n := utf8.DecodeLastRuneInString(text[:i])
		b.pre[b.npre] = r
		i -= n
	}
	for i := end; i < len(text) && b.npost < len(b.post); b.npost++ {
		r, n := utf8.DecodeRuneInString(text[i:])
		b.post[b.npost] = r
		i += n
	}
}

// rightToLeft reports the direction of a script. The scripts of Italy were
// written both ways.
func scriptDirection(script uint32) (d Direction, known bool) {
	switch unpack(script) {
	case "Arab", "Hebr", "Syrc", "Thaa", "Cprt", "Khar", "Phnx", "Nkoo", "Lydi", "Avst", "Armi", "Phli", "Prti",
		"Sarb", "Orkh", "Samr", "Mand", "Merc", "Mero", "Mani", "Mend", "Nbat", "Narb", "Palm", "Phlp", "Hatr",
		"Adlm", "Rohg", "Sogo", "Sogd", "Elym", "Chrs", "Yezi", "Ougr", "Gara", "Sidt":
		return RTL, true
	case "Hung", "Ital", "Runr", "Tfng":
		return LTR, false
	}
	return LTR, true
}

// native turns text around that is not in the direction of its script, as fonts
// expect it so.
func (s *Shaper) native() {
	b := &s.b
	want, known := scriptDirection(s.p.key.script)
	if want == RTL && b.dir == LTR {
		// Numbers run from left to right in all scripts.
		number, letter := false, false
		for i := range b.info {
			switch c := b.info[i].category(); {
			case isLetter(c):
				letter = true
			case c == catNd || regional(b.info[i].r):
				number = true
			}
			if letter {
				break
			}
		}
		if number && !letter {
			want = LTR
		}
	}
	if b.dir < TTB && known && b.dir != want || b.dir == BTT {
		b.reverseGraphemes()
		b.dir ^= 1
	}
}

// mirror replaces brackets in text from right to left, and punctuation in
// vertical text, if the font does not do it.
func (s *Shaper) mirror() {
	b, f := &s.b, s.f.font
	d := s.p.key.direction
	if d == RTL || d == BTT {
		for i := range b.info {
			g := &b.info[i]
			if m, ok := mirrored(g.r); ok && f.Glyph(m) != 0 {
				g.r = m
			} else {
				g.mask |= s.p.rtlm
			}
		}
	}
	if d >= TTB && !s.p.hasVert {
		for i := range b.info {
			if v := vertical(b.info[i].r); v != 0 && f.Glyph(v) != 0 {
				b.info[i].r = v
			}
		}
	}
}

func vertical(r rune) rune {
	switch r {
	case 0x2013:
		return 0xFE32
	case 0x2014:
		return 0xFE31
	case 0x2025:
		return 0xFE30
	case 0x2026:
		return 0xFE19
	case 0x3001:
		return 0xFE11
	case 0x3002:
		return 0xFE12
	case 0x3008:
		return 0xFE3F
	case 0x3009:
		return 0xFE40
	case 0x300A:
		return 0xFE3D
	case 0x300B:
		return 0xFE3E
	case 0x300C:
		return 0xFE41
	case 0x300D:
		return 0xFE42
	case 0x300E:
		return 0xFE43
	case 0x300F:
		return 0xFE44
	case 0x3010:
		return 0xFE3B
	case 0x3011:
		return 0xFE3C
	case 0x3014:
		return 0xFE39
	case 0x3015:
		return 0xFE3A
	case 0x3016:
		return 0xFE17
	case 0x3017:
		return 0xFE18
	case 0xFE4F:
		return 0xFE34
	case 0xFF01:
		return 0xFE15
	case 0xFF08:
		return 0xFE35
	case 0xFF09:
		return 0xFE36
	case 0xFF0C:
		return 0xFE10
	case 0xFF1A:
		return 0xFE13
	case 0xFF1B:
		return 0xFE14
	case 0xFF1F:
		return 0xFE16
	case 0xFF3B:
		return 0xFE47
	case 0xFF3D:
		return 0xFE48
	case 0xFF3F:
		return 0xFE33
	case 0xFF5B:
		return 0xFE37
	case 0xFF5D:
		return 0xFE38
	}
	return 0
}

// masks says which features apply to which glyphs.
func (s *Shaper) masks(in *Input) {
	b := &s.b
	if b.has&hasFraction != 0 && s.p.hasFrac {
		s.fractions()
	}
	if f := s.p.model.masks; f != nil {
		f(s)
	}
	for i := range in.Features {
		f := &in.Features[i]
		if f.whole() {
			continue
		}
		pf := s.p.feature(uint32(f.Tag))
		if pf == nil {
			continue
		}
		v := min(f.Value, 1<<30) << pf.shift & pf.mask
		for j := range b.info {
			if g := &b.info[j]; f.Start <= int(g.cluster) && int(g.cluster) < f.End {
				g.mask = g.mask&^pf.mask | v
			}
		}
	}
}

func (s *Shaper) fractions() {
	b, p := &s.b, s.p
	pre, post := p.numr|p.frac, p.frac|p.dnom
	if b.dir&1 != 0 {
		pre, post = post, pre
	}
	in := b.info
	for i := 0; i < len(in); i++ {
		if in[i].r != 0x2044 {
			continue
		}
		start, end := i, i+1
		for start > 0 && in[start-1].category() == catNd {
			start--
		}
		for end < len(in) && in[end].category() == catNd {
			end++
		}
		if start == i || end == i+1 {
			continue
		}
		b.unsafe(start, end)
		for j := start; j < i; j++ {
			in[j].mask |= pre
		}
		in[i].mask |= p.frac
		for j := i + 1; j < end; j++ {
			in[j].mask |= post
		}
		i = end - 1
	}
}

// classes tells apart bases, ligatures and marks.
func (s *Shaper) classes() {
	in := s.b.info
	for i := range in {
		g := &in[i]
		g.lig, g.syllable = 0, 0
		switch {
		case !s.p.fallbackClasses:
			g.props = s.f.glyphProps(g.gid)
		case g.category() == catMn && !g.ignorable():
			g.props = propMark
		default:
			g.props = propBase
		}
	}
}

// place finds the places of the glyphs.
func (s *Shaper) place() {
	b, f := &s.b, s.f.font
	n := len(b.info)
	if cap(b.pos) < n {
		b.pos = make([]pos, n+n/2+16)
	}
	b.pos = b.pos[:n]
	if b.dir < TTB {
		for i := range b.info {
			b.pos[i] = pos{xAdv: int32(f.Advance(b.info[i].gid))}
		}
	} else {
		for i := range b.info {
			g := b.info[i].gid
			x, y := s.f.vorigin(&s.outline, g)
			b.pos[i] = pos{yAdv: -int32(f.VAdvance(g)), xOff: -x, yOff: -y}
		}
	}
	if b.has&hasSpaceFallback != 0 {
		s.spaces()
	}
	p := s.p
	adjust := p.adjustMarks && b.dir&1 == 0
	if p.zeroMarks && p.model.zero == zeroEarly {
		s.zeroMarks(adjust)
	}
	if p.gpos {
		s.apply(1)
	} else if p.kerx {
		s.placeAAT()
	}
	if p.kern {
		s.kern()
	}
	if s.f.aat.trak {
		s.track(s.size)
	}
	if p.zeroMarks && p.model.zero == zeroLate {
		s.zeroMarks(adjust)
	}
	if b.has&hasIgnorables != 0 {
		for i := range b.info {
			if b.info[i].ignorable() {
				q := &b.pos[i]
				q.xAdv, q.yAdv = 0, 0
				if b.dir < TTB {
					q.xOff = 0
				} else {
					q.yOff = 0
				}
			}
		}
	}
	b.settle(b.dir)
	if p.fallbackMarks {
		s.placeMarks(adjust)
	}
	if b.dir&1 != 0 {
		reverse(b.info)
		b.reversePos()
	}
}

func (s *Shaper) zeroMarks(adjust bool) {
	b := &s.b
	for i := range b.info {
		if b.info[i].mark() {
			q := &b.pos[i]
			if adjust {
				q.xOff -= q.xAdv
				q.yOff -= q.yAdv
			}
			q.xAdv, q.yAdv = 0, 0
		}
	}
}

// hide replaces glyphs of characters that are not seen by a space.
func (s *Shaper) hide() {
	b := &s.b
	if b.has&hasIgnorables == 0 {
		return
	}
	space := s.f.font.Glyph(' ')
	if space == 0 {
		b.drop((*info).ignorable)
		return
	}
	for i := range b.info {
		if b.info[i].ignorable() {
			b.info[i].gid = space
		}
	}
}

// spreadFlags gives all glyphs of a cluster the same flags.
func (s *Shaper) spreadFlags() {
	in := s.b.info
	for i := 0; i < len(in); {
		j, m := i+1, in[i].mask
		for ; j < len(in) && in[j].cluster == in[i].cluster; j++ {
			m |= in[j].mask
		}
		for ; i < j; i++ {
			in[i].mask = m
		}
	}
}
