package forma

import (
	"slices"
	"unicode/utf8"

	"github.com/timzifer/forma/bidi"
	"github.com/timzifer/forma/internal/ucd"
	"github.com/timzifer/forma/segment"
	"github.com/timzifer/forma/shaping"
)

// lines breaks the clusters of a paragraph into lines.
func (e *Engine) lines(next int, more bool) {
	l, p := e.l, &e.p
	e.buf = e.buf[:0]
	taken, first := 0, true
	if len(e.clusters) == 0 {
		e.line(nil, int32(e.par[0]), next, true, true)
		l.truncated = more && p.MaxLines > 0 && len(l.lines) >= p.MaxLines
		return
	}
	for {
		last := p.MaxLines > 0 && len(l.lines) == p.MaxLines-1
		width := float64(p.Width) - e.indent(first)
		cut := e.fill(&taken, width)
		rest := cut < len(e.buf) || taken < len(e.clusters)
		switch {
		case last && (rest || more):
			l.truncated = true
			if p.Ellipsis != "" {
				cut = e.ellipsis(&taken, width)
			}
		case p.Wrap == None && p.Width > 0 && p.Ellipsis != "" && !e.fits(e.buf, width):
			l.truncated = true
			cut = e.ellipsis(&taken, width)
			rest = false
		}
		end, done := next, !rest || last
		if !done {
			if cut == len(e.buf) {
				e.pull(&taken)
			}
			end = int(e.buf[cut].start)
		}
		e.line(e.buf[:cut], e.buf[0].start, end, first, done)
		if done {
			return
		}
		e.buf = append(e.buf[:0], e.buf[cut:]...)
		first = false
	}
}

func (e *Engine) indent(first bool) float64 {
	if v := float64(e.p.Indent); first == (v > 0) {
		return max(v, -v)
	}
	return 0
}

// slack is how much a line may be wider than its place, so that text fits in
// the width it was measured to have.
func slack(width float64) float64 { return 1.0/1024 + float64(width/(1<<20)) }

// fits reports whether the clusters fit without the spaces at their end.
func (e *Engine) fits(cs []cluster, width float64) bool {
	x, end := 0.0, 0.0
	for i := range cs {
		c := &cs[i]
		if c.flags&isTab != 0 {
			c.adv = e.tab(x, c)
		}
		if x += c.adv; c.flags&isSpace == 0 {
			end = x
		}
	}
	return end <= width+slack(width)
}

// tab returns the width of a tab that begins at x.
func (e *Engine) tab(x float64, c *cluster) float64 {
	for _, t := range e.p.Tabs {
		if float64(t) > x+1.0/1024 {
			return float64(t) - x
		}
	}
	it := &e.items[e.pieces[c.piece].item]
	w := float64(e.p.TabWidth)
	if !(w > 0) && e.p.Cell > 0 {
		w = 8 * float64(e.p.Cell)
	}
	if !(w > 0) && it.font != nil {
		st := &e.l.styles[it.style]
		w = 8 * (float64(float64(it.font.Advance(it.font.Glyph(' ')))*it.scale) + float64(st.WordSpacing) + float64(st.LetterSpacing))
	}
	if !(w > 0) {
		return 0
	}
	n := int((x + 1.0/1024) / w)
	return float64(float64(n+1)*w) - x
}

// pull adds the next cluster of the paragraph to the line.
func (e *Engine) pull(taken *int) bool {
	if *taken == len(e.clusters) {
		return false
	}
	e.buf = append(e.buf, e.clusters[*taken])
	*taken++
	return true
}

func (e *Engine) mayBreak(c *cluster) bool {
	return e.p.Wrap == Anywhere || e.l.breaks[c.start]&segment.Line != 0
}

