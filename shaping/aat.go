package shaping

import (
	"slices"
	"strings"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/be"
)

// Fonts of Apple have tables of their own: morx for glyphs, and kerx and trak
// for places.

const deleted = 0xFFFF // the glyph that is none

type aatTables struct {
	morx, kerx, trak bool

	chains []aatChain
	kern   []aatKern
	ankr   be.Data
	feat   be.Data
	ltag   be.Data
	tracks be.Data
}

type aatChain struct {
	flags    uint32 // that are on by default
	features be.Data
	n        int
	subs     []aatSub
}

type aatSub struct {
	kind     int
	coverage int
	flags    uint32
	d        be.Data
	m        aatMachine
}

type aatKern struct {
	kind     int
	coverage int
	tuples   int
	d        be.Data // from the header on
	m        aatMachine
}

const (
	aatVertical = 0x80
	aatBack     = 0x40 // of morx
	aatAlways   = 0x20
	aatLogical  = 0x10

	kerxCross  = 0x40
	kerxVaries = 0x20
	kerxBack   = 0x10
)

func (a *aatTables) init(f *layoutFont) {
	a.feat, a.ltag = f.font.Table("feat"), f.font.Table("ltag")
	d := f.font.Table("morx")
	at := 8
	for range min(int(d.U32(4)), maxSubtables) {
		c := d.From(at)
		size, features, subs := int(c.U32(4)), int(c.U32(8)), int(c.U32(12))
		if size < 16 || size > len(c) || features > size/12 {
			break
		}
		c = c.Slice(0, size)
		chain := aatChain{flags: c.U32(0), features: c.From(16), n: features}
		p := 16 + 12*features
		for range min(subs, maxSubtables) {
			n := int(c.U32(p))
			if n < 12 || p+n > size {
				break
			}
			cover := c.U32(p + 4)
			s := aatSub{kind: int(cover & 0xFF), coverage: int(cover >> 24), flags: c.U32(p + 8), d: c.Slice(p+12, n-12)}
			if s.kind != 4 {
				s.m.init(s.d, [...]int{0, 4, 2, 0, 0, 4}[min(s.kind, 5)])
			}
			chain.subs = append(chain.subs, s)
			p += n
		}
		a.chains = append(a.chains, chain)
		at += size
	}
	a.morx = len(a.chains) > 0

	d = f.font.Table("kerx")
	at = 8
	for range min(int(d.U32(4)), maxSubtables) {
		n := int(d.U32(at))
		if n < 12 || at+n > len(d) {
			break
		}
		k := aatKern{kind: d.U8(at + 7), coverage: d.U8(at + 4), tuples: int(d.U32(at + 8)), d: d.Slice(at, n)}
		if k.kind == 1 || k.kind == 4 {
			k.m.init(k.d.From(12), 2)
		}
		a.kern = append(a.kern, k)
		at += n
	}
	a.kerx = len(a.kern) > 0
	a.ankr = f.font.Table("ankr")
	a.tracks = f.font.Table("trak")
	a.trak = a.tracks != nil && f.font.Table("STAT") != nil
}

// aatLookup returns the value of a glyph in a table of Apple.
func aatLookup(d be.Data, g font.GID, wide bool) (v uint32, ok bool) {
	size := 2
	get := func(at int) (uint32, bool) {
		if at+size > len(d) {
			return 0, false
		}
		if wide {
			return d.U32(at), true
		}
		return uint32(d.U16(at)), true
	}
	if wide {
		size = 4
	}
	n := int(g)
	switch format := d.U16(0); format {
	case 0:
		return get(2 + size*n)
	case 2, 4, 6:
		unit, count := d.U16(2), d.U16(4)
		if unit < 4 {
			return 0, false
		}
		count = min(count, max(0, len(d)-12)/unit)
		// The last unit can be there only to end the search.
		if last := 12 + unit*(count-1); count > 0 && d.U16(last) == 0xFFFF && (format == 6 || d.U16(last+2) == 0xFFFF) {
			count--
		}
		lo, hi := 0, count
		for lo < hi {
			m := int(uint(lo+hi) >> 1)
			if d.U16(12+unit*m) < n {
				lo = m + 1
			} else {
				hi = m
			}
		}
		at := 12 + unit*lo
		if lo == count {
			return 0, false
		}
		if format == 6 {
			if d.U16(at) != n {
				return 0, false
			}
			return get(at + 2)
		}
		first := d.U16(at + 2)
		if n < first {
			return 0, false
		}
		if format == 2 {
			return get(at + 4)
		}
		if off := d.U16(at + 4); off != 0 {
			return get(off + size*(n-first))
		}
	case 8:
		if i := n - d.U16(2); i >= 0 && i < d.U16(4) {
			return uint32(d.U16(6 + 2*i)), true
		}
	case 10:
		unit := d.U16(2)
		if i := n - d.U16(4); i >= 0 && i < d.U16(6) {
			for k := range unit {
				v = v<<8 | uint32(d.U8(8+unit*i+k))
			}
			return v, true
		}
	}
	return 0, false
}

