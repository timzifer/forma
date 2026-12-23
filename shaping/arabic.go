package shaping

import (
	"slices"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/be"
	"github.com/timzifer/forma/internal/ucd"
)

var arabicModel = model{
	collect: collectArabic,
	create: func(f *layoutFont, p *plan) {
		p.arabic = newArabicPlan(f, p)
	},
	masks:    (*Shaper).join,
	reorder:  reorderArabic,
	post:     (*Shaper).stretch,
	norm:     normMarks,
	zero:     zeroLate,
	fallback: true,
}

// Forms of a letter, in the order in which their features are applied.
const (
	formIsol = iota
	formFina
	formFin2
	formFin3
	formMedi
	formMed2
	formInit
	formNone
	stretchFixed
	stretchRepeating
)

var arabicForms = [...]string{"isol", "fina", "fin2", "fin3", "medi", "med2", "init"}

type arabicPlan struct {
	masks    [formNone + 1]uint32
	stretch  bool
	fallback []fallbackLookup
}

type fallbackLookup struct {
	l     *lookup
	mask  uint32
	pages pages
}

func collectArabic(b *builder) {
	arab := b.p.key.script == tag("Arab")
	b.enable("stch", 0)
	b.pause((*Shaper).recordStretch)
	b.enable("ccmp", manualZWJ)
	b.enable("locl", manualZWJ)
	b.pause(nil)
	for _, f := range arabicForms {
		flags := uint8(manualZWJ)
		if arab && f[3] != '2' && f[3] != '3' {
			flags |= hasFallback
		}
		b.add(f, flags, 1)
		b.pause(nil)
	}
	// In this script a joiner too keeps letters from becoming a ligature.
	b.enable("rlig", manualZWJ|hasFallback)
	if arab {
		b.pause((*Shaper).arabicFallback)
	}
	b.enable("calt", manualZWJ)
	if !b.has("rclt") {
		b.pause(nil)
	}
	b.enable("liga", manualZWJ)
	b.enable("clig", manualZWJ)
	b.enable("mset", manualZWJ)
}

func newArabicPlan(f *layoutFont, p *plan) *arabicPlan {
	a := &arabicPlan{stretch: p.one("stch") != 0}
	fall := p.key.script == tag("Arab")
	for i, name := range arabicForms {
		a.masks[i] = p.one(name)
		if name[3] != '2' && name[3] != '3' {
			pf := p.feature(tag(name))
			fall = fall && pf != nil && pf.fallback
		}
	}
	if fall {
		a.fallback = f.arabicFallback(p)
	}
	return a
}

type joint struct{ prev, cur, next uint8 }

// What becomes of the letter before and of a letter, by what stands before and
// how it joins.
var joints = [7][6]joint{
	// U, L, R, D, Alaph, Dalath and Rish
	{{formNone, formNone, 0}, {formNone, formIsol, 2}, {formNone, formIsol, 1}, {formNone, formIsol, 2}, {formNone, formIsol, 1}, {formNone, formIsol, 6}},
	{{formNone, formNone, 0}, {formNone, formIsol, 2}, {formNone, formIsol, 1}, {formNone, formIsol, 2}, {formNone, formFin2, 5}, {formNone, formIsol, 6}},
	{{formNone, formNone, 0}, {formNone, formIsol, 2}, {formInit, formFina, 1}, {formInit, formFina, 3}, {formInit, formFina, 4}, {formInit, formFina, 6}},
	{{formNone, formNone, 0}, {formNone, formIsol, 2}, {formMedi, formFina, 1}, {formMedi, formFina, 3}, {formMedi, formFina, 4}, {formMedi, formFina, 6}},
	{{formNone, formNone, 0}, {formNone, formIsol, 2}, {formMed2, formIsol, 1}, {formMed2, formIsol, 2}, {formMed2, formFin2, 5}, {formMed2, formIsol, 6}},
	{{formNone, formNone, 0}, {formNone, formIsol, 2}, {formIsol, formIsol, 1}, {formIsol, formIsol, 2}, {formIsol, formFin2, 5}, {formIsol, formIsol, 6}},
	{{formNone, formNone, 0}, {formNone, formIsol, 2}, {formNone, formIsol, 1}, {formNone, formIsol, 2}, {formNone, formFin3, 5}, {formNone, formIsol, 6}},
}

