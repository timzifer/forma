package font

import (
	"math"
	"strconv"

	"github.com/timzifer/forma/internal/be"
)

// cffFont holds the outlines of a CFF or CFF2 table.
type cffFont struct {
	data    be.Data
	two     bool
	chars   index
	global  index
	private []private
	fds     be.Data // FDSelect, nil if there is one private dictionary
	charset be.Data
	store   store
	glyphs  int
	cid     bool

	strings  index
	charsetN int // of a predefined charset, else 0
	encoding int // offset, or 0 or 1 for a predefined one
	top      be.Data
	fdArray  index
}

type private struct {
	subrs index
	vs    int
	// The width of glyphs that do not say it, and what others add theirs to.
	width, nominal float32
	dict           be.Data
	shape          *shape
}

// index is a list of byte strings.
type index struct {
	n, size int
	offs    be.Data
	data    be.Data // one byte in front of the first
}

func readIndex(d be.Data, at int, two bool) (x index, next int) {
	if two {
		x.n = int(d.U32(at))
		at += 4
	} else {
		x.n = d.U16(at)
		at += 2
	}
	if x.n == 0 {
		return x, at
	}
	x.size = d.U8(at)
	at++
	if x.size < 1 || x.size > 4 || x.n > len(d)/x.size {
		return index{}, len(d)
	}
	x.offs = d.From(at)
	at += (x.n+1)*x.size - 1
	x.data = d.From(at)
	return x, at + x.off(x.n)
}

func (x *index) off(i int) int {
	v := 0
	for k := range x.size {
		v = v<<8 | x.offs.U8(i*x.size+k)
	}
	return v
}

func (x *index) get(i int) be.Data {
	if i < 0 || i >= x.n {
		return nil
	}
	a := x.off(i)
	return x.data.Slice(a, x.off(i+1)-a)
}

// dict calls f with the operators of a dictionary and their operands.
func dict(d be.Data, f func(op int, v []float64)) {
	rawDict(d, func(op int, v []float64, _ be.Data) { f(op, v) })
}

// rawDict calls f also with the bytes of the operands.
func rawDict(d be.Data, f func(op int, v []float64, raw be.Data)) {
	start := 0
	var stack [48]float64
	n := 0
	push := func(v float64) {
		if n < len(stack) {
			stack[n] = v
			n++
		}
	}
	for at := 0; at < len(d); {
		b := int(d[at])
		at++
		switch {
		case b <= 21 || b == 24: // 24 is vstore of CFF2
			raw := d[start : at-1]
			if b == 12 {
				b = 12<<8 | d.U8(at)
				at++
			}
			f(b, stack[:n], raw)
			n, start = 0, at
		case b == 28:
			push(float64(d.I16(at)))
			at += 2
		case b == 29:
			push(float64(d.I32(at)))
			at += 4
		case b == 30:
			var s []byte
			for done := false; !done && at < len(d) && len(s) < 64; at++ {
				for _, x := range [2]byte{d[at] >> 4, d[at] & 15} {
					switch {
					case x < 10:
						s = append(s, '0'+x)
					case x == 10:
						s = append(s, '.')
					case x == 11:
						s = append(s, 'E')
					case x == 12:
						s = append(s, 'E', '-')
					case x == 14:
						s = append(s, '-')
					case x == 15:
						done = true
					}
					if done {
						break
					}
				}
			}
			v, _ := strconv.ParseFloat(string(s), 64)
			push(v)
		case b >= 32 && b <= 246:
			push(float64(b - 139))
		case b >= 247 && b <= 250:
			push(float64((b-247)*256 + d.U8(at) + 108))
			at++
		case b >= 251 && b <= 254:
			push(float64(-(b-251)*256 - d.U8(at) - 108))
			at++
		}
	}
}

const maxPrivate = 1024

