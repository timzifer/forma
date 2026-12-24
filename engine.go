package forma

import (
	"hash/maphash"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/timzifer/forma/bidi"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/ucd"
	"github.com/timzifer/forma/segment"
	"github.com/timzifer/forma/shaping"
)

// DefaultCache is the size of the cache of an Engine in bytes.
const DefaultCache = 4 << 20

// An Engine makes layouts. The zero value is ready to use. It keeps the glyphs
// of texts it has seen, so that another layout with them costs little, and must
// not be used by several goroutines at the same time.
type Engine struct {
	// CacheBytes limits the memory for glyphs that are kept, about. Zero is
	// DefaultCache, and less than zero keeps none.
	CacheBytes int
	// Dictionaries find the words of Thai, Lao, Khmer and Burmese, for breaks of
	// lines and for movement by words. Package words has them.
	Dictionaries []*segment.Dictionary

	cache  cache
	shaper shaping.Shaper
	seg    segment.Segmenter
	bidi   bidi.Paragraph
	levels []bidi.Level
	feats  []shaping.Feature
	open   []open
	arena  []shaping.Glyph // glyphs that are not in the cache

	text     string
	l        *Layout
	p        Paragraph
	par      [2]int // the present paragraph in the text
	base     bidi.Level
	items    []item
	pieces   []piece
	clusters []cluster // of the paragraph
	buf      []cluster // of the line and after it
	alt, old []cluster // of the last cut
	from     int
	parts    []part
	central  bool          // the baseline is in the middle of the line
	turns    map[turn]bool // which characters fonts have for vertical text
	halves   map[halfKey]half
	marks    bool   // there are characters that can lose their empty half
	trims    []trim // those that do
	ends     []trim // those that do at the end of a line
}

// An item is a piece of a paragraph that is shaped at once.
type item struct {
	start, end int32
	style      int32
	level      bidi.Level
	tab        bool
	stance     stance
	script     ucd.Script
	font       *font.Font
	scale      float64
}

// A piece is what came out of shaping an item or a part of it.
type piece struct {
	item   int32
	start  int32 // what the clusters of the glyphs count from
	glyphs []shaping.Glyph
}

// A cluster is the least text that has glyphs of its own, one or more
// characters.
type cluster struct {
	start, end int32
	piece      int32
	g0, g1     int32
	flags      uint8
	adv        float64
}

const (
	isSpace uint8 = 1 << iota
	isTab
	isUnsafe // the text cannot be cut before it without shaping it again
	isHyphen // a soft one
	isExtra  // not from the text
	isTrimmed
)

// Layout lays out text in one style.
func (e *Engine) Layout(text string, st Style, p Paragraph) *Layout {
	l := new(Layout)
	e.Into(l, text, st, nil, p)
	return l
}

// LayoutSpans lays out text in several styles. Spans must be in order and not
// overlap; between them text has the style st.
func (e *Engine) LayoutSpans(text string, st Style, spans []Span, p Paragraph) *Layout {
	l := new(Layout)
	e.Into(l, text, st, spans, p)
	return l
}

// Into is LayoutSpans with the memory of a layout that is no longer needed. If
// the text is in the cache and l is large enough, it allocates nothing.
func (e *Engine) Into(l *Layout, text string, st Style, spans []Span, p Paragraph) {
	if len(text) > math.MaxInt32/2 {
		text = text[:math.MaxInt32/2]
	}
	l.reset(text)
	l.styles = append(l.styles, style{Style: st})
	at := 0
	for i := range spans {
		s := &spans[i]
		if start, end := max(s.Start, at), min(s.End, len(text)); start < end {
			l.styles = append(l.styles, style{s.Style, start, end, i})
			at = end
		}
	}
	l.styles[0].span = -1
	e.seg.Dictionaries = e.Dictionaries
	l.breaks = e.seg.Breaks(l.breaks, text)
	e.text, e.l, e.p = text, l, p
	e.arena = e.arena[:0]
	if !(e.p.Width > 0) {
		e.p.Width = 0
	}
	l.writing = p.Writing
	e.central = p.Writing != Horizontal && st.Orientation != Sideways
	if e.p.Direction == Auto && p.Writing != Horizontal && st.Orientation == Upright {
		e.p.Direction = LTR
	}
	next := 1 // of the styles
	for start := 0; ; {
		end := start
		for end < len(text) {
			if end++; l.breaks[end]&segment.Must != 0 {
				break
			}
		}
		stop := end - lineFeed(text, start, end)
		if end-stop == 1 && text[stop] == '\n' && stop > start && text[stop-1] == '\r' {
			stop--
		}
		more := end < len(text) || stop < end
		next = e.paragraph(start, stop, end, next, more)
		if start = end; !more || l.truncated {
			break
		}
	}
	e.finish()
	e.text, e.l, e.p = "", nil, Paragraph{}
	clear(e.items)
	clear(e.pieces)
}

