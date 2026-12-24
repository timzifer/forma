package shaping

import (
	"math"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/be"
)

// How a glyph hangs on another.
const (
	onMark = 1 << iota
	onCursive
)

func (c *applier) position(s *subtable, i int) bool {
	b, d := c.b, s.d
	switch s.kind {
	case posSingle:
		at := s.at
		if s.format == 2 {
			if i >= s.n {
				return false
			}
			at += i * int(s.size1)
		}
		c.value(d, d, at, s.v1, &b.pos[b.idx])
		b.idx++
		return true
	case posPair:
		return c.pair(s, i)
	case posCursive:
		return c.cursive(s, i)
	case posMarkBase, posMarkLig:
		return c.markToBase(s, i)
	case posMarkMark:
		return c.markToMark(s, i)
	}
	return false
}

// value adds a value record to the place of a glyph and reports whether it had
// something in it. Offsets in it count from base.
func (c *applier) value(d, base be.Data, at int, format uint16, p *pos) bool {
	if format == 0 {
		return false
	}
	some := false
	for bit := uint16(1); bit <= 0x80; bit <<= 1 {
		if format&bit == 0 {
			continue
		}
		var v int32
		if bit < 0x10 {
			v = int32(d.I16(at))
		} else if off := d.U16(at); off != 0 && c.f.hasVar {
			v = c.device(base.From(off))
			some = true
		}
		at += 2
		if v == 0 {
			continue
		}
		switch bit {
		case 0x01, 0x10:
			p.xOff += v
		case 0x02, 0x20:
			p.yOff += v
		case 0x04, 0x40:
			if c.vertical {
				continue
			}
			p.xAdv += v
		case 0x08, 0x80:
			if !c.vertical {
				continue
			}
			p.yAdv -= v
		}
		some = true
	}
	return some
}

// device returns the change of a value in a variable font. The tables for
// single sizes in pixels are left out.
func (c *applier) device(d be.Data) int32 {
	if !c.f.hasVar || d.U16(4) != 0x8000 {
		return 0
	}
	return round(c.f.store.Delta(d.U16(0), d.U16(2)))
}

func round(v float32) int32 { return int32(math.Floor(float64(v) + 0.5)) }

// pair finds the values for a glyph, the i-th of the subtable, and one after it.
// at is their place in base.
func (s *subtable) pair(i int, g, h font.GID) (base be.Data, at int, ok bool) {
	if s.format == 1 {
		if i >= s.n {
			return nil, 0, false
		}
		base = s.d.At16(10 + 2*i)
		size := 2 + int(s.size1) + int(s.size2)
		n := base.Count(0, 2, size)
		lo, hi := 0, n
		for lo < hi {
			m := int(uint(lo+hi) >> 1)
			if base.U16(2+size*m) < int(h) {
				lo = m + 1
			} else {
				hi = m
			}
		}
		at = 2 + size*lo
		if lo == n || base.U16(at) != int(h) {
			return nil, 0, false
		}
		return base, at + 2, true
	}
	k2 := s.class2.class(h)
	k1 := s.class1.class(g)
	if k2 >= s.n2 || k1 >= s.n {
		return nil, 0, false
	}
	return s.d, s.at + (k1*s.n2+k2)*(int(s.size1)+int(s.size2)), true
}

func (c *applier) pair(s *subtable, i int) bool {
	b := c.b
	j := c.next(b.idx, 0, nil)
	if j < 0 {
		return false
	}
	base, at, ok := s.pair(i, b.info[b.idx].gid, b.info[j].gid)
	if !ok {
		return false
	}
	some := c.value(base, base, at, s.v1, &b.pos[b.idx])
	some = c.value(base, base, at+int(s.size1), s.v2, &b.pos[j]) || some
	if some {
		b.unsafe(b.idx, j+1)
	}
	if s.v2 != 0 {
		j++
		b.unsafe(b.idx, j+1)
	}
	b.idx = j
	return true
}

func (c *applier) anchor(d be.Data) (x, y int32) {
	x, y = int32(d.I16(2)), int32(d.I16(4))
	if d.U16(0) == 3 && c.f.hasVar {
		if o := d.At16(6); o != nil {
			x += c.device(o)
		}
		if o := d.At16(8); o != nil {
			y += c.device(o)
		}
	}
	return x, y
}