func readCFF(d be.Data, two bool, glyphs int) *cffFont {
	c := &cffFont{data: d, two: two, glyphs: glyphs}
	var top be.Data
	at := d.U8(2)
	if two {
		size := d.U16(3)
		top = d.Slice(at, size)
		c.global, _ = readIndex(d, at+size, true)
	} else {
		_, at = readIndex(d, at, false) // names
		var tops index
		tops, at = readIndex(d, at, false)
		top = tops.get(0)
		c.strings, at = readIndex(d, at, false)
		c.global, _ = readIndex(d, at, false)
	}
	c.top = top
	var chars, fdArray, fdSelect, store, charset int
	var priv [2]int
	dict(top, func(op int, v []float64) {
		if len(v) == 0 {
			return
		}
		x := int(v[len(v)-1])
		switch op {
		case 15:
			charset = x
		case 16:
			c.encoding = x
		case 17:
			chars = x
		case 18:
			if len(v) >= 2 {
				priv = [2]int{int(v[0]), int(v[1])}
			}
		case 24:
			store = x
		case 12<<8 | 30:
			c.cid = true
		case 12<<8 | 36:
			fdArray = x
		case 12<<8 | 37:
			fdSelect = x
		}
	})
	if chars <= 0 {
		return nil
	}
	c.chars, _ = readIndex(d, chars, two)
	if c.chars.n == 0 {
		return nil
	}
	if charset > 2 {
		c.charset = d.From(charset)
	} else if !c.cid {
		c.charsetN = charset
	}
	if two && store > 0 {
		c.store = readStore(d.From(store + 2))
	}
	readPrivate := func(size, off int) private {
		p := d.Slice(off, size)
		out := private{dict: p}
		dict(p, func(op int, v []float64) {
			if len(v) == 0 {
				return
			}
			switch op {
			case 19:
				out.subrs, _ = readIndex(d, off+int(v[0]), two)
			case 20:
				out.width = float32(v[0])
			case 21:
				out.nominal = float32(v[0])
			case 22:
				out.vs = int(v[0])
			}
		})
		return out
	}
	if fdArray > 0 {
		fonts, _ := readIndex(d, fdArray, two)
		c.fdArray = fonts
		for i := range min(fonts.n, maxPrivate) {
			priv = [2]int{}
			dict(fonts.get(i), func(op int, v []float64) {
				if op == 18 && len(v) >= 2 {
					priv = [2]int{int(v[0]), int(v[1])}
				}
			})
			c.private = append(c.private, readPrivate(priv[0], priv[1]))
		}
		if fdSelect > 0 {
			c.fds = d.From(fdSelect)
		}
	} else {
		c.private = []private{readPrivate(priv[0], priv[1])}
	}
	if len(c.private) == 0 {
		c.private = []private{{}}
	}
	return c
}

// dictOf returns the private dictionary of a glyph.
func (c *cffFont) dictOf(g GID) *private {
	i := 0
	if d := c.fds; d != nil {
		switch d.U8(0) {
		case 0:
			i = d.U8(1 + int(g))
		case 3:
			lo, hi := 0, d.Count(1, 3, 3)
			for hi-lo > 1 {
				m := (lo + hi) / 2
				if d.U16(3+3*m) <= int(g) {
					lo = m
				} else {
					hi = m
				}
			}
			i = d.U8(5 + 3*lo)
		case 4:
			lo, hi := 0, min(int(d.U32(1)), len(d)/6)
			for hi-lo > 1 {
				m := (lo + hi) / 2
				if int(d.U32(5+6*m)) <= int(g) {
					lo = m
				} else {
					hi = m
				}
			}
			i = d.U16(9 + 6*lo)
		}
	}
	if i >= len(c.private) {
		i = 0
	}
	return &c.private[i]
}

// CID returns the character identifier of a glyph of a CID-keyed CFF font, as
// PDF files use it. ok is false for other fonts.
func (f *Font) CID(g GID) (cid int, ok bool) {
	if f.cff == nil || !f.cff.cid {
		return 0, false
	}
	return f.cff.sid(g), true
}

