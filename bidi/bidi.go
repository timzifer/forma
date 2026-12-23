// Package bidi finds the direction of text by the Unicode Bidirectional
// Algorithm, UAX #9.
package bidi

import (
	"slices"
	"unicode/utf8"

	"github.com/timzifer/forma/internal/ucd"
)

// A Level is an embedding level. Text of an odd level runs from right to left.
type Level = uint8

// Direction is the direction of a paragraph.
type Direction uint8

const (
	// Auto takes the direction of the first strong character, or left to right.
	Auto Direction = iota
	LTR
	RTL
)

const (
	maxDepth    = 125
	maxBrackets = 63
)

// A Paragraph resolves the levels of one paragraph after another. The zero
// value is ready to use. It keeps its memory and must not be used by several
// goroutines at once.
type Paragraph struct {
	runes   []rune
	at      []int32
	orig    []ucd.Bidi
	class   []ucd.Bidi
	levels  []Level
	embed   []Level // the levels of rules X1 to X8
	next    []int32 // what follows in the same isolating run sequence, or -1
	match   []int32 // the PDI of an isolate initiator, or -1
	last    []int32 // stack of initiators
	pairs   [][2]int32
	open    []bracket
	base    Level
	visited []bool
}

type bracket struct {
	r  rune
	at int32
}

// Base returns the level of the paragraph resolved last.
func (p *Paragraph) Base() Level { return p.base }

// Strong returns the direction that a character has whatever is around it, or
// Auto if it has none, such as a digit or a space.
func Strong(r rune) Direction {
	switch ucd.Lookup(r).Bidi {
	case ucd.BidiL:
		return LTR
	case ucd.BidiR, ucd.BidiAL:
		return RTL
	}
	return Auto
}

// Simple reports whether s has nothing that runs from right to left or that
// changes directions, so that all of it has level 0 unless the paragraph is
// RTL.
func Simple(s string) bool {
	i := 0
	for i < len(s) && s[i] < 0x80 {
		i++
	}
	const other = 1<<ucd.BidiR | 1<<ucd.BidiAL | 1<<ucd.BidiAN | 1<<ucd.BidiLRE | 1<<ucd.BidiRLE | 1<<ucd.BidiLRO |
		1<<ucd.BidiRLO | 1<<ucd.BidiPDF | 1<<ucd.BidiLRI | 1<<ucd.BidiRLI | 1<<ucd.BidiFSI | 1<<ucd.BidiPDI
	for _, r := range s[i:] {
		if r >= 0x590 && other>>ucd.Lookup(r).Bidi&1 != 0 {
			return false
		}
	}
	return true
}

// Resolve returns the level of each byte of s, which is one paragraph. It
// appends them to dst[:0]. Rule L1 is applied as if s was one line; see Trim.
func (p *Paragraph) Resolve(dst []Level, s string, dir Direction) []Level {
	dst = slices.Grow(dst[:0], len(s))[:len(s)]
	if dir != RTL && Simple(s) {
		p.base = 0
		clear(dst)
		return dst
	}
	p.runes, p.at, p.orig = p.runes[:0], p.at[:0], p.orig[:0]
	for i, r := range s {
		p.runes = append(p.runes, r)
		p.at = append(p.at, int32(i))
		p.orig = append(p.orig, ucd.Lookup(r).Bidi)
	}
	p.resolve(dir)
	for i, l := range p.levels {
		end := len(s)
		if i+1 < len(p.at) {
			end = int(p.at[i+1])
		}
		for j := int(p.at[i]); j < end; j++ {
			dst[j] = l
		}
	}
	return dst
}

func isolate(c ucd.Bidi) bool {
	return c == ucd.BidiLRI || c == ucd.BidiRLI || c == ucd.BidiFSI
}

// removed reports the classes that rule X9 takes out.
func removed(c ucd.Bidi) bool {
	switch c {
	case ucd.BidiBN, ucd.BidiLRE, ucd.BidiRLE, ucd.BidiLRO, ucd.BidiRLO, ucd.BidiPDF:
		return true
	}
	return false
}

// first returns the level that the first strong character in a range gives,
// which is rules P2 and P3.
func (p *Paragraph) first(from, to int) Level {
	for i := from; i < to; i++ {
		switch c := p.orig[i]; {
		case c == ucd.BidiL:
			return 0
		case c == ucd.BidiR || c == ucd.BidiAL:
			return 1
		case isolate(c):
			if p.match[i] < 0 {
				return 0
			}
			i = int(p.match[i])
		}
	}
	return 0
}