// An aatMachine is a table of states. It reads the glyphs one by one, and has
// for each state and class of glyph what to do and the state after it.
type aatMachine struct {
	d       be.Data
	old     bool // the form of the table kern
	classes int
	class   be.Data
	states  int
	entries int
	size    int
}

type aatEntry struct {
	next, flags int
	a, b        int
}

const (
	classEnd     = 0
	classOutside = 1
	classDeleted = 2
	dontAdvance  = 0x4000
)

func (m *aatMachine) init(d be.Data, extra int) {
	*m = aatMachine{d: d, classes: int(d.U32(0)), class: d.At32(4), states: int(d.U32(8)), entries: int(d.U32(12)), size: 4 + extra}
	if m.classes < 4 || m.classes > 1<<16 || m.class == nil {
		m.classes = 0
	}
}

func (m *aatMachine) initOld(d be.Data) {
	*m = aatMachine{d: d, old: true, classes: d.U16(0), class: d.At16(2), states: d.U16(4), entries: d.U16(6), size: 4}
	if m.classes < 4 || m.class == nil {
		m.classes = 0
	}
}

func (m *aatMachine) classOf(g font.GID) (class int, known bool) {
	if g == deleted {
		return classDeleted, false
	}
	v, ok := uint32(0), false
	if m.old {
		if i := int(g) - m.class.U16(0); i >= 0 && i < m.class.U16(2) {
			v, ok = uint32(m.class.U8(4+i)), true
		}
	} else {
		v, ok = aatLookup(m.class, g, false)
	}
	if !ok {
		return classOutside, false
	}
	return int(v), true
}

func (m *aatMachine) entry(state, class int) aatEntry {
	if class >= m.classes {
		class = classOutside
	}
	i := state*m.classes + class
	if m.old {
		at := m.entries + 4*m.d.U8(m.states+i)
		return aatEntry{next: (m.d.U16(at) - m.states) / m.classes, flags: m.d.U16(at + 2)}
	}
	at := m.entries + m.size*m.d.U16(m.states+2*i)
	e := aatEntry{next: m.d.U16(at), flags: m.d.U16(at + 2)}
	if m.size > 4 {
		e.a = m.d.U16(at + 4)
	}
	if m.size > 6 {
		e.b = m.d.U16(at + 6)
	}
	return e
}

// aatWork is what a machine keeps while it runs.
type aatWork struct {
	flags  []uint32 // of a chain, for each range of the text
	ranges []int32  // where they start
	turned bool
	font   *layoutFont

	kind    int
	table   be.Data
	inPlace bool

	mark    int
	marked  bool
	end     int
	n       int
	at      [maxContext]int32
	stack   [8]int
	depth   int
	cross   bool
	control int // of kerx with format 4
	actions int
}