// fill collects clusters for a line and returns how many there are on it. What
// follows them stays in the buffer.
func (e *Engine) fill(taken *int, width float64) int {
	wrap := e.p.Width > 0 && e.p.Wrap != None
	limit := width + slack(width)
	x, best, over := 0.0, 0, false
	if len(e.buf) == 0 {
		e.pull(taken)
	}
	e.begin()
	for i := 0; ; i++ {
		if i == len(e.buf) && !e.pull(taken) {
			return len(e.buf)
		}
		c := &e.buf[i]
		if c.flags&isTab != 0 {
			c.adv = e.tab(x, c)
		}
		if !wrap {
			x += c.adv
			continue
		}
		if i > 0 && e.mayBreak(c) {
			if over {
				return e.cut(taken, i, c.start)
			}
			if p := &e.buf[i-1]; p.flags&isHyphen == 0 || x+e.hyphenWidth(p) <= limit {
				best = i
			}
		}
		if c.flags&isSpace == 0 && x+c.adv > limit {
			// A bracket may fit without its empty half.
			narrow := false
			if w := e.room(c); w > 0 && x+c.adv-w <= limit {
				if narrow = true; i+1 == len(e.buf) && !e.pull(taken) || e.mayBreak(&e.buf[i+1]) {
					best = i + 1
				}
			}
			// A cut can change glyphs, and then the text before it may no longer
			// fit.
			for best > 0 {
				at := int32(0)
				if best < len(e.buf) {
					at = e.buf[best].start
				}
				if k := e.cut(taken, best, at); e.canEnd(k, width) {
					return k
				}
				e.uncut()
				for best = min(best, len(e.buf)) - 1; best > 0 && !e.mayBreak(&e.buf[best]); best-- {
				}
			}
			if e.p.Wrap != WholeWords && !over {
				if narrow {
					if k := e.cut(taken, i+1, e.buf[i].end); e.canEnd(k, width) {
						return k
					}
					e.uncut()
				}
				return e.split(taken, i, width)
			}
			over = true
		}
		x += c.adv
	}
}

// canEnd reports whether the first k clusters fit on a line that ends there.
func (e *Engine) canEnd(k int, width float64) bool {
	if c := &e.buf[k-1]; c.flags&isHyphen != 0 {
		width -= e.hyphenWidth(c)
	}
	if e.fits(e.buf[:k], width) {
		return true
	}
	if len(e.ends) == 0 {
		return false
	}
	for k--; k > 0 && e.buf[k].flags&isSpace != 0; k-- {
	}
	c := &e.buf[k]
	w := e.room(c)
	if w == 0 {
		return false
	}
	c.adv -= w
	if !e.fits(e.buf[:k+1], width) {
		c.adv += w
		return false
	}
	c.flags |= isTrimmed
	return true
}

// uncut takes back the last cut.
func (e *Engine) uncut() {
	if n := len(e.alt); n > 0 {
		e.buf = slices.Replace(e.buf, e.from, e.from+n, e.old...)
	}
}

// split breaks the line between any two characters, as late as they fit. No
// cluster after k does.
func (e *Engine) split(taken *int, k int, width float64) int {
	start := e.buf[0].start
	at := e.buf[k].end
	for {
		// The character before.
		for at--; at > start && e.l.breaks[at]&segment.Grapheme == 0; at-- {
		}
		for k > 0 && e.buf[k].start >= at {
			k--
		}
		if at <= start {
			// Not even one fits.
			for at = start + 1; at < e.buf[0].end && e.l.breaks[at]&segment.Grapheme == 0; {
				at++
			}
			if at == e.buf[0].end {
				if len(e.buf) == 1 && !e.pull(taken) {
					return 1
				}
				return e.cut(taken, 1, at)
			}
			return e.cut(taken, 0, at)
		}
		j := k
		if e.buf[k].end == at {
			if j++; j == len(e.buf) && !e.pull(taken) {
				return j
			}
		}
		if n := e.cut(taken, j, at); e.canEnd(n, width) {
			return n
		}
		e.uncut()
	}
}

// What a cut changes is near it, though every letter of a word may be marked as
// unsafe in a script that joins them. So only a window of the word is shaped
// again, and it has to end with glyphs that are there already: with same
// clusters like before, after the outermost margin ones, which miss what is
// behind the window. If it does not, it is made twice as large, up to widest
// clusters, so that the work stays in proportion to the text with any font.
const (
	margin = 6
	same   = 4
	widest = 2048
)