// lineFeed returns the size of the character before end if it ends a line.
func lineFeed(s string, start, end int) int {
	if start == end {
		return 0
	}
	r, n := utf8.DecodeLastRuneInString(s[start:end])
	switch r {
	case '\n', '\r', '\v', '\f', 0x85, 0x2028, 0x2029:
		return n
	}
	return 0
}

// paragraph lays out the text from start to stop, which ends with a line feed
// up to end if more follows. next is the first style that can begin in it.
func (e *Engine) paragraph(start, stop, end, next int, more bool) int {
	l := e.l
	e.par = [2]int{start, stop}
	e.items, e.pieces, e.clusters = e.items[:0], e.pieces[:0], e.clusters[:0]
	text := e.text[start:stop]
	e.levels = e.bidi.Resolve(e.levels, text, bidi.Direction(e.p.Direction))
	e.base = e.bidi.Base()
	next = e.itemize(next)
	e.trim()
	for i := range e.items {
		it := &e.items[i]
		if it.tab {
			e.pieces = append(e.pieces, piece{item: int32(i)})
			e.clusters = append(e.clusters, cluster{start: it.start, end: it.end, piece: int32(len(e.pieces) - 1), flags: isTab})
			continue
		}
		e.clusters = e.shape(e.clusters, i, it.start, it.end)
	}
	if start > 0 {
		l.y += float64(e.p.Spacing)
	}
	e.lines(end, more)
	return next
}

// itemize splits the paragraph where the style, the direction, the script or
// the font changes. Characters are kept in one piece.
func (e *Engine) itemize(next int) int {
	l, start, stop := e.l, e.par[0], e.par[1]
	text := e.text
	script, known := ucd.Common, false
	vertical := e.p.Writing != Horizontal
	first := 0 // of the items whose script is not known yet
	e.open, e.marks = e.open[:0], false
	for i := start; i < stop; {
		j := i + 1
		for j < stop && l.breaks[j]&segment.Grapheme == 0 {
			j++
		}
		for next < len(l.styles) && l.styles[next].end <= i {
			next++
		}
		st := 0
		if next < len(l.styles) && l.styles[next].start <= i {
			st = next
		}
		r, _ := utf8.DecodeRuneInString(text[i:j])
		it := item{start: int32(i), end: int32(j), style: int32(st), level: e.levels[i-start], tab: r == '\t'}
		if s := ucd.Lookup(r).Script; s != ucd.Common && s != ucd.Inherited && s != ucd.Unknown {
			if script = s; !known {
				known = true
				for k := first; k < len(e.items); k++ {
					e.items[k].script = s
				}
			}
		}
		it.script = script
		if r == '(' || r == ')' || r == '[' || r == ']' || r == '{' || r == '}' || r >= 0xAB {
			it.script = e.bracket(r, script)
			e.marks = e.marks || halfWidth(r)
		}
		it.font = l.styles[st].choose(text[i:j])
		if vertical && !it.tab {
			it.stance, it.level = e.pose(st, it.font, r, it.level)
		}
		i = j
		if n := len(e.items); n > 0 {
			p := &e.items[n-1]
			if p.style == it.style && p.level == it.level && p.script == it.script && p.font == it.font && p.stance == it.stance && !p.tab && !it.tab {
				p.end = it.end
				continue
			}
		}
		if it.font != nil {
			it.scale = float64(l.styles[st].Size) / float64(it.font.UnitsPerEm())
		}
		e.items = append(e.items, it)
	}
	return next
}

// open is a bracket that is not closed yet.
type open struct {
	close  rune
	script ucd.Script
}