// drive runs a machine over the text.
func (s *Shaper) drive(m *aatMachine, flags uint32) {
	b, w := &s.b, &s.aat
	if m.classes == 0 {
		return
	}
	if !w.starts(m, b.info) {
		return
	}
	w.mark, w.marked, w.end, w.n, w.depth = 0, false, 0, 0, 0
	if w.inPlace {
		b.idx = 0
	} else {
		b.clearOut()
	}
	next := func() {
		if w.inPlace {
			b.idx++
		} else {
			b.next1()
		}
	}
	safeStart := !w.acts(m.entry(0, classEnd))
	state, r := 0, 0
	for {
		if flags != 0 && len(w.ranges) > 1 {
			if b.idx < len(b.info) {
				r = w.rangeOf(b.info[b.idx].cluster, r)
			}
			if w.flags[r]&flags == 0 {
				if b.idx == len(b.info) {
					break
				}
				state = 0
				next()
				continue
			}
		}
		class := classEnd
		if b.idx < len(b.info) {
			class, _ = m.classOf(b.info[b.idx].gid)
		}
		e := m.entry(state, class)
		acts := w.acts(e)

		// A break before this glyph is safe if nothing is done here, what comes
		// is the same as from the start, and the end of the text does nothing.
		if b.idx < len(b.info) && b.idx > 0 {
			safe := !acts
			if safe && state != 0 && !(e.flags&dontAdvance != 0 && e.next == 0) {
				o := m.entry(0, class)
				safe = !w.acts(o) && o.next == e.next && (o.flags^e.flags)&dontAdvance == 0
			}
			if safe {
				if state == 0 {
					safe = safeStart
				} else {
					safe = !w.acts(m.entry(state, classEnd))
				}
			}
			if !safe {
				if w.inPlace {
					b.unsafe(b.idx-1, b.idx+1)
				} else if b.n > 0 {
					b.unsafeOut(b.n-1, b.idx+1)
				}
			}
		}
		s.transition(e)
		state = e.next
		if b.idx >= len(b.info) {
			break
		}
		if e.flags&dontAdvance != 0 {
			b.ops--
			if b.ops >= 0 {
				continue
			}
		}
		next()
	}
	if w.inPlace {
		b.idx = 0
	} else {
		b.swap()
	}
}

// starts reports whether a glyph makes the machine leave its first state.
func (w *aatWork) starts(m *aatMachine, in []info) bool {
	for i := range in {
		if c, ok := m.classOf(in[i].gid); ok || c == classDeleted {
			if e := m.entry(0, c); e.next != 0 || e.flags&0x8000 != 0 || w.acts(e) {
				return true
			}
		}
	}
	return false
}

func (w *aatWork) rangeOf(c int32, r int) int {
	for r > 0 && c < w.ranges[r] {
		r--
	}
	for r+1 < len(w.ranges) && c >= w.ranges[r+1] {
		r++
	}
	return r
}

// Kinds of machines: those of morx, and those of kerx.
const (
	aatRearrange = iota
	aatContextual
	aatLigature
	_
	aatSwap
	aatInsert
	aatKerning
	aatAttach
)

// acts reports whether an entry does more than change the state.
func (w *aatWork) acts(e aatEntry) bool {
	switch w.kind {
	case aatRearrange:
		return e.flags&15 != 0
	case aatContextual:
		return e.a != 0xFFFF || e.b != 0xFFFF
	case aatLigature:
		return e.flags&0x2000 != 0
	case aatInsert:
		return e.flags&0x3FF != 0 && (e.a != 0xFFFF || e.b != 0xFFFF)
	case aatKerning:
		if w.actions == 0 {
			return e.flags&0x3FFF != 0
		}
	}
	return e.a != 0xFFFF
}

func (s *Shaper) transition(e aatEntry) {
	b, w := &s.b, &s.aat
	switch w.kind {
	case aatRearrange:
		s.rearrange(e)
	case aatContextual:
		if b.idx == len(b.info) && !w.marked {
			return
		}
		if e.a != 0xFFFF {
			if v, ok := aatLookup(w.lookup(e.a), b.info[w.mark].gid, false); ok {
				b.unsafe(w.mark, b.idx+1)
				s.setAAT(w.mark, font.GID(v))
			}
		}
		if e.b != 0xFFFF {
			i := min(b.idx, len(b.info)-1)
			if v, ok := aatLookup(w.lookup(e.b), b.info[i].gid, false); ok {
				s.setAAT(i, font.GID(v))
			}
		}
		if e.flags&0x8000 != 0 {
			w.marked, w.mark = true, b.idx
		}
		if w.mark >= len(b.info) {
			w.mark = len(b.info) - 1
		}
	case aatLigature:
		s.ligateAAT(e)
	case aatInsert:
		s.insertAAT(e)
	case aatKerning:
		s.kernAAT(e)
	case aatAttach:
		s.attachAAT(e)
	}
}

// lookup returns one of the tables with replacements of a contextual machine.
func (w *aatWork) lookup(i int) be.Data { return w.table.At32(16).At32(4 * i) }