func (c *cffFont) sid(g GID) int {
	d := c.charset
	if g == 0 || d == nil {
		switch c.charsetN {
		case 1:
			return listed(expertCharset[:], g)
		case 2:
			return listed(expertSubsetCharset[:], g)
		}
		return int(g)
	}
	switch d.U8(0) {
	case 0:
		return d.U16(1 + 2*(int(g)-1))
	case 1, 2:
		size := 2 + d.U8(0)
		first := 1
		for at := 1; at+size <= len(d); at += size {
			left := d.U8(at + 2)
			if size == 4 {
				left = d.U16(at + 2)
			}
			if int(g) <= first+left {
				return d.U16(at) + int(g) - first
			}
			first += left + 1
		}
	}
	return 0
}

func listed(l []uint16, g GID) int {
	if int(g) < len(l) {
		return int(l[g])
	}
	return 0
}

// name returns the name of a glyph.
func (c *cffFont) name(g GID) string {
	if c.cid || c.two || int(g) >= c.chars.n {
		return ""
	}
	sid := c.sid(g)
	if sid == 0 && g != 0 {
		return ""
	}
	if std := standardNames(); sid < len(std) {
		return std[sid]
	} else {
		return string(c.strings.get(sid - len(std)))
	}
}

// codes returns the glyphs of the encoding built into the font.
func (c *cffFont) codes() *[256]GID {
	out := new([256]GID)
	if c.cid || c.two {
		return out
	}
	bySID := make(map[int]GID, c.chars.n)
	for g := min(c.chars.n, 1<<16) - 1; g > 0; g-- {
		bySID[c.sid(GID(g))] = GID(g)
	}
	switch c.encoding {
	case 0:
		for code := range out {
			if sid := standardSID(code); sid != 0 {
				out[code] = bySID[sid]
			}
		}
		return out
	case 1: // for small capitals and old figures; no font in PDF files has it
		return out
	}
	d := c.data.From(c.encoding)
	put := func(code, g int) {
		if code < 256 && g < c.chars.n {
			out[code] = GID(g)
		}
	}
	n, at := d.U8(1), 2
	switch d.U8(0) & 0x7f {
	case 0:
		for i := range n {
			put(d.U8(at), i+1)
			at++
		}
	case 1:
		g := 1
		for range n {
			first := d.U8(at)
			for k := range d.U8(at+1) + 1 {
				put(first+k, g)
				g++
			}
			at += 2
		}
	}
	if d.U8(0)&0x80 != 0 {
		for i := range d.U8(at) {
			if g, ok := bySID[d.U16(at+2+3*i)]; ok {
				put(d.U8(at+1+3*i), int(g))
			}
		}
	}
	return out
}

// charstring runs the programs that draw glyphs.
type charstring struct {
	c       *cffFont
	o       *Outline
	priv    *private
	stack   [513]float32
	n       int
	x, y    float32
	open    bool
	hints   int
	width   bool // the width was looked for
	advance float32
	measure bool  // stop when the width is known
	used    *used // what is run
	steps   int
	scalars []float32 // of the regions the current vsindex names
	regions [64]float32
	all     []float32
	done    bool
	parts   bool // drawing the parts of an accented letter
}

const (
	maxSteps = 1 << 18
	maxCalls = 12
)

func (c *cffFont) outline(f *Font, o *Outline, g GID) bool {
	d := c.chars.get(int(g))
	if d == nil {
		return false
	}
	if o.cff == nil {
		o.cff = new(charstring)
	}
	s := o.cff
	s.c, s.o, s.priv = c, o, c.dictOf(g)
	s.n, s.x, s.y, s.open, s.hints, s.steps, s.done, s.parts = 0, 0, 0, false, 0, 0, false, false
	s.width, s.advance = c.two, s.priv.width
	s.all = f.cff2
	if c.two {
		s.setStore(s.priv.vs)
	}
	s.run(d, 0)
	s.closePath()
	s.priv.shape.apply(o)
	s.c, s.priv, s.o, s.all = nil, nil, nil, nil
	return true
}