// bracket returns the script for a character that has none: a closing bracket
// has that of the opening one.
func (e *Engine) bracket(r rune, s ucd.Script) ucd.Script {
	if ucd.Lookup(r).Bidi != ucd.BidiON {
		return s
	}
	other, closes, ok := ucd.Bracket(r)
	if !ok {
		return s
	}
	if !closes {
		if len(e.open) < 32 {
			e.open = append(e.open, open{other, s})
		}
		return s
	}
	for i := len(e.open) - 1; i >= 0; i-- {
		if e.open[i].close == r {
			if e.open[i].script != ucd.Common {
				s = e.open[i].script
			}
			e.open = e.open[:i]
			break
		}
	}
	return s
}

// choose returns the font for a character.
func (s *style) choose(c string) *font.Font {
	if s.Font == nil || len(s.Fallback) == 0 {
		if s.Font == nil && len(s.Fallback) > 0 {
			return s.Fallback[0]
		}
		return s.Font
	}
	if c[0] < 0x80 && len(c) == 1 {
		if c[0] < ' ' || s.Font.Glyph(rune(c[0])) != 0 {
			return s.Font
		}
	}
	// Characters that are pictures by themselves want a font with colours.
	if ucd.IsPicture(c) {
		if s.Font.HasColor() && Covers(s.Font, c) {
			return s.Font
		}
		for _, f := range s.Fallback {
			if f != nil && f.HasColor() && Covers(f, c) {
				return f
			}
		}
	}
	if Covers(s.Font, c) {
		return s.Font
	}
	for _, f := range s.Fallback {
		if f != nil && Covers(f, c) {
			return f
		}
	}
	// Better the letter alone than nothing.
	if r, _ := utf8.DecodeRuneInString(c); s.Font.Glyph(r) == 0 {
		for _, f := range s.Fallback {
			if f != nil && f.Glyph(r) != 0 {
				return f
			}
		}
	}
	return s.Font
}

// Covers reports whether a font can show a character as people see it, which can
// be several in Unicode. An accent may be missing if the font has the letter
// with it, and the other way round, as may whatever cannot be seen by itself. An
// Engine chooses the fonts in Style.Fallback by it.
func Covers(f *font.Font, character string) bool {
	if len(character) == 1 && character[0] < utf8.RuneSelf && f.Glyph(rune(character[0])) != 0 {
		return true
	}
	return ucd.Covered(func(r rune) bool { return f.Glyph(r) != 0 }, character)
}

// joins reports whether letters of a script are written together, so that they
// cannot be moved apart.
func joins(s ucd.Script) bool {
	switch s {
	case ucd.Arabic, ucd.Syriac, ucd.Mongolian, ucd.Nko, ucd.Mandaic, ucd.Adlam, ucd.HanifiRohingya, ucd.PhagsPa:
		return true
	}
	return false
}