func (s *Shaper) setAAT(i int, g font.GID) {
	in := &s.b.info[i]
	in.gid = g
	if g == deleted {
		s.b.has |= hasDeleted
	}
	if s.f.classes != nil {
		in.props = s.f.glyphProps(g)
	}
}

// What an entry does with up to two glyphs from the start and from the end: the
// number to take from each, 3 for two that are turned around.
var rearrangements = [16]uint8{0, 0x10, 0x01, 0x11, 0x20, 0x30, 0x02, 0x03, 0x12, 0x13, 0x21, 0x31, 0x22, 0x32, 0x23, 0x33}

func (s *Shaper) rearrange(e aatEntry) {
	b, w := &s.b, &s.aat
	if e.flags&0x8000 != 0 {
		w.mark = b.idx
	}
	if e.flags&0x2000 != 0 {
		w.end = min(b.idx+1, len(b.info))
	}
	start, end := w.mark, w.end
	if e.flags&15 == 0 || start >= end {
		return
	}
	m := rearrangements[e.flags&15]
	l, r := int(min(2, m>>4)), int(min(2, m&15))
	if end-start < l+r || end-start > maxContext {
		return
	}
	b.merge(start, min(b.idx+1, len(b.info)))
	b.merge(start, end)
	var t [4]info
	in := b.info
	copy(t[:l], in[start:])
	copy(t[2:2+r], in[end-r:end])
	copy(in[start+r:end-l], in[start+l:end-r])
	copy(in[start:], t[2:2+r])
	copy(in[end-l:], t[:l])
	if m>>4 == 3 {
		in[end-1], in[end-2] = in[end-2], in[end-1]
	}
	if m&15 == 3 {
		in[start], in[start+1] = in[start+1], in[start]
	}
}

func (s *Shaper) ligateAAT(e aatEntry) {
	b, w := &s.b, &s.aat
	at := func(i int) int { return int(w.at[i%len(w.at)]) }
	if e.flags&0x8000 != 0 {
		// Not twice, when the machine did not go on.
		if w.n != 0 && at(w.n-1) == b.n {
			w.n--
		}
		w.at[w.n%len(w.at)] = int32(b.n)
		w.n++
	}
	if e.flags&0x2000 == 0 || w.n == 0 || b.idx >= len(b.info) {
		return
	}
	end := b.n
	cursor, sum := w.n, 0
	actions, parts, ligs := w.table.At32(16), w.table.At32(20), w.table.At32(24)
	for i := e.a; ; i++ {
		if cursor == 0 {
			w.n = 0
			break
		}
		cursor--
		b.moveTo(at(cursor))
		if b.idx >= len(b.info) || 4*i+4 > len(actions) {
			break
		}
		a := actions.U32(4 * i)
		off := int(int32(a<<2) >> 2)
		p := int(b.info[b.idx].gid) + off
		if p < 0 || 2*p+2 > len(parts) {
			break
		}
		sum += parts.U16(2 * p)
		if a&0xC0000000 != 0 { // store, or the last one
			if 2*sum+2 > len(ligs) {
				break
			}
			s.replaceAAT(font.GID(ligs.U16(2 * sum)))
			after := at(w.n-1) + 1
			for w.n-1 > cursor {
				w.n--
				b.moveTo(at(w.n))
				if b.idx < len(b.info) {
					s.replaceAAT(deleted)
				}
			}
			b.moveTo(after)
			b.mergeOut(at(cursor), b.n)
		}
		if a&0x80000000 != 0 {
			break
		}
	}
	b.moveTo(end)
}

func (s *Shaper) replaceAAT(g font.GID) {
	s.setAAT(s.b.idx, g)
	s.b.next1()
}