func (c *applier) cursive(s *subtable, k int) bool {
	b := c.b
	if k >= s.n {
		return false
	}
	entry := s.d.At16(6 + 4*k)
	if entry == nil {
		return false
	}
	j := b.idx
	i := c.back(j, c.props)
	if i < 0 {
		return false
	}
	if k = s.cov.index(b.info[i].gid); k < 0 || k >= s.n {
		return false
	}
	exit := s.d.At16(8 + 4*k)
	if exit == nil {
		return false
	}
	b.unsafe(i, j+1)
	exitX, exitY := c.anchor(exit)
	entryX, entryY := c.anchor(entry)
	p := b.pos
	switch {
	case !c.vertical && c.forward:
		p[i].xAdv = exitX + p[i].xOff
		d := entryX + p[j].xOff
		p[j].xAdv -= d
		p[j].xOff -= d
	case !c.vertical:
		d := exitX + p[i].xOff
		p[i].xAdv -= d
		p[i].xOff -= d
		p[j].xAdv = entryX + p[j].xOff
	case c.forward:
		p[i].yAdv = exitY + p[i].yOff
		d := entryY + p[j].yOff
		p[j].yAdv -= d
		p[j].yOff -= d
	default:
		d := exitY + p[i].yOff
		p[i].yAdv -= d
		p[i].yOff -= d
		p[j].yAdv = entryY
	}
	// Each glyph hangs on another, and the last stands on the line. Which end
	// that is depends on a flag.
	child, parent := i, j
	x, y := entryX-exitX, entryY-exitY
	if c.props&flagRTL == 0 {
		child, parent = parent, child
		x, y = -x, -y
	}
	c.turn(child, parent, 0)
	b.idx++
	if d := parent - child; int(int16(d)) != d {
		p[child].chain = 0
		return true
	}
	p[child].kind = onCursive
	p[child].chain = int16(parent - child)
	b.has |= hasAttachment
	if c.vertical {
		p[child].xOff = x
	} else {
		p[child].yOff = y
	}
	if p[parent].chain == -p[child].chain {
		p[parent].chain = 0
		if c.vertical {
			p[parent].xOff = 0
		} else {
			p[parent].yOff = 0
		}
	}
	return true
}

// turn lets the chain that i hangs on hang on i.
func (c *applier) turn(i, parent, depth int) {
	p := c.b.pos
	d := p[i].chain
	if depth > maxNesting || d == 0 || p[i].kind&onCursive == 0 {
		return
	}
	p[i].chain = 0
	j := i + int(d)
	if j == parent || j < 0 || j >= len(p) {
		return
	}
	c.turn(j, parent, depth+1)
	if c.vertical {
		p[j].xOff = -p[i].xOff
	} else {
		p[j].yOff = -p[i].yOff
	}
	p[j].chain, p[j].kind = -d, p[i].kind
}

// attach hangs the present glyph, a mark, on the glyph at j by the k-th anchors
// of an array that has as many rows as there are kinds of glyphs.
func (c *applier) attach(s *subtable, mark int, array be.Data, k, j int) bool {
	b := c.b
	marks := s.d.From(s.at)
	if mark >= marks.U16(0) {
		return false
	}
	class := marks.U16(2 + 4*mark)
	if class >= s.n || k >= array.U16(0) {
		return false
	}
	base := array.At16(2 + 2*(k*s.n+class))
	if base == nil {
		return false
	}
	b.unsafe(j, b.idx+1)
	mx, my := c.anchor(marks.At16(4 + 4*mark))
	bx, by := c.anchor(base)
	p := &b.pos[b.idx]
	d := j - b.idx
	b.idx++
	if int(int16(d)) != d {
		p.chain = 0
		return true
	}
	p.chain, p.kind = int16(d), onMark
	p.xOff, p.yOff = bx-mx, by-my
	// What the glyph is moved by for others in a cursive chain comes later, so
	// far as it is not yet known.
	for i, n := j, 0; n < len(b.pos); n++ {
		if c.vertical {
			p.xOff += b.pos[i].xOff
		} else {
			p.yOff += b.pos[i].yOff
		}
		if b.pos[i].kind&onCursive == 0 || b.pos[i].chain == 0 {
			break
		}
		if i += int(b.pos[i].chain); i < 0 || i >= len(b.pos) {
			break
		}
	}
	b.has |= hasAttachment
	return true
}