func (p *Paragraph) resolve(dir Direction) {
	n := len(p.orig)
	p.class = append(p.class[:0], p.orig...)
	p.levels = slices.Grow(p.levels[:0], n)[:n]
	p.match = slices.Grow(p.match[:0], n)[:n]
	p.next = slices.Grow(p.next[:0], n)[:n]

	// BD9
	stack := p.last[:0]
	for i, c := range p.orig {
		p.match[i] = -1
		if isolate(c) {
			stack = append(stack, int32(i))
		} else if c == ucd.BidiPDI && len(stack) > 0 {
			j := stack[len(stack)-1]
			p.match[j], p.match[i] = int32(i), j
			stack = stack[:len(stack)-1]
		}
	}
	p.last = stack[:0]

	switch dir {
	case LTR:
		p.base = 0
	case RTL:
		p.base = 1
	default:
		p.base = p.first(0, n)
	}
	p.explicit()
	p.embed = append(p.embed[:0], p.levels...)
	p.sequences()

	// L1
	reset := true
	for i := n - 1; i >= 0; i-- {
		switch c := p.orig[i]; {
		case c == ucd.BidiB || c == ucd.BidiS:
			p.levels[i], reset = p.base, true
		case c == ucd.BidiWS || isolate(c) || c == ucd.BidiPDI || removed(c):
			if reset {
				p.levels[i] = p.base
			}
		default:
			reset = false
		}
	}
}

// explicit applies rules X1 to X8.
func (p *Paragraph) explicit() {
	type status struct {
		level    Level
		override ucd.Bidi // or ON
		isolate  bool
	}
	var stack [maxDepth + 2]status
	stack[0] = status{p.base, ucd.BidiON, false}
	top := 0
	overIsolate, overEmbed, valid := 0, 0, 0
	for i, c := range p.orig {
		cur := stack[top]
		p.levels[i] = cur.level
		switch c {
		case ucd.BidiRLE, ucd.BidiLRE, ucd.BidiRLO, ucd.BidiLRO, ucd.BidiRLI, ucd.BidiLRI, ucd.BidiFSI:
			rtl := c == ucd.BidiRLE || c == ucd.BidiRLO || c == ucd.BidiRLI
			if c == ucd.BidiFSI {
				end := len(p.orig)
				if p.match[i] >= 0 {
					end = int(p.match[i])
				}
				rtl = p.first(i+1, end) == 1
			}
			iso := isolate(c)
			if iso && cur.override != ucd.BidiON {
				p.class[i] = cur.override
			}
			level := (cur.level + 2) &^ 1
			if rtl {
				level = (cur.level + 1) | 1
			}
			if level <= maxDepth && overIsolate == 0 && overEmbed == 0 {
				s := status{level, ucd.BidiON, iso}
				if c == ucd.BidiRLO {
					s.override = ucd.BidiR
				} else if c == ucd.BidiLRO {
					s.override = ucd.BidiL
				}
				if iso {
					valid++
				} else {
					p.levels[i] = level
				}
				top++
				stack[top] = s
			} else if iso {
				overIsolate++
			} else if overIsolate == 0 {
				overEmbed++
			}
		case ucd.BidiPDI:
			if overIsolate > 0 {
				overIsolate--
			} else if valid > 0 {
				overEmbed = 0
				for !stack[top].isolate {
					top--
				}
				top--
				valid--
			}
			cur = stack[top]
			p.levels[i] = cur.level
			if cur.override != ucd.BidiON {
				p.class[i] = cur.override
			}
		case ucd.BidiPDF:
			if overIsolate > 0 {
			} else if overEmbed > 0 {
				overEmbed--
			} else if !cur.isolate && top > 0 {
				top--
			}
		case ucd.BidiB:
			p.levels[i] = p.base
		case ucd.BidiBN:
		default:
			if cur.override != ucd.BidiON {
				p.class[i] = cur.override
			}
		}
	}
}

// sequences links the characters of each isolating run sequence, rule X10,
// and resolves them.
func (p *Paragraph) sequences() {
	n := len(p.orig)
	p.visited = slices.Grow(p.visited[:0], n)[:n]
	clear(p.visited)
	// What follows a character after those that X9 removes.
	after := int32(-1)
	for i := n - 1; i >= 0; i-- {
		p.next[i] = after
		if !removed(p.orig[i]) {
			after = int32(i)
		}
	}
	prev := -1 // the last character that X9 left
	for i := range n {
		if removed(p.orig[i]) {
			// It gets the level of the one before, for a tidy result.
			if prev >= 0 {
				p.levels[i] = p.levels[prev]
			} else {
				p.levels[i] = p.base
			}
			continue
		}
		if p.visited[i] {
			prev = i
			continue
		}
		p.sequence(i, prev)
		prev = i
	}
	// Levels of removed characters follow what resolved.
	prev = -1
	for i := range n {
		if !removed(p.orig[i]) {
			prev = i
		} else if prev >= 0 {
			p.levels[i] = p.levels[prev]
		}
	}
}