func (s *Shaper) insertAAT(e aatEntry) {
	b, w := &s.b, &s.aat
	here := b.n
	glyphs := w.table.At32(16)
	insert := func(first, n int, before bool) {
		over := b.idx < len(b.info) && !before
		var g info
		if over {
			g = b.info[b.idx]
			b.next1()
		}
		for i := range n {
			o := b.insert()
			if over {
				*o = g
			}
			o.gid = font.GID(glyphs.U16(2 * (first + i)))
			if o.gid == deleted {
				b.has |= hasDeleted
			}
			if s.f.classes != nil {
				o.props = s.f.glyphProps(o.gid)
			}
		}
	}
	if e.b != 0xFFFF {
		n := e.flags & 31
		if b.ops -= n; b.ops <= 0 {
			return
		}
		b.moveTo(w.mark)
		insert(e.b, n, e.flags&0x400 != 0)
		b.moveTo(here + n)
		b.unsafeOut(w.mark, min(b.idx+1, len(b.info)))
	}
	if e.flags&0x8000 != 0 {
		w.mark = here
	}
	if e.a != 0xFFFF {
		n := e.flags >> 5 & 31
		if b.ops -= n; b.ops <= 0 {
			return
		}
		end := b.n
		insert(e.a, n, e.flags&0x800 != 0)
		// Without going on, the machine sees what was inserted.
		if e.flags&dontAdvance == 0 {
			end += n
		}
		b.moveTo(end)
	}
}

// A choice is a setting of a feature of Apple that the user asked for.
type choice struct {
	kind, setting int
	exclusive     bool
	start, end    int32
}

func (a *aatTables) feature(kind int) (exclusive, ok bool) {
	for i := range a.feat.Count(4, 12, 12) {
		if at := 12 + 12*i; a.feat.U16(at) == kind {
			return a.feat.U16(at+8)&0x8000 != 0, a.feat.U16(at+2) > 0
		}
	}
	return false, false
}