func (s *charstring) setStore(i int) {
	d := s.c.store.data.At32(8 + 4*i)
	n := min(d.U16(4), len(s.regions))
	if i >= s.c.store.data.U16(6) {
		n = 0
	}
	s.scalars = s.regions[:n]
	for k := range s.scalars {
		s.scalars[k] = 0
		if r := d.U16(6 + 2*k); r < len(s.all) {
			s.scalars[k] = s.all[r]
		}
	}
}

func (s *charstring) closePath() {
	if s.open {
		s.o.close()
		s.open = false
	}
}

// move only notes the place: a contour begins with its first line, and one
// without lines is none.
func (s *charstring) move(dx, dy float32) {
	s.closePath()
	s.x += dx
	s.y += dy
}

func (s *charstring) begin() {
	if !s.open {
		s.o.moveTo(s.x, s.y)
		s.open = true
	}
}

func (s *charstring) line(dx, dy float32) {
	s.begin()
	s.x += dx
	s.y += dy
	s.o.lineTo(s.x, s.y)
}

func (s *charstring) curve(ax, ay, bx, by, cx, cy float32) {
	s.begin()
	x1, y1 := s.x+ax, s.y+ay
	x2, y2 := x1+bx, y1+by
	s.x, s.y = x2+cx, y2+cy
	s.o.cubicTo(x1, y1, x2, y2, s.x, s.y)
}

func (s *charstring) push(v float32) {
	if s.n < len(s.stack) {
		s.stack[s.n] = v
		s.n++
	}
}

func (s *charstring) pop() float32 {
	if s.n == 0 {
		return 0
	}
	s.n--
	return s.stack[s.n]
}

// args returns the operands, without the width that may be in front of the first
// ones. n is how many the operator takes, or -1 for an even number.
func (s *charstring) args(n int) []float32 {
	v := s.stack[:s.n]
	if !s.width {
		s.width = true
		if n >= 0 && len(v) > n || n < 0 && len(v)%2 == 1 {
			if !s.parts {
				s.advance = s.priv.nominal + v[0]
			}
			v = v[1:]
		}
		s.done = s.done || s.measure
	}
	return v
}

func (s *charstring) call(x *index, depth int) {
	bias := 107
	if x.n >= 33900 {
		bias = 32768
	} else if x.n >= 1240 {
		bias = 1131
	}
	i := int(s.pop()) + bias
	if d := x.get(i); d != nil && depth < maxCalls {
		if s.used != nil {
			s.used.subr(s, x, i)
		}
		s.run(d, depth+1)
	}
}

