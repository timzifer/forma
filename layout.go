package forma

import (
	"math"
	"slices"
	"sort"
	"sync"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/segment"
)

// A Layout is text that was laid out. The zero value is one without lines, where
// every position is at 0. A Layout can be used by several goroutines, as
// long as Engine.Into does not use it again.
type Layout struct {
	text    string
	breaks  []segment.Break // for each byte of text, and its end
	styles  []style
	lines   []Line
	runs    []Run
	spans   [][2]int32 // the glyphs of each run
	glyphs  []Glyph
	boxes   []box
	indents []float32

	y                  float64
	width, height, box float32
	truncated          bool
	writing            Writing
	sorted             bool // no line ends higher up than the one before
}

type style struct {
	Style
	start, end, span int
}

// A box is the place of a cluster. The boxes of a line go from left to right.
type box struct {
	start, end int32
	x, width   float32
	level      uint8
}

func (l *Layout) reset(text string) {
	clear(l.styles)
	clear(l.runs)
	*l = Layout{text: text, breaks: l.breaks, styles: l.styles[:0], lines: l.lines[:0], runs: l.runs[:0], spans: l.spans[:0],
		glyphs: l.glyphs[:0], boxes: l.boxes[:0], indents: l.indents[:0]}
}

// height returns the parts of a line in a font above and below the baseline.
func (s *style) height(f *font.Font) (ascent, descent float32) {
	if f == nil {
		return s.LineHeight * s.Size, 0
	}
	m := f.Metrics()
	scale := s.Size / float32(f.UnitsPerEm())
	ascent, descent = float32(m.Ascent*scale), float32(-m.Descent*scale)
	more := float32(m.LineGap * scale)
	if s.LineHeight > 0 {
		more = float32(s.LineHeight*s.Size) - ascent - descent
	}
	return ascent + more/2 + s.Shift, descent + more/2 - s.Shift
}

// Text returns the text.
func (l *Layout) Text() string { return l.text }

// Metrics returns the size of the layout.
func (l *Layout) Metrics() Metrics {
	m := Metrics{Width: l.width, Height: l.height, Lines: len(l.lines), Truncated: l.truncated}
	if len(l.lines) > 0 {
		m.Baseline = l.lines[0].Baseline
	}
	return m
}

// Lines returns the lines. An Engine always makes at least one. They must not be
// changed.
func (l *Layout) Lines() []Line { return l.lines }

// Runs returns the runs of all lines, each line from left to right. They must
// not be changed.
func (l *Layout) Runs() []Run { return l.runs }

var outlines = sync.Pool{New: func() any { return new(font.Outline) }}

// Bounds returns the rectangle around everything that is drawn. Unlike the
// lines it depends on the shapes of the glyphs.
func (l *Layout) Bounds() Rect {
	o := outlines.Get().(*font.Outline)
	defer outlines.Put(o)
	var out Rect
	some := false
	for i := range l.runs {
		r := &l.runs[i]
		if r.Font == nil {
			continue
		}
		scale := r.Size / float32(r.Font.UnitsPerEm())
		bold := float32(r.Embolden * r.Size)
		for _, g := range r.Glyphs {
			e, ok := r.Font.Extents(o, g.GID)
			if !ok || e.X0 == e.X1 || e.Y0 == e.Y1 {
				continue
			}
			lo, hi := float32(float32(e.Y0*scale)*r.Slant), float32(float32(e.Y1*scale)*r.Slant)
			x0, x1 := float32((float32(e.X0*scale)+min(lo, hi)-bold)*(1-r.Squeeze)), float32((float32(e.X1*scale)+max(lo, hi)+bold)*(1-r.Squeeze))
			y0, y1 := -float32(e.Y1*scale)-bold, bold-float32(e.Y0*scale)
			if r.Upright {
				x0, y0, x1, y1 = y0, -x1, y1, -x0
			}
			b := Rect{g.X + x0, g.Y + y0, g.X + x1, g.Y + y1}
			if !some {
				some, out = true, b
			}
			out = Rect{min(out.X0, b.X0), min(out.Y0, b.Y0), max(out.X1, b.X1), max(out.Y1, b.Y1)}
		}
	}
	return out
}