func (a *aatTables) choices(fs []Feature) []choice {
	var out []choice
	for _, f := range fs {
		c := choice{start: int32(f.Start), end: int32(f.End)}
		if f.whole() {
			c.start, c.end = 0, 1<<31-1
		}
		t := unpack(uint32(f.Tag))
		if t == "aalt" {
			if _, ok := a.feature(17); ok {
				c.kind, c.setting, c.exclusive = 17, int(f.Value), true
				out = append(out, c)
			}
			continue
		}
		i := 0
		for i < len(aatFeatures) && aatFeatures[i:i+4] != t {
			i += 7
		}
		if i == len(aatFeatures) {
			continue
		}
		c.kind = int(aatFeatures[i+4]) - '0'
		c.setting = int(aatFeatures[i+5]) - '0'
		if f.Value == 0 {
			c.setting = int(aatFeatures[i+6]) - '0'
		}
		ok := false
		if c.exclusive, ok = a.feature(c.kind); !ok {
			if t != "smcp" {
				continue
			}
			if c.exclusive, ok = a.feature(3); !ok {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

// aatFeatures has for each feature of OpenType the kind of the feature of Apple
// and the settings for on and off, each a character from '0' up.
const aatFeatures = "" +
	`afrc;10c2pcV20c2scV10caltT01caseQ01clig1BCcpspQ23cswhT45dlig145exptD:@frac;20fwidF17haltF67histX01` +
	`hknaR01hlig1DEhnglG10hojoD<@hwidF27italP23jp04D;@jp78D2@jp83D3@jp90D4@liga123lnumE12mgrk?:;nlckD=@` +
	`onumE02ordn:30paltF57pcapU20pknaF07pnum614pwidF07qwidF47rlig101rubyL23sinf:40smcpU10smplD1@ss01S23` +
	`ss02S45ss03S67ss04S89ss05S:;ss06S<=ss07S>?ss08S@Ass09SBCss10SDEss11SFGss12SHIss13SJKss14SLMss15SNO` +
	`ss16SPQss17SRSss18STUss19SVWss20SXYsubs:20sups:10swshT23titlC40tnamD>@tnum604tradD0@twidF37unic3>?` +
	`valtF57vert401vhalF67vknaR23vpalF57vrt2401vrtr423zero>45`

// chainFlags returns which subtables of a chain are on at an offset of the text.
func (a *aatTables) chainFlags(c *aatChain, cs []choice, at int32, lang string) uint32 {
	flags := c.flags
	if len(cs) == 0 && a.ltag == nil {
		return flags
	}
	on := func(kind, setting int) bool {
		// The last one said wins, where only one can be on.
		for i := len(cs) - 1; i >= 0; i-- {
			f := &cs[i]
			if f.kind != kind || at < f.start || at >= f.end {
				continue
			}
			if f.exclusive || f.setting&^1 == setting&^1 {
				return f.setting == setting
			}
		}
		return false
	}
	for i := range c.n {
		p := 12 * i
		kind, setting := c.features.U16(p), c.features.U16(p+2)
		ok := on(kind, setting)
		if !ok && kind == 3 && setting == 3 {
			ok = on(37, 1)
		}
		if !ok && kind == 39 && setting > 0 {
			ok = a.speaks(setting-1, lang)
		}
		if ok {
			flags = flags&c.features.U32(p+8) | c.features.U32(p+4)
		}
	}
	return flags
}

// speaks reports whether lang is the i-th language of the table ltag.
func (a *aatTables) speaks(i int, lang string) bool {
	if i >= a.ltag.Count(8, 12, 4) || lang == "" {
		return false
	}
	t := string(a.ltag.Slice(a.ltag.U16(12+4*i), a.ltag.U16(14+4*i)))
	t, lang = strings.ToLower(strings.ReplaceAll(t, "_", "-")), strings.ToLower(lang)
	return t != "" && (lang == t || strings.HasPrefix(lang, t+"-"))
}

func (s *Shaper) substituteAAT(in *Input) {
	b, w, a := &s.b, &s.aat, &s.f.aat
	w.font, w.turned = s.f, false
	w.ranges = append(w.ranges[:0], 0)
	var cs []choice
	if len(in.Features) > 0 {
		cs = a.choices(in.Features)
		for _, c := range cs {
			if c.end != 1<<31-1 {
				w.ranges = append(w.ranges, c.start, c.end)
			}
		}
		slices.Sort(w.ranges)
		w.ranges = slices.Compact(w.ranges)
	}
	for i := range a.chains {
		c := &a.chains[i]
		w.flags = w.flags[:0]
		some := uint32(0)
		for _, at := range w.ranges {
			f := a.chainFlags(c, cs, at, in.Language)
			w.flags = append(w.flags, f)
			some |= f
		}
		for k := range c.subs {
			t := &c.subs[k]
			if some&t.flags == 0 || t.coverage&aatAlways == 0 && (t.coverage&aatVertical != 0) != (b.dir >= TTB) {
				continue
			}
			back := t.coverage&aatBack != 0
			if t.coverage&aatLogical == 0 {
				back = back != (b.dir&1 != 0)
			}
			w.turn(b, back)
			w.kind, w.table, w.inPlace = t.kind, t.d, t.kind == aatRearrange || t.kind == aatContextual
			switch t.kind {
			case aatSwap:
				r := 0
				for i := range b.info {
					if len(w.ranges) > 1 {
						if r = w.rangeOf(b.info[i].cluster, r); w.flags[r]&t.flags == 0 {
							continue
						}
					}
					if v, ok := aatLookup(t.d, b.info[i].gid, false); ok {
						s.setAAT(i, font.GID(v))
					}
				}
			case aatRearrange, aatContextual, aatLigature, aatInsert:
				s.drive(&t.m, t.flags)
			}
		}
		w.turn(b, false)
	}
	if s.p.gpos {
		s.dropDeleted()
	}
}

func (w *aatWork) turn(b *buffer, back bool) {
	if back != w.turned {
		w.turned = back
		reverse(b.info)
		if len(b.pos) > 0 {
			b.reversePos()
		}
	}
}

func (s *Shaper) dropDeleted() {
	if s.b.has&hasDeleted != 0 {
		s.b.drop(func(g *info) bool { return g.gid == deleted })
	}
}

// pair returns the kerning between two glyphs.
func (k *aatKern) pair(l, r font.GID) int32 {
	d := k.d
	value := func(at int) int32 {
		if k.tuples != 0 { // values of a variable font; the first is the default
			at = d.U16(at)
		}
		return int32(d.I16(at))
	}
	switch k.kind {
	case 0:
		key := uint32(l)<<16 | uint32(r)
		lo, hi := 0, min(int(d.U32(12)), max(0, len(d)-28)/6)
		for lo < hi {
			m := int(uint(lo+hi) >> 1)
			if v := d.U32(28 + 6*m); v < key {
				lo = m + 1
			} else if v > key {
				hi = m
			} else {
				return value(32 + 6*m)
			}
		}
	case 2:
		a, _ := aatLookup(d.At32(16), l, false)
		b, _ := aatLookup(d.At32(20), r, false)
		array := int(d.U32(24))
		if at := int(a) + int(b); at >= array {
			return value(at)
		}
	case 6:
		wide := d.U32(12)&1 != 0
		a, _ := aatLookup(d.At32(20), l, wide)
		b, _ := aatLookup(d.At32(24), r, wide)
		i := int(a) + int(b)
		if i >= 1<<24 {
			return 0
		}
		at := int(d.U32(28))
		if !wide {
			v := d.I16(at + 2*i)
			if k.tuples != 0 {
				v = d.I16(int(d.U32(32)) + int(uint16(v)))
			}
			return int32(v)
		}
		v := int32(d.U32(at + 4*i))
		if k.tuples != 0 {
			v = int32(d.I16(int(d.U32(32)) + int(v)))
		}
		return v
	}
	return 0
}

func (s *Shaper) placeAAT() {
	b, w := &s.b, &s.aat
	w.font, w.turned = s.f, false
	crossed := false
	for i := range s.f.aat.kern {
		k := &s.f.aat.kern[i]
		if (k.coverage&aatVertical != 0) != (b.dir >= TTB) {
			continue
		}
		cross := k.coverage&kerxCross != 0
		if cross && !crossed {
			crossed = true
			b.chain()
		}
		w.turn(b, (k.coverage&kerxBack != 0) != (b.dir&1 != 0))
		if s.p.kernMask == 0 && !(cross && (k.kind == 1 || k.kind == 4)) {
			continue
		}
		w.table, w.inPlace, w.cross = k.d.From(12), true, cross
		switch k.kind {
		case 0, 2, 6:
			if k.coverage&kerxBack == 0 {
				s.kernPairs(cross, k.pair)
			}
		case 1:
			w.kind, w.actions = aatKerning, int(k.d.U32(28))
			if w.actions != 0 {
				s.drive(&k.m, 0)
			}
		case 4:
			w.kind, w.control = aatAttach, int(k.d.U32(28))
			s.drive(&k.m, 0)
		}
	}
	w.turn(b, false)
}

// chain lets each glyph hang on the one before it, so that what moves one across
// the line moves those after it too.
func (b *buffer) chain() {
	for i := range b.pos {
		b.pos[i].kind = onCursive
		b.pos[i].chain = 1
		if b.dir&1 == 0 {
			b.pos[i].chain = -1
		}
	}
}

// kernMachine kerns with a machine of the table kern.
func (s *Shaper) kernMachine(t *kernSub) {
	if s.p.kernMask == 0 && !t.cross {
		return
	}
	var m aatMachine
	m.initOld(t.d.From(t.head))
	w := &s.aat
	w.font, w.kind, w.table, w.inPlace, w.cross, w.actions = s.f, aatKerning, m.d, true, t.cross, 0
	s.drive(&m, 0)
}

func (s *Shaper) kernAAT(e aatEntry) {
	b, w := &s.b, &s.aat
	if e.flags&0x2000 != 0 {
		w.depth = 0
	}
	if e.flags&0x8000 != 0 {
		if w.depth < len(w.stack) {
			w.stack[w.depth] = b.idx
			w.depth++
		} else {
			w.depth = 0
		}
	}
	if !w.acts(e) || w.depth == 0 {
		return
	}
	at := e.flags & 0x3FFF
	if w.actions != 0 {
		at = w.actions + 2*e.a
	}
	mask := s.p.kernMask
	for last := false; !last && w.depth > 0; at += 2 {
		if at+2 > len(w.table) {
			w.depth = 0
			return
		}
		w.depth--
		i := w.stack[w.depth]
		v := int32(w.table.I16(at))
		if i >= len(b.pos) {
			continue
		}
		last = v&1 != 0
		v &^= 1
		p := &b.pos[i]
		switch vertical := b.dir >= TTB; {
		case w.cross && v == -0x8000:
			p.kind, p.chain = 0, 0
			if vertical {
				p.xOff = 0
			} else {
				p.yOff = 0
			}
		case w.cross:
			if p.kind != 0 {
				if vertical {
					p.xOff += v
				} else {
					p.yOff += v
				}
				b.has |= hasAttachment
			}
		case b.info[i].mask&mask == 0:
		case vertical:
			p.yAdv += v
			p.yOff += v
		default:
			p.xAdv += v
			p.xOff += v
		}
	}
}

// anchor returns a point of a glyph in the table ankr.
func (a *aatTables) anchor(g font.GID, i int) (x, y int32) {
	off, ok := aatLookup(a.ankr.At32(4), g, false)
	d := a.ankr.At32(8).From(int(off))
	if !ok || i >= int(d.U32(0)) {
		return 0, 0
	}
	return int32(d.I16(4 + 4*i)), int32(d.I16(6 + 4*i))
}

func (s *Shaper) attachAAT(e aatEntry) {
	b, w := &s.b, &s.aat
	if w.marked && e.a != 0xFFFF && b.idx < len(b.info) {
		p := &b.pos[b.idx]
		d := w.table.From(w.control & 0xFFFFFF)
		mark, cur := b.info[w.mark].gid, b.info[b.idx].gid
		switch w.control >> 30 {
		case 0: // points of the outlines
			mx, my, ok1 := s.f.font.ContourPoint(&s.outline, mark, d.U16(4*e.a))
			cx, cy, ok2 := s.f.font.ContourPoint(&s.outline, cur, d.U16(4*e.a+2))
			if !ok1 || !ok2 {
				return
			}
			p.xOff, p.yOff = round(mx)-round(cx), round(my)-round(cy)
		case 1:
			mx, my := s.f.aat.anchor(mark, d.U16(4*e.a))
			cx, cy := s.f.aat.anchor(cur, d.U16(4*e.a+2))
			p.xOff, p.yOff = mx-cx, my-cy
		case 2:
			p.xOff = int32(d.I16(8*e.a)) - int32(d.I16(8*e.a+4))
			p.yOff = int32(d.I16(8*e.a+2)) - int32(d.I16(8*e.a+6))
		}
		p.kind = onMark
		p.chain = int16(w.mark - b.idx)
		if w.turned {
			p.chain = -p.chain
		}
		b.has |= hasAttachment
	}
	if e.flags&0x8000 != 0 {
		w.marked, w.mark = true, b.idx
	}
}

const defaultSize = 12 // points, for tracking

// track adds the space between glyphs that a font wants at a size.
func (s *Shaper) track(size float32) {
	b, d := &s.b, s.f.aat.tracks
	if size <= 0 {
		size = defaultSize
	}
	t := d.At16(6)
	if b.dir >= TTB {
		t = d.At16(8)
	}
	v := round(tracking(d, t, size))
	if v == 0 {
		return
	}
	for i := range b.info {
		if b.info[i].uni&uniContinuation != 0 && i > 0 {
			continue
		}
		if b.dir < TTB {
			b.pos[i].xAdv += v
		} else {
			b.pos[i].yAdv += v
		}
	}
}

// tracking returns the normal one of the tracks of a table.
func tracking(d, t be.Data, size float32) float32 {
	tracks, sizes := t.Count(0, 8, 8), t.U16(2)
	if tracks == 0 || sizes == 0 {
		return 0
	}
	fixed := func(v uint32) float32 { return float32(int32(v)) / 65536 }
	table := d.From(int(t.U32(4)))
	value := func(track int) float32 {
		vs := d.From(t.U16(8 + 8*track + 6))
		i := 0
		for i < sizes && fixed(table.U32(4*i)) < size {
			i++
		}
		if i == 0 || sizes == 1 {
			return float32(vs.I16(0))
		}
		if i == sizes {
			return float32(vs.I16(2 * (sizes - 1)))
		}
		s0, s1 := fixed(table.U32(4*(i-1))), fixed(table.U32(4*i))
		v0, v1 := float32(vs.I16(2*(i-1))), float32(vs.I16(2*i))
		if s1 <= s0 || size == s1 {
			return v1
		}
		return v0 + float32((size-s0)/(s1-s0)*(v1-v0))
	}
	if tracks == 1 {
		return value(0)
	}
	i, j := 0, tracks-1
	at := func(i int) float32 { return fixed(t.U32(8 + 8*i)) }
	for i+1 < tracks && at(i+1) <= 0 {
		i++
	}
	for j > 0 && at(j-1) >= 0 {
		j--
	}
	if i == j || at(i) == at(j) {
		return value(i)
	}
	a, b := value(i), value(j)
	return a + float32((0-at(i))/(at(j)-at(i))*(b-a))
}