// joining returns the column of a character, or -1 if letters join across it.
func joining(r rune) int {
	switch ucd.Lookup(r).Joining {
	case ucd.JoinL:
		return 1
	case ucd.JoinR:
		return 2
	case ucd.JoinD, ucd.JoinC:
		return 3
	case ucd.JoinALAPH:
		return 4
	case ucd.JoinDALATHRISH:
		return 5
	case ucd.JoinT:
		return -1
	}
	return 0
}

// join finds the form of each letter.
func (s *Shaper) join() {
	b := &s.b
	in := b.info
	prev, state := -1, uint8(0)
	for _, r := range b.pre[:b.npre] {
		if j := joining(r); j >= 0 {
			state = joints[state][j].next
			break
		}
	}
	for i := range in {
		j := joining(in[i].r)
		if in[i].aux = formNone; j < 0 {
			continue
		}
		e := &joints[state][j]
		if e.prev != formNone && prev >= 0 {
			in[prev].aux = e.prev
			b.unsafe(prev, i+1)
		}
		in[i].aux = e.cur
		prev, state = i, e.next
	}
	for _, r := range b.post[:b.npost] {
		if j := joining(r); j >= 0 {
			if e := &joints[state][j]; e.prev != formNone && prev >= 0 {
				in[prev].aux = e.prev
				b.unsafe(prev, len(in))
			}
			break
		}
	}
	if s.p.key.script == tag("Mong") {
		for i := 1; i < len(in); i++ {
			if r := in[i].r; 0x180B <= r && r <= 0x180D || r == 0x180F {
				in[i].aux = in[i-1].aux
			}
		}
	}
	for i := range in {
		in[i].mask |= s.p.arabic.masks[in[i].aux]
	}
}

func combinesFirst(r rune) bool {
	switch r {
	case 0x0654, 0x0655, 0x0658, 0x06DC, 0x06E3, 0x06E7, 0x06E8, 0x08CA, 0x08CB, 0x08CD, 0x08CE, 0x08CF, 0x08D3, 0x08F3:
		return true
	}
	return false
}

// reorderArabic moves marks that belong to the letter, such as hamza, before
// the others.
func reorderArabic(s *Shaper, start, end int) {
	b := &s.b
	in := b.info
	i := start
	for class := uint8(220); class <= 230; class += 10 {
		for i < end && in[i].class() < class {
			i++
		}
		if i == end {
			break
		}
		if in[i].class() > class {
			continue
		}
		j := i
		for j < end && in[j].class() == class && combinesFirst(in[j].r) {
			j++
		}
		if i == j {
			continue
		}
		var tmp [maxMarks]info
		b.merge(start, j)
		n := j - i
		copy(tmp[:n], in[i:j])
		copy(in[start+n:j], in[start:i])
		copy(in[start:], tmp[:n])
		// Let the classes stay in order.
		c := uint8(26)
		if class == 220 {
			c = 22
		}
		for k := start; k < start+n; k++ {
			in[k].setClass(c)
		}
		start += n
		i = j
	}
}

// recordStretch notes the pieces of glyphs that are to be stretched over what
// comes before them.
func (s *Shaper) recordStretch() {
	if !s.p.arabic.stretch {
		return
	}
	for i := range s.b.info {
		if g := &s.b.info[i]; g.multiplied() {
			g.aux = stretchFixed + g.ligComp()%2
			s.b.has |= hasStretch
		}
	}
}

func isWord(c ucd.Category) bool {
	switch c {
	case ucd.Cn, ucd.Co, ucd.Lm, ucd.Lo, ucd.Mc, ucd.Me, ucd.Mn, ucd.Nd, ucd.Nl, ucd.No, ucd.Sc, ucd.Sk, ucd.Sm, ucd.So:
		return true
	}
	return false
}