func (s *charstring) run(d be.Data, depth int) {
	for at := 0; at < len(d) && !s.done; {
		if s.steps++; s.steps > maxSteps || len(s.o.Points) > maxPoints {
			s.done = true
			return
		}
		b := int(d[at])
		at++
		switch {
		case b >= 32 && b <= 246:
			s.push(float32(b - 139))
			continue
		case b >= 247 && b <= 250:
			s.push(float32((b-247)*256 + d.U8(at) + 108))
			at++
			continue
		case b >= 251 && b <= 254:
			s.push(float32(-(b-251)*256 - d.U8(at) - 108))
			at++
			continue
		case b == 255:
			s.push(float32(d.I32(at)) / 65536)
			at += 4
			continue
		case b == 28:
			s.push(float32(d.I16(at)))
			at += 2
			continue
		}
		switch b {
		case 1, 3, 18, 23: // hstem, vstem, hstemhm, vstemhm
			s.hints += len(s.args(-1)) / 2
		case 19, 20: // hintmask, cntrmask
			s.hints += len(s.args(-1)) / 2
			at += (s.hints + 7) / 8
		case 21: // rmoveto
			if v := s.args(2); len(v) >= 2 {
				s.move(v[len(v)-2], v[len(v)-1])
			}
		case 22: // hmoveto
			if v := s.args(1); len(v) >= 1 {
				s.move(v[len(v)-1], 0)
			}
		case 4: // vmoveto
			if v := s.args(1); len(v) >= 1 {
				s.move(0, v[len(v)-1])
			}
		case 5: // rlineto
			for v := s.stack[:s.n]; len(v) >= 2; v = v[2:] {
				s.line(v[0], v[1])
			}
		case 6, 7: // hlineto, vlineto
			for i, v := range s.stack[:s.n] {
				if (i%2 == 0) == (b == 6) {
					s.line(v, 0)
				} else {
					s.line(0, v)
				}
			}
		case 8: // rrcurveto
			for v := s.stack[:s.n]; len(v) >= 6; v = v[6:] {
				s.curve(v[0], v[1], v[2], v[3], v[4], v[5])
			}
		case 24: // rcurveline
			v := s.stack[:s.n]
			for ; len(v) >= 8; v = v[6:] {
				s.curve(v[0], v[1], v[2], v[3], v[4], v[5])
			}
			if len(v) >= 2 {
				s.line(v[0], v[1])
			}
		case 25: // rlinecurve
			v := s.stack[:s.n]
			for ; len(v) >= 8; v = v[2:] {
				s.line(v[0], v[1])
			}
			if len(v) >= 6 {
				s.curve(v[0], v[1], v[2], v[3], v[4], v[5])
			}
		case 26: // vvcurveto
			v, dx := s.stack[:s.n], float32(0)
			if len(v)%2 == 1 {
				dx, v = v[0], v[1:]
			}
			for ; len(v) >= 4; v = v[4:] {
				s.curve(dx, v[0], v[1], v[2], 0, v[3])
				dx = 0
			}
		case 27: // hhcurveto
			v, dy := s.stack[:s.n], float32(0)
			if len(v)%2 == 1 {
				dy, v = v[0], v[1:]
			}
			for ; len(v) >= 4; v = v[4:] {
				s.curve(v[0], dy, v[1], v[2], v[3], 0)
				dy = 0
			}
		case 30, 31: // vhcurveto, hvcurveto
			across := b == 31
			for v := s.stack[:s.n]; len(v) >= 4; v = v[4:] {
				last := float32(0)
				if len(v) == 5 {
					last = v[4]
				}
				if across {
					s.curve(v[0], 0, v[1], v[2], last, v[3])
				} else {
					s.curve(0, v[0], v[1], v[2], v[3], last)
				}
				across = !across
			}
		case 10: // callsubr
			s.call(&s.priv.subrs, depth)
			continue
		case 29: // callgsubr
			s.call(&s.c.global, depth)
			continue
		case 11: // return
			if !s.c.two {
				return
			}
		case 14: // endchar
			if s.c.two {
				break
			}
			v := s.args(0)
			if len(v) == 5 { // a width in front, as four are the operands
				v = v[1:]
			}
			if s.n == 4 {
				v = s.stack[:4]
			}
			if len(v) >= 4 && !s.parts {
				s.accent(v[0], v[1], int(v[2]), int(v[3]))
			}
			s.done = true
			return
		case 15: // vsindex
			if s.c.two {
				s.setStore(int(s.pop()))
			}
		case 16: // blend
			if s.c.two {
				s.blend()
				continue
			}
		case 12:
			op := d.U8(at)
			at++
			if s.escape(op) {
				continue
			}
		}
		s.n = 0
	}
}

func (s *charstring) blend() {
	n, k := int(s.pop()), len(s.scalars)
	if n <= 0 || n*(k+1) > s.n {
		s.n = 0
		return
	}
	first := s.n - n*(k+1)
	for i := range n {
		v := s.stack[first+i]
		for r, x := range s.scalars {
			v += float32(x * s.stack[first+n+i*k+r])
		}
		s.stack[first+i] = v
	}
	s.n = first + n
}