// A Position is a place for a caret: between two characters, or at an end.
//
// Where a line is broken, and where the direction changes, the end of what is
// before an offset and the start of what is after it are at different places.
// Upstream chooses the first.
type Position struct {
	Offset   int
	Upstream bool
}

// A Caret is a line on the screen for a position.
type Caret struct {
	X, Top, Bottom float32
	Line           int  // its number
	RTL            bool // the text there goes from right to left
}

// snap returns the start of the character that at is in.
func (l *Layout) snap(at int) int {
	at = min(max(at, 0), len(l.text))
	for at > 0 && l.breaks[at]&segment.Grapheme == 0 {
		at--
	}
	return at
}

// lineOf returns the line of a position.
func (l *Layout) lineOf(p Position) int {
	i, found := slices.BinarySearchFunc(l.lines, p.Offset, func(ln Line, at int) int { return ln.Start - at })
	if !found {
		i--
	}
	// A line that starts where the last ends, without a line feed.
	if found && p.Upstream && i > 0 && l.lines[i-1].End == p.Offset {
		i--
	}
	return max(i, 0)
}

// part counts the characters of a box, and those of them before at.
func (l *Layout) part(b *box, at int) (n, before int) {
	for i := int(b.start); i < int(b.end); i++ {
		if i == int(b.start) || l.breaks[i]&segment.Grapheme != 0 {
			if n++; i < at {
				before++
			}
		}
	}
	return max(n, 1), before
}

func (l *Layout) boxesOf(ln *Line) []box { return l.boxes[ln.boxes[0]:ln.boxes[1]] }

// edge returns where in a line the start of the character at an offset is, or
// with upstream the end of the one before it.
func (l *Layout) edge(ln *Line, at int, upstream bool) (x float32, rtl, ok bool) {
	boxes := l.boxesOf(ln)
	for i := range boxes {
		b := &boxes[i]
		if b.start == b.end || at < int(b.start) || at > int(b.end) || at == int(b.start) && upstream || at == int(b.end) && !upstream {
			continue
		}
		n, before := l.part(b, at)
		x = float32(b.width * float32(before) / float32(n))
		if rtl = b.level&1 != 0; rtl {
			x = b.width - x
		}
		return b.x + x, rtl, true
	}
	return 0, false, false
}

// Caret returns the place of a caret.
func (l *Layout) Caret(p Position) Caret {
	if len(l.lines) == 0 {
		return Caret{}
	}
	p.Offset = l.snap(p.Offset)
	i := l.lineOf(p)
	ln := &l.lines[i]
	c := Caret{Top: ln.Top(), Bottom: ln.Bottom(), Line: i, RTL: ln.RTL}
	at := min(p.Offset, ln.End)
	if x, rtl, ok := l.edge(ln, at, p.Upstream); ok {
		c.X, c.RTL = x, rtl
	} else if x, rtl, ok := l.edge(ln, at, !p.Upstream); ok {
		c.X, c.RTL = x, rtl
	} else if c.X = ln.X; ln.RTL != (at > ln.Start) {
		c.X += ln.Width
	}
	return c
}

// lineAt returns the line at a height.
func (l *Layout) lineAt(y float32) int {
	if l.writing == VerticalLR {
		// The first line is at the bottom.
		if l.sorted {
			i := sort.Search(len(l.lines), func(i int) bool { return y >= l.lines[i].Top() })
			return min(i, len(l.lines)-1)
		}
		for i := range l.lines {
			if y >= l.lines[i].Top() {
				return i
			}
		}
		return len(l.lines) - 1
	}
	if l.sorted {
		i := sort.Search(len(l.lines), func(i int) bool { return y < l.lines[i].Bottom() })
		return min(i, len(l.lines)-1)
	}
	for i := range l.lines {
		if y < l.lines[i].Bottom() {
			return i
		}
	}
	return len(l.lines) - 1
}

// HitTest returns the position nearest to a point.
func (l *Layout) HitTest(x, y float32) Position { return l.hit(l.lineAt(y), x) }