// window is how large the first one is. Tests compare it with no limit.
var window = 16

// cut makes it possible to break the line at a place in cluster k of the buffer
// or before it, by shaping what is around again if need be. It returns the
// number of clusters before the cut, which can change.
func (e *Engine) cut(taken *int, k int, at int32) int {
	e.alt = e.alt[:0]
	if k == len(e.buf) || e.buf[k].flags&isUnsafe == 0 && at <= e.buf[k].start {
		return k
	}
	inside := at > e.buf[k].start
	item := e.pieces[e.buf[k].piece].item

	from := k
	if !inside {
		from--
	}
	for size := window; ; size *= 2 {
		for n := k - from; from > 0 && e.buf[from].flags&isUnsafe != 0 && n < size; n++ {
			from--
		}
		e.alt = e.shape(e.alt[:0], int(item), e.buf[from].start, at)
		if e.buf[from].flags&isUnsafe == 0 || from == 0 {
			break
		}
		if j := e.meet(from+margin, 1); j > 0 || size >= widest {
			e.alt = slices.Delete(e.alt, 0, j)
			if j > 0 {
				from += margin
			}
			break
		}
	}

	before, pieces := len(e.alt), len(e.pieces)
	to := k + 1
	for size := window; ; size *= 2 {
		for n := to - k; (to < len(e.buf) || e.pull(taken)) && e.joined(to, item) && n < size; n++ {
			to++
		}
		e.alt, e.pieces = e.alt[:before], e.pieces[:pieces]
		e.alt = e.shape(e.alt, int(item), at, e.buf[to-1].end)
		if to == len(e.buf) || !e.joined(to, item) {
			break
		}
		if j := e.meet(to-1-margin, -1); j > before || size >= widest {
			if j > before {
				e.alt = e.alt[:j]
				to -= 1 + margin
			}
			break
		}
	}
	e.from, e.old = from, append(e.old[:0], e.buf[from:to]...)
	e.buf = slices.Replace(e.buf, from, to, e.alt...)
	e.begin()
	return from + before
}

// joined reports whether a cluster goes on with the item and cannot be cut off.
func (e *Engine) joined(k int, item int32) bool {
	c := &e.buf[k]
	return c.flags&isUnsafe != 0 && e.pieces[c.piece].item == item
}

// meet returns which of the clusters of alt is cluster k of the buffer, if it
// and the next ones in a direction have the same glyphs as there, or else 0.
func (e *Engine) meet(k, step int) int {
	if k < 0 || k >= len(e.buf) {
		return 0
	}
	j, found := slices.BinarySearchFunc(e.alt, e.buf[k].start, func(c cluster, at int32) int { return int(c.start - at) })
	if !found {
		return 0
	}
	for n := range same {
		a, b := j+n*step, k+n*step
		if a <= 0 || b < 0 || a >= len(e.alt) || b >= len(e.buf) || !e.equal(&e.alt[a], &e.buf[b]) {
			return 0
		}
	}
	return j
}

// equal reports whether clusters show the same text with the same glyphs.
func (e *Engine) equal(a, b *cluster) bool {
	return a.start == b.start && a.end == b.end && a.flags == b.flags && a.adv == b.adv &&
		slices.EqualFunc(e.pieces[a.piece].glyphs[a.g0:a.g1], e.pieces[b.piece].glyphs[b.g0:b.g1], func(a, b shaping.Glyph) bool {
			a.Cluster, b.Cluster = 0, 0 // they count from other places
			return a == b
		})
}