// accent draws a letter and an accent, as old fonts do in endchar. The two are
// given by their codes in the standard encoding.
func (s *charstring) accent(dx, dy float32, base, mark int) {
	s.parts = true
	for i, code := range [2]int{base, mark} {
		sid := standardSID(code)
		for g := range min(s.c.glyphs, s.c.chars.n) {
			if g > 0 && s.c.sid(GID(g)) == sid {
				if s.used != nil {
					s.used.glyph(GID(g))
				}
				s.closePath()
				s.n, s.hints, s.x, s.y, s.width, s.done = 0, 0, 0, 0, false, false
				if i == 1 {
					s.x, s.y = dx, dy
				}
				s.run(s.c.chars.get(g), 0)
				break
			}
		}
	}
}

// standardSID returns the string number of a code of the standard encoding.
func standardSID(c int) int {
	switch {
	case c >= 32 && c <= 126:
		return c - 31
	case c >= 161 && c <= 175:
		return c - 65
	case c >= 177 && c <= 180:
		return c - 66
	case c >= 182 && c <= 189:
		return c - 67
	case c == 191:
		return 123
	case c >= 193 && c <= 200:
		return c - 69
	case c == 202, c == 203:
		return c - 70
	case c >= 205 && c <= 208:
		return c - 71
	case c == 225:
		return 138
	case c == 227:
		return 139
	case c >= 232 && c <= 235:
		return c - 92
	case c == 241:
		return 144
	case c == 245:
		return 145
	case c >= 248 && c <= 251:
		return c - 102
	}
	return 0
}

// escape runs the operators of two bytes. It reports whether the stack stays.
func (s *charstring) escape(op int) bool {
	v := s.stack[:s.n]
	switch op {
	case 34: // hflex
		if len(v) >= 7 {
			s.curve(v[0], 0, v[1], v[2], v[3], 0)
			s.curve(v[4], 0, v[5], -v[2], v[6], 0)
		}
		return false
	case 35: // flex
		if len(v) >= 12 {
			s.curve(v[0], v[1], v[2], v[3], v[4], v[5])
			s.curve(v[6], v[7], v[8], v[9], v[10], v[11])
		}
		return false
	case 36: // hflex1
		if len(v) >= 9 {
			s.curve(v[0], v[1], v[2], v[3], v[4], 0)
			s.curve(v[5], 0, v[6], v[7], v[8], -(v[1] + v[3] + v[7]))
		}
		return false
	case 37: // flex1
		if len(v) >= 11 {
			dx, dy := v[0]+v[2]+v[4]+v[6]+v[8], v[1]+v[3]+v[5]+v[7]+v[9]
			s.curve(v[0], v[1], v[2], v[3], v[4], v[5])
			if abs(dx) > abs(dy) {
				s.curve(v[6], v[7], v[8], v[9], v[10], -dy)
			} else {
				s.curve(v[6], v[7], v[8], v[9], -dx, v[10])
			}
		}
		return false
	}
	if s.c.two {
		return false
	}
	switch op { // arithmetic, which hardly any font uses
	case 9:
		s.push(abs(s.pop()))
	case 10:
		b, a := s.pop(), s.pop()
		s.push(a + b)
	case 11:
		b, a := s.pop(), s.pop()
		s.push(a - b)
	case 12:
		b, a := s.pop(), s.pop()
		if b != 0 {
			a /= b
		}
		s.push(a)
	case 14:
		s.push(-s.pop())
	case 18:
		s.pop()
	case 24:
		b, a := s.pop(), s.pop()
		s.push(a * b)
	case 26:
		s.push(float32(math.Sqrt(float64(max(s.pop(), 0)))))
	case 27:
		a := s.pop()
		s.push(a)
		s.push(a)
	case 28:
		b, a := s.pop(), s.pop()
		s.push(b)
		s.push(a)
	default:
		return false
	}
	return true
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