// shape shapes a part of an item and appends its clusters to dst.
func (e *Engine) shape(dst []cluster, i int, start, end int32) []cluster {
	it := &e.items[i]
	st := &e.l.styles[it.style]
	n := int32(len(e.pieces))
	glyphs := e.glyphs(it, st, int(start), int(end))
	e.pieces = append(e.pieces, piece{int32(i), start, glyphs})
	letter := float64(st.LetterSpacing)
	if it.stance != upright && joins(it.script) {
		letter = 0
	}
	first := len(dst)
	if it.stance == combined {
		c := cluster{start: start, end: end, piece: n, g1: int32(len(glyphs)), adv: float64(st.Size) + letter}
		if e.p.Cell > 0 {
			c.adv = 2 * float64(e.p.Cell)
		}
		return append(dst, c)
	}
	step, g := 1, 0
	if it.level&1 != 0 {
		step, g = -1, len(glyphs)-1
	}
	for g >= 0 && g < len(glyphs) {
		at := glyphs[g].Cluster
		c := cluster{start: start + at, piece: n, g0: int32(g), g1: int32(g)}
		sum := int64(0)
		for g >= 0 && g < len(glyphs) && glyphs[g].Cluster == at {
			sum += it.advance(&glyphs[g])
			if glyphs[g].Flags&shaping.UnsafeToBreak != 0 {
				c.flags |= isUnsafe
			}
			g += step
		}
		if step > 0 {
			c.g1 = int32(g)
		} else {
			c.g0, c.g1 = int32(g+1), c.g1+1
		}
		c.adv = float64(sum) * it.scale
		if len(dst) > first && (e.l.breaks[c.start]&segment.Grapheme == 0 || sum == 0 && e.zeroLetter(c.start)) {
			// It belongs to the character before, or it is part of a ligature
			// that the font made of a glyph and one without a width.
			p := &dst[len(dst)-1]
			p.g0, p.g1 = min(p.g0, c.g0), max(p.g1, c.g1)
			p.adv += c.adv
			continue
		}
		dst = append(dst, c)
	}
	if len(dst) == first {
		dst = append(dst, cluster{piece: n})
	}
	dst[first].start = start
	dst[first].flags &^= isUnsafe
	for k := first; k < len(dst); k++ {
		c := &dst[k]
		if c.end = end; k+1 < len(dst) {
			c.end = dst[k+1].start
		}
		s := e.text[c.start:c.end]
		switch r, _ := utf8.DecodeRuneInString(s); {
		case r == ' ' || r == 0xA0:
			c.adv += float64(st.WordSpacing)
			if r == ' ' {
				c.flags |= isSpace
			}
		case r == 0xAD:
			c.flags |= isHyphen
		case r >= 0x1680 && ucd.Lookup(r).Line == ucd.LBBA && ucd.Lookup(r).Category == ucd.Zs:
			c.flags |= isSpace
		case r == 0x200B, r == 0x3000:
			c.flags |= isSpace
		}
		if e.p.Cell > 0 {
			c.adv = float64(e.cells(c.start, c.end)) * float64(e.p.Cell)
		} else {
			c.adv += letter
		}
		if t := find(e.trims, c.start); t != nil && c.start < c.end {
			c.adv -= t.by
			c.flags |= isTrimmed
		}
	}
	return dst
}

// zeroLetter reports whether a letter that has no width is written together with
// the one before it.
func (e *Engine) zeroLetter(at int32) bool {
	r, _ := utf8.DecodeRuneInString(e.text[at:])
	p := ucd.Lookup(r)
	return p.Category == ucd.Lo && p.Joining != ucd.JoinU
}

// cells returns how many cells of a terminal the characters take.
func (e *Engine) cells(start, end int32) (n int) {
	for i, r := range e.text[start:end] {
		if at := start + int32(i); i > 0 && e.l.breaks[at]&segment.Grapheme == 0 {
			if r == 0xFE0F && n > 0 {
				// The picture of a character is wide.
				if last, _ := utf8.DecodeLastRuneInString(e.text[start:at]); ucd.Lookup(last).Flags&(ucd.Wide|ucd.Pictographic) == ucd.Pictographic {
					n++
				}
			}
			continue
		}
		p := ucd.Lookup(r)
		switch {
		case p.Flags&ucd.Wide != 0:
			n += 2
		case p.Category == ucd.Cc || p.Category.Mark() || p.Flags&ucd.Ignorable != 0:
		case p.Grapheme == ucd.GBRegionalIndicator:
			n += 2
		default:
			n++
		}
	}
	return n
}

// glyphs shapes text, or takes it from the cache. The clusters count from start.
func (e *Engine) glyphs(it *item, st *style, start, end int) []shaping.Glyph {
	if it.font == nil {
		return nil
	}
	in := shaping.Input{Font: it.font, Text: e.text[start:end], Script: shaping.MakeTag(it.script.Tag()), Language: st.Language, Size: st.Size}
	if it.level&1 != 0 {
		in.Direction = shaping.RTL
	}
	if it.stance == upright {
		in.Direction += shaping.TTB - shaping.LTR
	}
	e.feats = append(e.feats[:0], st.Features...)
	for i := range e.feats {
		e.feats[i].Start, e.feats[i].End = 0, 0
	}
	if it.stance == upright && joins(it.script) {
		// Letters that stand on top of each other are not joined.
		for _, t := range alone {
			e.feats = append(e.feats, shaping.Feature{Tag: t})
		}
	} else if st.LetterSpacing != 0 && !joins(it.script) {
		e.feats = append(e.feats, shaping.Feature{Tag: liga}, shaping.Feature{Tag: clig}, shaping.Feature{Tag: dlig})
	}
	if in.Features = e.feats; it.stance == combined {
		return e.combine(it, st, &in)
	}
	if e.inWord(start) || e.inWord(end) {
		// What is around has an influence.
		a, b := max(e.par[0], start-64), min(e.par[1], end+64)
		for a > e.par[0] && !utf8.RuneStart(e.text[a]) {
			a--
		}
		for b < e.par[1] && !utf8.RuneStart(e.text[b]) {
			b++
		}
		in.Text, in.Start, in.End = e.text[a:b], start-a, end-a
		n := len(e.arena)
		e.arena = e.shaper.Shape(e.arena, &in)
		out := e.arena[n:len(e.arena):len(e.arena)]
		for i := range out {
			out[i].Cluster -= int32(start - a)
		}
		return out
	}
	return e.cache.shape(e, &in)
}