// extra shapes text that is not in the text of the layout.
func (e *Engine) extra(s string, like *cluster, level bidi.Level) (cluster, float64) {
	it := e.items[e.pieces[like.piece].item]
	st := &e.l.styles[it.style]
	it.level, it.tab, it.stance = level, false, lying
	it.font = st.choose(s)
	if e.p.Writing != Horizontal {
		r, _ := utf8.DecodeRuneInString(s)
		if it.stance = e.stand(st, it.font, r); it.stance == combined {
			it.stance = upright
		}
	}
	if it.font == nil {
		return cluster{}, 0
	}
	it.scale = float64(st.Size) / float64(it.font.UnitsPerEm())
	text, par := e.text, e.par
	e.text, e.par = s, [2]int{0, len(s)}
	e.items = append(e.items, it)
	gs := e.glyphs(&it, st, 0, len(s))
	e.text, e.par = text, par
	e.pieces = append(e.pieces, piece{int32(len(e.items) - 1), 0, gs})
	sum := int64(0)
	for i := range gs {
		sum += it.advance(&gs[i])
	}
	c := cluster{piece: int32(len(e.pieces) - 1), g1: int32(len(gs)), flags: isExtra, adv: float64(sum) * it.scale}
	if e.p.Cell > 0 {
		n := 0
		for range s {
			n++
		}
		c.adv = float64(n) * float64(e.p.Cell)
	}
	return c, c.adv
}

func (e *Engine) hyphen(like *cluster) (cluster, float64) {
	it := &e.items[e.pieces[like.piece].item]
	if it.font != nil && it.font.Glyph(0x2010) == 0 {
		return e.extra("-", like, it.level)
	}
	return e.extra("\u2010", like, it.level)
}

func (e *Engine) hyphenWidth(like *cluster) float64 {
	items, pieces := len(e.items), len(e.pieces)
	_, w := e.hyphen(like)
	e.items, e.pieces = e.items[:items], e.pieces[:pieces]
	return w
}

// ellipsis makes a line of as much of the text as fits with the ellipsis after
// it, and returns the number of clusters.
func (e *Engine) ellipsis(taken *int, width float64) int {
	like := &e.buf[0]
	_, w := e.extra(e.p.Ellipsis, like, e.base)
	k := len(e.buf)
	if e.p.Width > 0 {
		x := 0.0
		limit := width - w + slack(width)
		for k = 0; ; k++ {
			if k == len(e.buf) && !e.pull(taken) {
				break
			}
			c := &e.buf[k]
			if c.flags&isTab != 0 {
				c.adv = e.tab(x, c)
			}
			if x+c.adv > limit {
				break
			}
			x += c.adv
		}
		for k > 0 {
			if k == len(e.buf) {
				break
			}
			n := e.cut(taken, k, e.buf[k].start)
			if e.fits(e.buf[:n], width-w) {
				k = n
				break
			}
			e.uncut()
			k--
		}
	}
	for k > 0 && e.buf[k-1].flags&(isSpace|isTab) != 0 {
		k--
	}
	at := e.buf[0].start
	if k > 0 {
		at = e.buf[k-1].end
		like = &e.buf[k-1]
	} else {
		like = &e.buf[0]
	}
	c, _ := e.extra(e.p.Ellipsis, like, e.base)
	c.start, c.end = at, at
	e.buf = slices.Insert(e.buf, k, c)
	return k + 1
}

// A part is the clusters of a line that make a run.
type part struct {
	from, to int32
	level    bidi.Level
}