const maxStretch = 256 // glyphs of one sign

// stretch repeats the pieces of a sign until it is as wide as the word.
func (s *Shaper) stretch() {
	b, f := &s.b, s.f.font
	if b.has&hasStretch == 0 {
		return
	}
	rtl := b.dir == RTL
	if !rtl {
		reverse(b.info)
		b.reversePos()
	}
	count, extra := len(b.info), 0
	piece := func(g *info) bool { return g.aux == stretchFixed || g.aux == stretchRepeating }
	for step := range 2 {
		in, p := b.info, b.pos
		j := len(in)
		for i := count; i > 0; i-- {
			if !piece(&in[i-1]) {
				if step == 1 {
					j--
					in[j], p[j] = in[i-1], p[i-1]
				}
				continue
			}
			var total, fixed, repeating int32
			nFixed, nRepeating := 0, 0
			end := i
			for i > 0 && piece(&in[i-1]) {
				i--
				w := int32(f.Advance(in[i].gid))
				if in[i].aux == stretchFixed {
					fixed += w
					nFixed++
				} else {
					repeating += w
					nRepeating++
				}
			}
			start, word := i, i
			for word > 0 && !piece(&in[word-1]) && (in[word-1].ignorable() || isWord(in[word-1].category())) {
				word--
				total += p[word].xAdv
			}
			i++

			copies := 0
			rest := total - fixed
			if rest > repeating && repeating > 0 {
				copies = int(rest/repeating) - 1
			}
			overlap := int32(0)
			if rest > repeating*int32(copies+1) && nRepeating > 0 {
				copies++
				if over := int32(copies+1)*repeating - rest; over > 0 {
					overlap = over / int32(copies*nRepeating)
					rest = 0
				}
			}
			most := 0
			if nRepeating > 0 && nFixed+nRepeating < maxStretch {
				most = (maxStretch - nFixed - nRepeating) / nRepeating
			}
			copies = min(copies, most)
			if step == 0 {
				extra += copies * nRepeating
				continue
			}
			b.unsafe(word, end)
			x := rest / 2
			for k := end - 1; k >= start; k-- {
				w := int32(f.Advance(in[k].gid))
				n := 1
				if in[k].aux == stretchRepeating {
					n += copies
				}
				p[k].xAdv = 0
				g, q := in[k], p[k]
				for c := range n {
					d := w
					if c > 0 {
						d -= overlap
					}
					if rtl {
						x -= d
					}
					q.xOff = x
					j--
					in[j], p[j] = g, q
					if !rtl {
						x += d
					}
				}
			}
		}
		if step == 0 {
			b.info = slices.Grow(b.info, extra)[:count+extra]
			b.pos = slices.Grow(b.pos, extra)[:count+extra]
		}
	}
	if !rtl {
		reverse(b.info)
		b.reversePos()
	}
}

// Fonts from before OpenType have the forms of the letters as characters. For
// these the lookups are made here.

func (f *layoutFont) arabicFallback(p *plan) []fallbackLookup {
	var out []fallbackLookup
	add := func(feature string, l *lookup) {
		if m := p.one(feature); m != 0 && l != nil {
			pg := newPages(f.font.NumGlyphs())
			pg.add(l, 1)
			out = append(out, fallbackLookup{l, m, pg})
		}
	}
	for i, name := range [...]string{"init", "medi", "fina", "isol"} {
		var from, to []font.GID
		for k, forms := range arabicShapes {
			g, h := f.font.Glyph(rune(0x621+k)), f.font.Glyph(rune(forms[i]))
			if forms[i] == 0 || g == 0 || h == 0 || g == h {
				continue
			}
			from, to = append(from, g), append(to, h)
		}
		add(name, f.singles(flagMarks, from, to))
	}
	add("rlig", f.ligatures(flagMarks, arabicLigatures3))
	add("rlig", f.ligatures(flagMarks, arabicLigatures))
	add("rlig", f.ligatures(0, arabicMarkLigatures))
	if len(out) > 0 {
		return out
	}
	// Some have the code page of Windows as the numbers of the glyphs.
	is := func(r rune, g font.GID) bool { return f.font.Glyph(r) == g }
	if !is(0x627, 199) || !is(0x644, 225) || !is(0x649, 236) || !is(0x64A, 237) || !is(0x652, 250) {
		return nil
	}
	for _, w := range arabicWindows {
		l := &lookup{props: w.flags}
		for _, t := range w.singles {
			n := len(t) / 2
			l.subs = append(l.subs, f.singles(0, t[:n], t[n:]).subs...)
		}
		if w.ligatures != nil {
			l.subs = append(l.subs, f.ligatureLookup(0, w.ligatures).subs...)
		}
		add(w.feature, l)
	}
	return out
}