var (
	liga = shaping.MakeTag("liga")
	clig = shaping.MakeTag("clig")
	dlig = shaping.MakeTag("dlig")
	trak = "trak"
)

// inWord reports whether there are letters on both sides of a position, or a
// mark that could stand on what is before it.
func (e *Engine) inWord(at int) bool {
	if at <= e.par[0] || at >= e.par[1] || e.text[at] == ' ' || e.text[at-1] == ' ' {
		return false
	}
	a, _ := utf8.DecodeLastRuneInString(e.text[:at])
	b, _ := utf8.DecodeRuneInString(e.text[at:])
	return ucd.Lookup(a).Joining != ucd.JoinU || ucd.Lookup(b).Joining != ucd.JoinU
}

// cache keeps shaped text in two generations. What is used moves to the young
// one, and when that is full, the old one is dropped.
type cache struct {
	seed       maphash.Seed
	young, old map[uint64]*entry
	size       int
}

type entry struct {
	font     uint64
	text     string
	script   shaping.Tag
	dir      shaping.Direction
	size     float32
	language string
	features []shaping.Feature
	glyphs   []shaping.Glyph
}

func (x *entry) is(in *shaping.Input) bool {
	return x.font == in.Font.ID() && x.text == in.Text && x.script == in.Script && x.dir == in.Direction && x.size == in.Size &&
		x.language == in.Language && slices.Equal(x.features, in.Features)
}

func (x *entry) bytes() int { return 160 + len(x.text) + 28*len(x.glyphs) + 32*len(x.features) }

func (c *cache) shape(e *Engine, in *shaping.Input) []shaping.Glyph {
	budget := e.CacheBytes
	if budget == 0 {
		budget = DefaultCache
	}
	if in.Font.Table(trak) == nil {
		in.Size = 0 // it changes nothing
	}
	if budget < 0 {
		n := len(e.arena)
		e.arena = e.shaper.Shape(e.arena, in)
		return e.arena[n:len(e.arena):len(e.arena)]
	}
	if c.young == nil {
		c.seed = maphash.MakeSeed()
		c.young, c.old = map[uint64]*entry{}, map[uint64]*entry{}
	}
	h := maphash.String(c.seed, in.Text)
	mix := func(v uint64) { h = (h ^ v) * 0x9E3779B97F4A7C15; h ^= h >> 29 }
	mix(in.Font.ID())
	mix(uint64(in.Script)<<8 | uint64(in.Direction))
	mix(uint64(math.Float32bits(in.Size)))
	for i := range len(in.Language) {
		mix(uint64(in.Language[i]))
	}
	for _, f := range in.Features {
		mix(uint64(f.Tag)<<32 | uint64(f.Value))
	}
	if x := c.young[h]; x != nil && x.is(in) {
		return x.glyphs
	}
	x := c.old[h]
	if x == nil || !x.is(in) {
		n := len(e.arena)
		e.arena = e.shaper.Shape(e.arena, in)
		out := e.arena[n:len(e.arena):len(e.arena)]
		x = &entry{font: in.Font.ID(), text: in.Text, script: in.Script, dir: in.Direction, size: in.Size, language: in.Language}
		if x.glyphs = out; x.bytes()+28*len(in.Features) > budget/4 {
			return out
		}
		x.text = strings.Clone(in.Text)
		x.features = slices.Clone(in.Features)
		x.glyphs = slices.Clone(out)
		e.arena = e.arena[:n]
	}
	size := x.bytes()
	if c.size+size > budget/2 {
		c.young, c.old = c.old, c.young
		clear(c.young)
		c.size = 0
	}
	c.young[h] = x
	c.size += size
	return x.glyphs
}