func (l *Layout) hit(i int, x float32) Position {
	if len(l.lines) == 0 {
		return Position{}
	}
	ln := &l.lines[i]
	boxes := l.boxesOf(ln)
	best := -1
	for k := range boxes {
		if b := &boxes[k]; b.start != b.end {
			if best = k; x < b.x+b.width {
				break
			}
		}
	}
	if best < 0 {
		return Position{Offset: ln.Start}
	}
	b := &boxes[best]
	n, _ := l.part(b, 0)
	k := 0
	if b.width > 0 {
		t := min(max((x-b.x)/b.width, 0), 1)
		if b.level&1 != 0 {
			t = 1 - t
		}
		k = min(int(float32(t*float32(n))+0.5), n)
	}
	// The k-th boundary between the characters of the box.
	at := int(b.start)
	for ; k > 0; k-- {
		for at++; at < int(b.end) && l.breaks[at]&segment.Grapheme == 0; {
			at++
		}
	}
	return l.settle(Position{at, at == int(b.end)}, i)
}

// settle prefers a position that is not upstream if it is at the same place.
func (l *Layout) settle(p Position, line int) Position {
	if p.Upstream {
		q := Position{Offset: p.Offset}
		if a, b := l.Caret(p), l.Caret(q); a.Line == b.Line && a.X-b.X < 1.0/64 && b.X-a.X < 1.0/64 {
			return q
		}
	}
	return p
}

// Selection returns the rectangles behind the text from start to end, line by
// line. A line without characters has none: how wide to mark it is up to the
// caller, who finds it in Lines.
func (l *Layout) Selection(start, end int) []Rect { return l.AppendSelection(nil, start, end) }

// AppendSelection is Selection with the memory of dst.
func (l *Layout) AppendSelection(dst []Rect, start, end int) []Rect {
	if start > end {
		start, end = end, start
	}
	start, end = l.snap(start), l.snap(end)
	i := sort.Search(len(l.lines), func(i int) bool { return l.lines[i].Next > start })
	for ; i < len(l.lines) && l.lines[i].Start < end; i++ {
		ln := &l.lines[i]
		first := len(dst)
		boxes := l.boxesOf(ln)
		for k := range boxes {
			b := &boxes[k]
			if b.start == b.end || int(b.end) <= start || int(b.start) >= end {
				continue
			}
			x0, x1 := b.x, b.x+b.width
			if int(b.start) < start || int(b.end) > end {
				n, from := l.part(b, start)
				_, to := l.part(b, end)
				x0, x1 = float32(b.width*float32(from)/float32(n)), float32(b.width*float32(to)/float32(n))
				if b.level&1 != 0 {
					x0, x1 = b.width-x1, b.width-x0
				}
				x0, x1 = b.x+x0, b.x+x1
			}
			if n := len(dst); n > first && x0-dst[n-1].X1 < 1.0/64 {
				dst[n-1].X1 = x1
				continue
			}
			dst = append(dst, Rect{x0, ln.Top(), x1, ln.Bottom()})
		}
	}
	return dst
}

// Next returns the offset after the character at an offset.
func (l *Layout) Next(at int) int { return l.seek(at, segment.Grapheme) }

// Previous returns the offset of the character before an offset.
func (l *Layout) Previous(at int) int { return l.seekBack(at, segment.Grapheme) }

func (l *Layout) seek(at int, b segment.Break) int {
	at = max(at, 0)
	for at++; at < len(l.text) && l.breaks[at]&b == 0; {
		at++
	}
	return min(at, len(l.text))
}

func (l *Layout) seekBack(at int, b segment.Break) int {
	at = min(at, len(l.text))
	for at--; at > 0 && l.breaks[at]&b == 0; {
		at--
	}
	return max(at, 0)
}

// Word returns the word, the spaces or the punctuation at an offset.
func (l *Layout) Word(at int) (start, end int) {
	if len(l.text) == 0 {
		return 0, 0
	}
	at = l.snap(at)
	if at == len(l.text) {
		at = l.Previous(at)
	}
	start = at
	if l.breaks[at]&segment.Word == 0 {
		start = l.seekBack(at, segment.Word)
	}
	return start, l.seek(start, segment.Word)
}

// NextWord returns where the word at an offset or after it ends.
func (l *Layout) NextWord(at int) int {
	for at < len(l.text) {
		end := l.seek(at, segment.Word)
		if segment.IsWord(l.text[max(at, 0):end]) {
			return end
		}
		at = end
	}
	return len(l.text)
}

// PreviousWord returns where the word before an offset starts.
func (l *Layout) PreviousWord(at int) int {
	at = min(at, len(l.text))
	for at > 0 {
		start := l.seekBack(at, segment.Word)
		if segment.IsWord(l.text[start:at]) {
			return start
		}
		at = start
	}
	return 0
}