func put(d []byte, vs ...int) []byte {
	for _, v := range vs {
		d = append(d, byte(v>>8), byte(v))
	}
	return d
}

func (f *layoutFont) singles(flags uint32, from, to []font.GID) *lookup {
	n := len(from)
	if n == 0 {
		return nil
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return int(from[a]) - int(from[b]) })
	d := put(nil, 2, 6+2*n, n)
	for _, i := range order {
		d = put(d, int(to[i]))
	}
	d = put(d, 1, n)
	for _, i := range order {
		d = put(d, int(from[i]))
	}
	return f.synthesize(flags, d, subSingle)
}

// ligatures makes a lookup of characters: the first ones, the ligature and
// zero for each.
func (f *layoutFont) ligatures(flags uint32, table [][]rune) *lookup {
	var gs [][]font.GID
next:
	for _, l := range table {
		g := make([]font.GID, len(l))
		for i, r := range l {
			if g[i] = f.font.Glyph(r); g[i] == 0 {
				continue next
			}
		}
		gs = append(gs, g)
	}
	return f.ligatureLookup(flags, gs)
}

func (f *layoutFont) ligatureLookup(flags uint32, ligs [][]font.GID) *lookup {
	if len(ligs) == 0 {
		return nil
	}
	slices.SortStableFunc(ligs, func(a, b []font.GID) int { return int(a[0]) - int(b[0]) })
	var firsts []int
	var sets [][]byte
	for i := 0; i < len(ligs); {
		j := i
		for j < len(ligs) && ligs[j][0] == ligs[i][0] {
			j++
		}
		n := j - i
		var body []byte
		set := put(nil, n)
		for _, l := range ligs[i:j] {
			set = put(set, 2+2*n+len(body))
			body = put(body, int(l[len(l)-1]), len(l)-1)
			for _, g := range l[1 : len(l)-1] {
				body = put(body, int(g))
			}
		}
		firsts, sets = append(firsts, int(ligs[i][0])), append(sets, append(set, body...))
		i = j
	}
	n := len(sets)
	d := put(nil, 1, 6+2*n, n)
	at := 6 + 2*n + 4 + 2*n
	for _, s := range sets {
		d = put(d, at)
		at += len(s)
	}
	d = put(d, 1, n)
	d = put(d, firsts...)
	for _, s := range sets {
		d = append(d, s...)
	}
	return f.synthesize(flags, d, subLigature)
}

func (f *layoutFont) synthesize(flags uint32, d []byte, kind int) *lookup {
	s, _ := f.subtable(be.Data(d), kind)
	return &lookup{props: flags, subs: []subtable{s}}
}

func (s *Shaper) arabicFallback() {
	ls := s.p.arabic.fallback
	if len(ls) == 0 {
		return
	}
	c := &s.a
	old, run := c.pages, c.run
	for i := range ls {
		l := &ls[i]
		c.start(&s.b, s.f, &s.f.gsub, l.pages, s.b.dir)
		c.use(l.l.props, l.mask, true, true, false, false)
		c.string(l.l, 1)
	}
	c.start(&s.b, s.f, &s.f.gsub, old, s.b.dir)
	c.run |= run
}