// sequence resolves the isolating run sequence that begins at from. before is
// the character in front of it.
func (p *Paragraph) sequence(from, before int) {
	level := p.embed[from]
	// Change next so that it stays in the sequence: BD13.
	end := from
	for i := int32(from); i >= 0; i = p.next[i] {
		p.visited[i] = true
		end = int(i)
		if nx := p.next[i]; nx < 0 || p.embed[nx] != level {
			p.next[i] = -1
			if isolate(p.orig[i]) {
				p.next[i] = p.match[i]
			}
		}
	}

	prevLevel, nextLevel := p.base, p.base
	if before >= 0 {
		prevLevel = p.embed[before]
	}
	if !isolate(p.orig[end]) {
		for i := end + 1; i < len(p.orig); i++ {
			if !removed(p.orig[i]) {
				nextLevel = p.embed[i]
				break
			}
		}
	}
	dir := func(l Level) ucd.Bidi {
		if l&1 != 0 {
			return ucd.BidiR
		}
		return ucd.BidiL
	}
	sos, eos := dir(max(level, prevLevel)), dir(max(level, nextLevel))
	embed := dir(level)

	p.weak(from, sos)
	p.brackets(from, sos, embed)
	p.neutral(from, sos, eos, embed)

	// I1 and I2
	for i := int32(from); i >= 0; i = p.next[i] {
		switch c := p.class[i]; {
		case level&1 == 0 && c == ucd.BidiR:
			p.levels[i] = level + 1
		case level&1 == 0 && (c == ucd.BidiAN || c == ucd.BidiEN):
			p.levels[i] = level + 2
		case level&1 != 0 && c != ucd.BidiR:
			p.levels[i] = level + 1
		}
	}
}

// weak applies rules W1 to W7.
func (p *Paragraph) weak(from int, sos ucd.Bidi) {
	prev, strong := sos, sos
	last := int32(-1) // the character before i
	for i := int32(from); i >= 0; last, i = i, p.next[i] {
		c := p.class[i]
		if c == ucd.BidiNSM { // W1
			c = prev
			if last >= 0 && (isolate(p.orig[last]) || p.orig[last] == ucd.BidiPDI) && !strongClass(p.class[last]) {
				c = ucd.BidiON
			}
		}
		prev = c
		switch c {
		case ucd.BidiL, ucd.BidiR:
			strong = c
		case ucd.BidiAL: // W3
			strong, c = c, ucd.BidiR
		case ucd.BidiEN: // W2
			if strong == ucd.BidiAL {
				c = ucd.BidiAN
			}
		}
		p.class[i] = c
	}
	// W4: one separator between two numbers.
	for i, last := p.next[from], int32(from); i >= 0; last, i = i, p.next[i] {
		if c := p.class[i]; (c == ucd.BidiES || c == ucd.BidiCS) && p.next[i] >= 0 {
			a, b := p.class[last], p.class[p.next[i]]
			if a == b && (a == ucd.BidiEN || a == ucd.BidiAN && c == ucd.BidiCS) {
				p.class[i] = a
			}
		}
	}
	// W5: terminators next to a number; W6 and W7.
	strong = sos
	afterEN := false
	for i := int32(from); i >= 0; {
		switch c := p.class[i]; c {
		case ucd.BidiET:
			j := i
			for j >= 0 && p.class[j] == ucd.BidiET {
				j = p.next[j]
			}
			to := ucd.BidiON
			if afterEN || j >= 0 && p.class[j] == ucd.BidiEN {
				to = ucd.BidiEN
				if strong == ucd.BidiL {
					to = ucd.BidiL
				}
			}
			for ; i != j; i = p.next[i] {
				p.class[i] = to
			}
			afterEN = false
			continue
		case ucd.BidiES, ucd.BidiCS:
			p.class[i] = ucd.BidiON
		case ucd.BidiL, ucd.BidiR:
			strong = c
		}
		if afterEN = p.class[i] == ucd.BidiEN; afterEN && strong == ucd.BidiL {
			p.class[i] = ucd.BidiL
		}
		i = p.next[i]
	}
}

func strongClass(c ucd.Bidi) bool { return c == ucd.BidiL || c == ucd.BidiR || c == ucd.BidiAL }

// direction returns the direction a class has for the neutral ones around it.
func direction(c ucd.Bidi) ucd.Bidi {
	switch c {
	case ucd.BidiL:
		return ucd.BidiL
	case ucd.BidiR, ucd.BidiAL, ucd.BidiEN, ucd.BidiAN:
		return ucd.BidiR
	}
	return ucd.BidiON
}