// Left returns the position one character to the left on the screen, and Right
// the one to the right. At the edge of a line they go on to the next or the one
// before, as the first paragraph is read, and enter it from its other edge. At
// the last edge they stay.
func (l *Layout) Left(p Position) Position  { return l.step(p, true) }
func (l *Layout) Right(p Position) Position { return l.step(p, false) }

func (l *Layout) step(p Position, left bool) Position {
	if len(l.lines) == 0 {
		return Position{}
	}
	p.Offset = l.snap(p.Offset)
	c := l.Caret(p)
	ln := &l.lines[c.Line]
	boxes := l.boxesOf(ln)
	const near = 1.0 / 64
	// The nearest edge of a character beyond the caret.
	best, found, at := float32(0), false, Position{}
	for i := range boxes {
		b := &boxes[i]
		if b.start == b.end || !left && b.x+b.width < c.X+near || left && b.x > c.X-near {
			continue
		}
		n, _ := l.part(b, 0)
		off := int(b.start)
		for k := 0; k <= n; k++ {
			x := float32(b.width * float32(k) / float32(n))
			if b.level&1 != 0 {
				x = b.width - x
			}
			x += b.x
			if (!left && x > c.X+near && (!found || x < best)) || (left && x < c.X-near && (!found || x > best)) {
				best, found, at = x, true, Position{off, k == n}
			}
			if k < n {
				off = min(l.seek(off, segment.Grapheme), int(b.end))
			}
		}
	}
	if found {
		return l.settle(at, c.Line)
	}
	// All lines go by the first paragraph. If each went by its own, a caret
	// would run in circles between two of different directions.
	next, edge := c.Line-1, float32(math.Inf(-1))
	if left == l.lines[0].RTL {
		next = c.Line + 1
	}
	if left {
		edge = float32(math.Inf(1))
	}
	if next < 0 || next >= len(l.lines) {
		return p
	}
	return l.hit(next, edge)
}

// Vertical returns the position some lines further on, or back if lines is
// negative, that is nearest to x. A caller keeps x while a caret moves up and
// down. Beyond the first and the last line are the ends of the text.
func (l *Layout) Vertical(p Position, x float32, lines int) Position {
	if len(l.lines) == 0 {
		return Position{}
	}
	i := l.lineOf(Position{l.snap(p.Offset), p.Upstream}) + lines
	if i < 0 {
		return Position{}
	}
	if i >= len(l.lines) {
		return Position{len(l.text), false}
	}
	return l.hit(i, x)
}

// LineStart returns the start of the line of a position.
func (l *Layout) LineStart(p Position) Position {
	if len(l.lines) == 0 {
		return Position{}
	}
	return Position{Offset: l.lines[l.lineOf(Position{l.snap(p.Offset), p.Upstream})].Start}
}

// LineEnd returns the end of the line of a position.
func (l *Layout) LineEnd(p Position) Position {
	if len(l.lines) == 0 {
		return Position{}
	}
	i := l.lineOf(Position{l.snap(p.Offset), p.Upstream})
	return l.settle(Position{l.lines[i].End, true}, i)
}

// Underline returns the rectangle of a line below the run. In vertical text it is to
// the left of it.
func (r *Run) Underline() Rect {
	if r.Font == nil {
		return Rect{}
	}
	m := r.Font.Metrics()
	if r.Upright {
		return r.rule(-(m.Ascent-m.Descent)/2, m.UnderlineThickness)
	}
	return r.rule(m.UnderlinePosition, m.UnderlineThickness)
}

// Strikeout returns the rectangle of a line through the run.
func (r *Run) Strikeout() Rect {
	if r.Font == nil {
		return Rect{}
	}
	m := r.Font.Metrics()
	if r.Upright {
		return r.rule(m.StrikeoutThickness/2, m.StrikeoutThickness)
	}
	return r.rule(m.StrikeoutPosition, m.StrikeoutThickness)
}

func (r *Run) rule(top, thickness float32) Rect {
	scale := r.Size / float32(r.Font.UnitsPerEm())
	y := r.Baseline - float32(top*scale)
	return Rect{r.X, y, r.X + r.Width, y + float32(thickness*scale)}
}