// line places clusters on a new line. next is where the text after it begins.
func (e *Engine) line(cs []cluster, start int32, next int, first, last bool) {
	l, p := e.l, &e.p
	n := len(cs)
	if n > 0 && cs[n-1].flags&isHyphen != 0 && !last {
		c, _ := e.hyphen(&cs[n-1])
		c.start, c.end = cs[n-1].end, cs[n-1].end
		// There is room for it: what is behind the line was copied, or is shifted.
		e.buf = slices.Insert(e.buf, n, c)
		cs = e.buf[:n+1]
		defer func(n int) { e.buf = slices.Delete(e.buf, n, n+1) }(n)
		n++
	}
	seen := n
	for seen > 0 && cs[seen-1].flags&isSpace != 0 {
		seen--
	}
	width, trail := 0.0, 0.0
	for i := range cs {
		if i < seen {
			width += cs[i].adv
		} else {
			trail += cs[i].adv
		}
	}

	ln := Line{Start: int(start), End: int(start), Next: next, RTL: e.base&1 != 0}
	if n > 0 {
		ln.End = int(cs[n-1].end)
	}
	ln.runs[0], ln.boxes[0] = int32(len(l.runs)), int32(len(l.boxes))
	indent := e.indent(first)
	if p.Align == Justify && !last && p.Width > 0 {
		width += e.justify(cs[:seen], float64(p.Width)-indent-width)
	}

	// The height is that of the tallest style, but not less than of the first.
	ln.Ascent, ln.Descent = e.height(&l.styles[0], l.styles[0].Font)
	e.parts = e.parts[:0]
	for i := 0; i < n; {
		item := e.pieces[cs[i].piece].item
		it := &e.items[item]
		level := it.level
		if i >= seen || it.tab {
			level = e.base
		}
		j := i + 1
		for j < n && e.pieces[cs[j].piece].item == item && (j >= seen) == (i >= seen) {
			j++
		}
		// Spaces in front of a tab belong to the paragraph as well.
		if it.tab {
			for k := len(e.parts) - 1; k >= 0; k-- {
				q := &e.parts[k]
				if cut := e.spaces(cs, q); cut > q.from && q.level != e.base {
					to := q.to
					q.to = cut
					e.parts = slices.Insert(e.parts, k+1, part{cut, to, e.base})
				} else if cut == q.from {
					q.level = e.base
					continue
				}
				break
			}
		}
		e.parts = append(e.parts, part{int32(i), int32(j), level})
		a, d := e.height(&l.styles[it.style], it.font)
		ln.Ascent, ln.Descent = max(ln.Ascent, a), max(ln.Descent, d)
		i = j
	}
	bidi.Reorder(e.parts, func(q part) bidi.Level { return q.level })

	baseline := l.y + float64(ln.Ascent)
	l.y = baseline + float64(ln.Descent)
	ln.Baseline, ln.Width = float32(baseline), float32(width)
	x := indent
	if ln.RTL {
		x = -trail // the spaces hang out on the left; indent is on the right
	}
	ln.X = float32(indent)
	if ln.RTL {
		ln.X = 0
	}
	for i := range e.parts {
		x = e.run(cs, &e.parts[i], x, baseline)
	}
	ln.runs[1], ln.boxes[1] = int32(len(l.runs)), int32(len(l.boxes))
	l.indents = append(l.indents, float32(indent))
	l.lines = append(l.lines, ln)
}

// spaces returns where the spaces at the end of a part begin.
func (e *Engine) spaces(cs []cluster, q *part) int32 {
	at := q.to
	for at > q.from && cs[at-1].flags&isSpace != 0 {
		at--
	}
	return at
}

// justify widens a line by extra pixels: at spaces, and between characters of
// scripts that are written without them. It returns by how much it did.
func (e *Engine) justify(cs []cluster, extra float64) float64 {
	if !(extra > 0) {
		return 0
	}
	from := 0
	for i := range cs {
		if cs[i].flags&isTab != 0 {
			from = i + 1 // what is before a tab keeps its place
		}
	}
	cs = cs[from:]
	n := 0
	for i := range cs {
		if e.stretches(cs, i) {
			n++
		}
	}
	if n == 0 {
		return 0
	}
	each := extra / float64(n)
	for i := range cs {
		if e.stretches(cs, i) {
			cs[i].adv += each
		}
	}
	return extra
}

// stretches reports whether a justified line can be wider after a cluster.
func (e *Engine) stretches(cs []cluster, i int) bool {
	c := &cs[i]
	if c.flags&isSpace != 0 {
		return true
	}
	if c.flags&isExtra != 0 || c.start == c.end {
		return false
	}
	r, _ := utf8.DecodeRuneInString(e.text[c.start:])
	if r < 0x80 {
		return false
	}
	if r == 0xA0 {
		return true
	}
	return ucd.Lookup(r).Flags&ucd.Wide != 0 && i+1 < len(cs) && cs[i+1].flags&(isExtra|isSpace) == 0 && e.l.breaks[cs[i+1].start]&segment.Line != 0
}

