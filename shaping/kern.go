package shaping

import (
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/be"
)

// kernTable is the table kern, of Microsoft or Apple.
type kernTable struct {
	ok      bool
	cross   bool // moves glyphs across the line
	machine bool
	subs    []kernSub
}

type kernSub struct {
	d        be.Data // from the header on
	head     int     // its size
	format   int
	vertical bool
	cross    bool
	varies   bool
}

func (k *kernTable) init(d be.Data) {
	if len(d) < 4 {
		return
	}
	apple := d.U16(0) == 1
	n, at := d.U16(2), 4
	if apple {
		n, at = int(d.U32(4)), 8
	}
	for i := 0; i < min(n, maxSubtables) && at+6 <= len(d); i++ {
		s := kernSub{}
		size, flags := 0, 0
		if apple {
			size, flags = int(d.U32(at)), d.U8(at+4)
			s.head, s.format = 8, d.U8(at+5)
			s.vertical, s.cross, s.varies = flags&0x80 != 0, flags&0x40 != 0, flags&0x20 != 0
		} else {
			size, flags = d.U16(at+2), d.U8(at+5)
			s.head, s.format = 6, d.U8(at+4)
			s.vertical, s.cross = flags&1 == 0, flags&4 != 0
			// The size does not fit for large tables, which are the only ones.
			if i == n-1 {
				size = len(d) - at
			}
		}
		if size < s.head {
			break
		}
		s.d = d.Slice(at, min(size, len(d)-at))
		at += size
		if s.format > 3 {
			continue
		}
		k.ok = true
		k.cross = k.cross || s.cross
		k.machine = k.machine || s.format == 1
		k.subs = append(k.subs, s)
	}
}

func (s *kernSub) pair(l, r font.GID) int32 {
	d, h := s.d, s.head
	switch s.format {
	case 0:
		key := uint32(l)<<16 | uint32(r)
		lo, hi := 0, d.Count(h, h+8, 6)
		for lo < hi {
			m := int(uint(lo+hi) >> 1)
			if v := d.U32(h + 8 + 6*m); v < key {
				lo = m + 1
			} else if v > key {
				hi = m
			} else {
				return int32(d.I16(h + 12 + 6*m))
			}
		}
	case 2:
		// The classes are offsets already, the one on the left with that of the
		// array in it.
		class := func(at int, g font.GID) int {
			t := d.From(d.U16(at))
			if i := int(g) - t.U16(0); i >= 0 && i < t.U16(2) {
				return t.U16(4 + 2*i)
			}
			return 0
		}
		at := class(h+2, l) + class(h+4, r)
		if at >= d.U16(h+6) {
			return int32(d.I16(at))
		}
	case 3:
		glyphs := d.U16(h)
		values, left, right := d.U8(h+2), d.U8(h+3), d.U8(h+4)
		if int(l) >= glyphs || int(r) >= glyphs {
			return 0
		}
		at := h + 6 + 2*values
		a, b := d.U8(at+int(l)), d.U8(at+glyphs+int(r))
		if a >= left || b >= right {
			return 0
		}
		if i := d.U8(at + 2*glyphs + a*right + b); i < values {
			return int32(d.I16(h + 6 + 2*i))
		}
	}
	return 0
}

// kern moves pairs of glyphs by the table kern.
func (s *Shaper) kern() {
	b := &s.b
	k := &s.f.kern
	if k.cross {
		b.chain()
	}
	turned := false
	for i := range k.subs {
		t := &k.subs[i]
		if t.varies || t.vertical != (b.dir >= TTB) {
			continue
		}
		if back := b.dir&1 != 0; back != turned {
			reverse(b.info)
			b.reversePos()
			turned = back
		}
		if t.format == 1 {
			s.kernMachine(t)
		} else {
			s.kernPairs(t.cross, t.pair)
		}
	}
	if turned {
		reverse(b.info)
		b.reversePos()
	}
}

func (s *Shaper) kernPairs(cross bool, pair func(l, r font.GID) int32) {
	b, c := &s.b, &s.a
	mask := s.p.kernMask
	if mask == 0 {
		return
	}
	c.start(b, s.f, &s.f.gpos, nil, b.dir)
	c.use(flagMarks, mask, true, true, false, false)
	in, p := b.info, b.pos
	for i := 0; i < len(in); {
		if in[i].mask&mask == 0 {
			i++
			continue
		}
		j := c.next(i, 0, nil)
		if j < 0 {
			i++
			continue
		}
		v := pair(in[i].gid, in[j].gid)
		if v != 0 {
			half := v >> 1
			switch {
			case cross && b.dir < TTB:
				p[j].yOff = v
				b.has |= hasAttachment
			case cross:
				p[j].xOff = v
				b.has |= hasAttachment
			case b.dir < TTB:
				p[i].xAdv += half
				p[j].xAdv += v - half
				p[j].xOff += v - half
			default:
				p[i].yAdv += half
				p[j].yAdv += v - half
				p[j].yOff += v - half
			}
			b.unsafe(i, j+1)
		}
		i = j
	}
}