// brackets applies rule N0.
func (p *Paragraph) brackets(from int, sos, embed ucd.Bidi) {
	p.open, p.pairs = p.open[:0], p.pairs[:0]
	canon := func(r rune) rune {
		switch r {
		case 0x2329:
			return 0x3008
		case 0x232A:
			return 0x3009
		}
		return r
	}
scan:
	for i := int32(from); i >= 0; i = p.next[i] {
		if p.class[i] != ucd.BidiON || p.orig[i] != ucd.BidiON {
			continue
		}
		other, closes, ok := ucd.Bracket(p.runes[i])
		if !ok {
			continue
		}
		if !closes {
			if len(p.open) == maxBrackets {
				break
			}
			p.open = append(p.open, bracket{canon(other), i})
			continue
		}
		for k := len(p.open) - 1; k >= 0; k-- {
			if p.open[k].r == canon(p.runes[i]) {
				p.pairs = append(p.pairs, [2]int32{p.open[k].at, i})
				p.open = p.open[:k]
				continue scan
			}
		}
	}
	slices.SortFunc(p.pairs, func(a, b [2]int32) int { return int(a[0] - b[0]) })
	// The direction in front of each pair is found on the way.
	context, at := sos, int32(from)
	for _, pr := range p.pairs {
		for ; at != pr[0]; at = p.next[at] {
			if d := direction(p.class[at]); d != ucd.BidiON {
				context = d
			}
		}
		found, opposite := false, false
		for i := p.next[pr[0]]; i != pr[1]; i = p.next[i] {
			if d := direction(p.class[i]); d == embed {
				found = true
				break
			} else if d != ucd.BidiON {
				opposite = true
			}
		}
		to := ucd.BidiON
		switch {
		case found:
			to = embed
		case opposite && context != embed:
			to = context
		case opposite:
			to = embed
		default:
			continue
		}
		for _, i := range pr {
			p.class[i] = to
			// Marks that belong to the bracket go with it.
			for j := p.next[i]; j >= 0 && p.orig[j] == ucd.BidiNSM; j = p.next[j] {
				p.class[j] = to
			}
		}
	}
}

// neutral applies rules N1 and N2.
func (p *Paragraph) neutral(from int, sos, eos, embed ucd.Bidi) {
	before := sos
	for i := int32(from); i >= 0; {
		if d := direction(p.class[i]); d != ucd.BidiON {
			before = d
			i = p.next[i]
			continue
		}
		j, after := i, eos
		for ; j >= 0; j = p.next[j] {
			if d := direction(p.class[j]); d != ucd.BidiON {
				after = d
				break
			}
		}
		to := embed
		if before == after {
			to = before
		}
		for ; i != j; i = p.next[i] {
			p.class[i] = to
		}
	}
}

// Trim gives the spaces at the end of a line, from byte from to len(levels),
// the level of the paragraph, as rule L1 wants for every line. The text is that
// of the line.
func Trim(levels []Level, line string, base Level) {
	end := len(line)
	for i := len(line); i > 0; {
		r, size := utf8.DecodeLastRuneInString(line[:i])
		c := ucd.Lookup(r).Bidi
		if c != ucd.BidiWS && c != ucd.BidiS && c != ucd.BidiB && !isolate(c) && c != ucd.BidiPDI && !removed(c) {
			break
		}
		i -= size
		end = i
	}
	for i := end; i < len(line); i++ {
		levels[i] = base
	}
}

// A Run is a piece of a line with one level.
type Run struct {
	Start, End int
	Level      Level
}

// Runs appends the runs of a line to dst[:0] in the order they are shown, from
// left to right: rule L2.
func Runs(dst []Run, levels []Level) []Run {
	dst = dst[:0]
	for i := 0; i < len(levels); {
		j := i + 1
		for j < len(levels) && levels[j] == levels[i] {
			j++
		}
		dst = append(dst, Run{i, j, levels[i]})
		i = j
	}
	Reorder(dst, func(r Run) Level { return r.Level })
	return dst
}

// Reorder puts the parts of a line, which are in the order of the text, in the
// order they are shown from left to right.
func Reorder[T any](parts []T, level func(T) Level) {
	high, low := Level(0), Level(255)
	for _, x := range parts {
		l := level(x)
		high = max(high, l)
		if l&1 != 0 {
			low = min(low, l)
		}
	}
	for l := high; l >= low && l > 0; l-- {
		for i := 0; i < len(parts); {
			if level(parts[i]) < l {
				i++
				continue
			}
			j := i + 1
			for j < len(parts) && level(parts[j]) >= l {
				j++
			}
			slices.Reverse(parts[i:j])
			i = j
		}
	}
}