// run places the glyphs of a part from x on and returns where it ends.
func (e *Engine) run(cs []cluster, q *part, x, baseline float64) float64 {
	l := e.l
	it := &e.items[e.pieces[cs[q.from].piece].item]
	st := &l.styles[it.style]
	baseline -= float64(st.Shift)
	if e.central != (it.stance != lying) {
		if e.central {
			baseline += st.middle()
		} else {
			baseline -= st.middle()
		}
	}
	r := Run{Font: it.font, Size: st.Size, Span: st.span, Start: int(cs[q.from].start), End: int(cs[q.to-1].end), Level: q.level,
		X: float32(x), Baseline: float32(baseline), Embolden: st.Embolden, Slant: st.Slant, Upright: it.stance != lying}
	first := int32(len(l.glyphs))
	left := x
	n := q.to - q.from
	for i := range n {
		c := &cs[q.from+i]
		if q.level&1 != 0 {
			c = &cs[q.to-1-i]
		}
		l.boxes = append(l.boxes, box{start: c.start, end: c.end, x: float32(x), width: float32(c.adv), level: q.level})
		pc := &e.pieces[c.piece]
		gs := pc.glyphs[c.g0:c.g1]
		if it.stance != lying {
			e.place(it, st, &r, c, x, baseline)
			x += c.adv
			continue
		}
		sum, pen := int64(0), x
		if c.flags&isTrimmed != 0 {
			pen -= e.front(c)
		}
		for k := range gs {
			sum += int64(gs[k].XAdvance)
		}
		// Added space comes after the character.
		if q.level&1 != 0 {
			pen += c.adv - float64(float64(sum)*it.scale)
		}
		units := int64(0)
		for k := range gs {
			g := &gs[k]
			at := c.start
			if c.flags&isExtra == 0 {
				at = pc.start + g.Cluster
			}
			l.glyphs = append(l.glyphs, Glyph{
				GID: g.GID, Cluster: at,
				X:       float32(pen + float64(float64(units+int64(g.XOffset))*it.scale)),
				Y:       float32(baseline - float64(float64(g.YOffset)*it.scale)),
				Advance: float32(float64(g.XAdvance) * it.scale),
			})
			units += int64(g.XAdvance)
		}
		x += c.adv
	}
	r.Width = float32(x - left)
	l.runs = append(l.runs, r)
	l.spans = append(l.spans, [2]int32{first, int32(len(l.glyphs))})
	return x
}

// finish aligns the lines, now that the widest is known, and gives lines and
// runs their parts of the slices.
func (e *Engine) finish() {
	l, p := e.l, &e.p
	width := p.Width
	for i := range l.lines {
		l.width = max(l.width, l.lines[i].Width)
		if p.Width == 0 {
			width = max(width, l.lines[i].Width+l.indents[i])
		}
	}
	l.box, l.sorted = width, true
	for i := range l.lines {
		ln := &l.lines[i]
		l.sorted = l.sorted && (i == 0 || ln.Bottom() >= l.lines[i-1].Bottom())
		free := width - ln.Width - l.indents[i]
		var shift float32
		switch right := ln.RTL; p.Align {
		case Right:
			shift = free
		case Center:
			shift = free / 2
		case End:
			right = !right
			fallthrough
		case Start, Justify:
			if right {
				shift = free
			}
		}
		// If it is too long, better cut it off at the end than at the start.
		if ln.RTL {
			shift = min(shift, free)
		} else {
			shift = max(shift, 0)
		}
		runs := l.runs[ln.runs[0]:ln.runs[1]]
		for k := range runs {
			r := &runs[k]
			at := l.spans[int(ln.runs[0])+k]
			r.Glyphs = l.glyphs[at[0]:at[1]:at[1]]
			if shift != 0 {
				r.X += shift
				for g := range r.Glyphs {
					r.Glyphs[g].X += shift
				}
			}
		}
		ln.X += shift
		if shift != 0 {
			boxes := l.boxes[ln.boxes[0]:ln.boxes[1]]
			for k := range boxes {
				boxes[k].x += shift
			}
		}
		ln.Runs = runs[:len(runs):len(runs)]
	}
	l.height = float32(l.y)
	if l.writing == VerticalLR {
		l.stack()
	}
}