func (c *applier) markToBase(s *subtable, mark int) bool {
	b := c.b
	if c.baseUntil > b.idx {
		c.base, c.baseUntil = -1, 0
	}
	in := b.info
	for j := b.idx - 1; j >= c.baseUntil; j-- {
		g := &in[j]
		if !c.fits(g, flagMarks) || g.ignorable() && g.uni&c.blockIn == 0 || g.mask&c.mask == 0 {
			continue
		}
		// Of the pieces of one glyph the marks go to the first.
		ok := !g.multiplied() || g.ligComp() == 0
		if s.kind == posMarkBase && !ok {
			ok = j == 0 || in[j-1].mark() || !in[j-1].multiplied() || g.ligID() != in[j-1].ligID() || g.ligComp() != in[j-1].ligComp()+1
		}
		if ok || s.cov2.index(g.gid) >= 0 {
			c.base = j
			break
		}
	}
	c.baseUntil = b.idx
	if c.base < 0 {
		return false
	}
	j := c.base
	k := s.cov2.index(in[j].gid)
	if k < 0 {
		return false
	}
	array := s.d.From(s.at2)
	if s.kind == posMarkLig {
		if k >= array.U16(0) {
			return false
		}
		array = array.At16(2 + 2*k)
		n := array.U16(0)
		if n == 0 {
			return false
		}
		k = n - 1
		id, comp := in[j].ligID(), int(in[b.idx].ligComp())
		if id != 0 && id == in[b.idx].ligID() && comp > 0 {
			k = min(comp, n) - 1
		}
	}
	return c.attach(s, mark, array, k, j)
}

func (c *applier) markToMark(s *subtable, mark int) bool {
	b := c.b
	j := c.back(b.idx, c.props&^flagIgnore)
	if j < 0 || !b.info[j].mark() {
		return false
	}
	id1, id2 := b.info[b.idx].ligID(), b.info[j].ligID()
	comp1, comp2 := b.info[b.idx].ligComp(), b.info[j].ligComp()
	switch {
	case id1 == id2 && (id1 == 0 || comp1 == comp2):
	case id1 != id2 && (id1 > 0 && comp1 == 0 || id2 > 0 && comp2 == 0):
		// One of the marks is a ligature itself.
	default:
		return false
	}
	k := s.cov2.index(b.info[j].gid)
	if k < 0 {
		return false
	}
	return c.attach(s, mark, s.d.From(s.at2), k, j)
}

// settle adds to the place of each glyph that of the one it hangs on.
func (b *buffer) settle(d Direction) {
	if b.has&hasAttachment == 0 {
		return
	}
	if d == LTR || d == TTB {
		for i := range b.pos {
			if b.pos[i].chain != 0 {
				b.settleOne(i, d, 0)
			}
		}
	} else {
		for i := len(b.pos) - 1; i >= 0; i-- {
			if b.pos[i].chain != 0 {
				b.settleOne(i, d, 0)
			}
		}
	}
}

func (b *buffer) settleOne(i int, d Direction, depth int) {
	p := b.pos
	j, kind := i+int(p[i].chain), p[i].kind
	p[i].chain = 0
	if j < 0 || j >= len(p) || depth > 4096 {
		return
	}
	if p[j].chain != 0 {
		b.settleOne(j, d, depth+1)
	}
	horizontal, forward := d < TTB, d == LTR || d == TTB
	if horizontal != (kind&onCursive != 0) {
		p[i].xOff += p[j].xOff
	} else {
		p[i].yOff += p[j].yOff
	}
	if kind&onCursive != 0 {
		return
	}
	// The mark stands after the advances from the glyph to it; take them back.
	from, to, sign := j, i, int32(-1)
	if j > i {
		from, to, sign = i, j, 1
	}
	if !forward {
		from, to, sign = from+1, to+1, -sign
	}
	for k := from; k < to; k++ {
		p[i].xOff += sign * p[k].xAdv
		p[i].yOff += sign * p[k].yAdv
	}
}

func (f *layoutFont) vorigin(o *font.Outline, g font.GID) (x, y int32) {
	a, b := f.font.VOrigin(o, g)
	return int32(a), int32(b)
}
