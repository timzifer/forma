package font

import (
	"encoding/binary"
	"errors"
	"slices"

	"github.com/timzifer/forma/internal/be"
	"github.com/timzifer/forma/internal/sfnt"
)

var errSubset = errors.New("font: no subset of this kind of font")

// used notes what the programs of glyphs run.
type used struct {
	glyphs []bool
	global []bool
	local  map[*private][]bool
	todo   []GID
}

func (u *used) glyph(g GID) {
	if int(g) < len(u.glyphs) && !u.glyphs[g] {
		u.glyphs[g] = true
		u.todo = append(u.todo, g)
	}
}

func (u *used) subr(s *charstring, x *index, i int) {
	if x == &s.c.global {
		u.global[i] = true
		return
	}
	l := u.local[s.priv]
	if l == nil {
		l = make([]bool, x.n)
		u.local[s.priv] = l
	}
	l[i] = true
}

// SubsetCFF returns the CFF program of the font with the shapes of some glyphs
// only. All glyphs keep their numbers, names and codes; those that are not
// asked for are empty. The result is a program without tables, for ParseCFF, a
// PDF file or the table "CFF " of the same font. Subroutines that are not needed
// are left out.
//
// Only fonts with a table "CFF " and those of ParseCFF have such a program.
func (f *Font) SubsetCFF(glyphs []GID) ([]byte, error) {
	c := f.cff
	if c == nil || c.two {
		return nil, errSubset
	}
	u := &used{glyphs: make([]bool, c.chars.n), global: make([]bool, c.global.n), local: map[*private][]bool{}}
	var o Outline
	u.glyph(0)
	for _, g := range glyphs {
		u.glyph(g)
	}
	o.cff = &charstring{used: u}
	for len(u.todo) > 0 {
		g := u.todo[len(u.todo)-1]
		u.todo = u.todo[:len(u.todo)-1]
		o.Reset()
		c.outline(f, &o, g)
	}

	d := c.data
	_, afterName := readIndex(d, d.U8(2), false)
	_, afterTop := readIndex(d, afterName, false)
	_, afterStrings := readIndex(d, afterTop, false)
	if d.U8(2) > afterName || afterName > afterTop || afterTop > afterStrings || afterStrings > len(d) {
		return nil, errDamaged
	}
	names, strings := d[d.U8(2):afterName], d[afterTop:afterStrings]

	charset, encoding, sel := 0, 0, 0
	dict(c.top, func(op int, v []float64) {
		if len(v) == 0 {
			return
		}
		switch op {
		case 15:
			charset = int(v[0])
		case 16:
			encoding = int(v[0])
		case 12<<8 | 37:
			sel = int(v[0])
		}
	})
	var parts [3]be.Data
	if charset > 2 {
		parts[0] = d.Slice(charset, c.charsetSize())
	}
	if encoding > 1 {
		parts[1] = d.Slice(encoding, encodingSize(d.From(encoding)))
	}
	if sel > 0 && c.cid {
		parts[2] = d.Slice(sel, c.selectSize())
	}
	if charset > 2 && parts[0] == nil || encoding > 1 && parts[1] == nil || sel > 0 && c.cid && parts[2] == nil {
		return nil, errDamaged
	}

	// Two rounds: the offsets have all the same length, so the first one finds
	// where everything is, and the second one writes it.
	var at struct {
		charset, encoding, sel, chars, fds int
		private                            []int
		sizes                              []int
	}
	at.private, at.sizes = make([]int, len(c.private)), make([]int, len(c.private))
	var out []byte
	for range 2 {
		out = append(out[:0], 1, 0, 4, 4)
		out = append(out, names...)
		var top []byte
		rawDict(c.top, func(op int, v []float64, raw be.Data) {
			switch op {
			case 15:
				if charset > 2 {
					raw = offset(at.charset)
				}
			case 16:
				if encoding > 1 {
					raw = offset(at.encoding)
				}
			case 17:
				raw = offset(at.chars)
			case 18:
				raw = append(offset(at.sizes[0]), offset(at.private[0])...)
			case 12<<8 | 36:
				raw = offset(at.fds)
			case 12<<8 | 37:
				raw = offset(at.sel)
			}
			top = operator(append(top, raw...), op)
		})
		out = appendIndex(out, 1, func(int) []byte { return top })
		out = append(out, strings...)
		out = appendIndex(out, c.global.n, func(i int) []byte { return kept(&c.global, u.global, i, 11) })
		at.charset = len(out)
		out = append(out, parts[0]...)
		at.encoding = len(out)
		out = append(out, parts[1]...)
		at.sel = len(out)
		out = append(out, parts[2]...)
		at.chars = len(out)
		out = appendIndex(out, c.chars.n, func(i int) []byte { return kept(&c.chars, u.glyphs, i, 14) })
		if c.fdArray.n > 0 {
			at.fds = len(out)
			out = appendIndex(out, len(c.private), func(i int) []byte {
				var fd []byte
				rawDict(c.fdArray.get(i), func(op int, v []float64, raw be.Data) {
					if op == 18 {
						raw = append(offset(at.sizes[i]), offset(at.private[i])...)
					}
					fd = operator(append(fd, raw...), op)
				})
				return fd
			})
		}
		for i := range c.private {
			p := &c.private[i]
			at.private[i] = len(out)
			// The subroutines follow at once.
			var body []byte
			size := 0
			rawDict(p.dict, func(op int, v []float64, raw be.Data) {
				if op != 19 {
					body = operator(append(body, raw...), op)
				}
			})
			if size = len(body); p.subrs.n > 0 {
				size += 6
				body = operator(append(body, offset(size)...), 19)
			}
			at.sizes[i] = size
			out = append(out, body...)
			if p.subrs.n > 0 {
				used := u.local[p]
				out = appendIndex(out, p.subrs.n, func(i int) []byte {
					if used == nil {
						return ret
					}
					return kept(&p.subrs, used, i, 11)
				})
			}
		}
	}
	return out, nil
}

var ret = []byte{11}

// kept returns an entry of an index, or for one that is not needed the operator
// that ends it.
func kept(x *index, keep []bool, i int, end byte) []byte {
	if keep[i] {
		return x.get(i)
	}
	if end == 11 {
		return ret
	}
	return []byte{end}
}

func offset(v int) []byte { return []byte{29, byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)} }

func operator(b []byte, op int) []byte {
	if op > 0xff {
		b = append(b, byte(op>>8))
	}
	return append(b, byte(op))
}

func appendIndex(out []byte, n int, get func(int) []byte) []byte {
	out = binary.BigEndian.AppendUint16(out, uint16(n))
	if n == 0 {
		return out
	}
	total := 1
	for i := range n {
		total += len(get(i))
	}
	size := 1
	for total>>(8*size) != 0 {
		size++
	}
	out = append(out, byte(size))
	put := func(v int) {
		for k := size - 1; k >= 0; k-- {
			out = append(out, byte(v>>(8*k)))
		}
	}
	at := 1
	put(at)
	for i := range n {
		at += len(get(i))
		put(at)
	}
	for i := range n {
		out = append(out, get(i)...)
	}
	return out
}

func (c *cffFont) charsetSize() int {
	d := c.charset
	n := c.chars.n - 1
	if d.U8(0) == 0 {
		return 1 + 2*n
	}
	size, at := 2+d.U8(0), 1
	for n > 0 && at+size <= len(d) {
		left := d.U8(at + 2)
		if size == 4 {
			left = d.U16(at + 2)
		}
		n -= left + 1
		at += size
	}
	return at
}

func encodingSize(d be.Data) int {
	at := 2 + d.U8(1)
	if d.U8(0)&0x7f == 1 {
		at += d.U8(1)
	}
	if d.U8(0)&0x80 != 0 {
		at += 1 + 3*d.U8(at)
	}
	return at
}

func (c *cffFont) selectSize() int {
	d := c.fds
	if d.U8(0) == 0 {
		return 1 + c.chars.n
	}
	return 5 + 3*d.U16(1)
}

// SubsetTrueType returns a font with TrueType outlines that has some glyphs only:
// those asked for, their parts and glyph 0. They are numbered anew, in the old
// order; to tells the new numbers. The font has the tables that an
// embedded font in a PDF file needs, and no characters.
//
// A variable font gives a font that is not variable, at the position of f.
func (f *Font) SubsetTrueType(glyphs []GID) (data []byte, to map[GID]GID, err error) {
	if len(f.glyf) == 0 {
		return nil, nil, errSubset
	}
	varied := f.coords != nil && f.gvar.data != nil
	keep := map[GID]bool{}
	todo := append([]GID{0}, glyphs...)
	for len(todo) > 0 {
		g := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if keep[g] || int(g) >= f.glyphs {
			continue
		}
		keep[g] = true
		if !varied { // else the parts are put together
			f.parts(g, func(_ int, p GID) { todo = append(todo, p) })
		}
	}
	order := make([]GID, 0, len(keep))
	for g := range keep {
		order = append(order, g)
	}
	slices.Sort(order)
	to = make(map[GID]GID, len(order))
	for i, g := range order {
		to[g] = GID(i)
	}

	var glyf, hmtx []byte
	loca := make([]int, 0, len(order)+1)
	var o Outline
	points, contours := 0, 0
	u16 := binary.BigEndian.AppendUint16
	for _, g := range order {
		loca = append(loca, len(glyf))
		left := bearing(f.hmtx, f.hlong, g)
		if varied {
			f.glyphPoints(&o, g)
			points, contours = max(points, len(o.points)), max(contours, len(o.ends))
			at := len(glyf)
			if glyf = o.appendGlyph(glyf); len(glyf) > at {
				left = be.Data(glyf).I16(at + 2)
			}
		} else {
			at := len(glyf)
			glyf = append(glyf, f.glyph(g)...)
			f.parts(g, func(i int, p GID) { binary.BigEndian.PutUint16(glyf[at+i:], uint16(to[p])) })
		}
		glyf = append(glyf, 0, 0, 0)[:(len(glyf)+3)&^3]
		hmtx = u16(u16(hmtx, uint16(f.Advance(g))), uint16(left))
	}
	loca = append(loca, len(glyf))
	short := len(glyf) <= 2*0xffff
	var locaT []byte
	for _, v := range loca {
		if short {
			locaT = u16(locaT, uint16(v/2))
		} else {
			locaT = binary.BigEndian.AppendUint32(locaT, uint32(v))
		}
	}

	head := slices.Clone(f.Table("head"))
	binary.BigEndian.PutUint16(head[50:], 1)
	if short {
		head[51] = 0
	}
	hhea := make([]byte, 36)
	copy(hhea, f.Table("hhea"))
	maxp := make([]byte, 32)
	copy(maxp, f.Table("maxp"))
	binary.BigEndian.PutUint16(hhea[34:], uint16(len(order)))
	binary.BigEndian.PutUint16(maxp[4:], uint16(len(order)))
	tables := []sfnt.Table{{Tag: "head", Data: head}, {Tag: "hhea", Data: hhea}, {Tag: "maxp", Data: maxp}, {Tag: "hmtx", Data: hmtx}, {Tag: "loca", Data: locaT}, {Tag: "glyf", Data: glyf}}
	if varied { // the instructions are left out
		clear(maxp[6:])
		binary.BigEndian.PutUint16(maxp[6:], uint16(points))
		binary.BigEndian.PutUint16(maxp[8:], uint16(contours))
		binary.BigEndian.PutUint16(maxp[14:], 1)
	} else {
		for _, t := range []string{"cvt ", "fpgm", "prep"} {
			if d := f.Table(t); d != nil {
				tables = append(tables, sfnt.Table{Tag: t, Data: d})
			}
		}
	}
	return sfnt.Build(0x00010000, tables), to, nil
}

// parts calls do with the parts of a composite glyph and where in its data their
// numbers are.
func (f *Font) parts(g GID, do func(at int, p GID)) {
	d := f.glyph(g)
	if len(d) < 10 || d.I16(0) >= 0 {
		return
	}
	at := 10
	for n := 0; n < maxParts && at+4 <= len(d); n++ {
		p, next, more := readPart(d, at)
		do(at+2, p.g)
		if at = next; !more {
			return
		}
	}
}

// appendGlyph writes the points as a glyph without instructions.
func (o *Outline) appendGlyph(out []byte) []byte {
	if len(o.points) == 0 || len(o.ends) == 0 {
		return out
	}
	x := make([]int, len(o.points))
	y := make([]int, len(o.points))
	for i, p := range o.points {
		x[i], y[i] = round(p.x), round(p.y)
	}
	u16 := func(v int) { out = binary.BigEndian.AppendUint16(out, uint16(v)) }
	u16(len(o.ends))
	u16(slices.Min(x))
	u16(slices.Min(y))
	u16(slices.Max(x))
	u16(slices.Max(y))
	for _, e := range o.ends {
		u16(int(e))
	}
	u16(0)
	flags := make([]byte, len(x))
	var coords []byte
	for k, v := range [2][]int{x, y} {
		last := 0
		for i, c := range v {
			d := c - last
			last = c
			switch short, same := byte(2<<k), byte(16<<k); {
			case d == 0:
				flags[i] |= same
			case d > 0 && d < 256:
				flags[i] |= short | same
				coords = append(coords, byte(d))
			case d < 0 && d > -256:
				flags[i] |= short
				coords = append(coords, byte(-d))
			default:
				coords = binary.BigEndian.AppendUint16(coords, uint16(d))
			}
		}
	}
	for i, p := range o.points {
		if p.on {
			flags[i] |= 1
		}
	}
	for i := 0; i < len(flags); {
		n := 1
		for n < 256 && i+n < len(flags) && flags[i+n] == flags[i] {
			n++
		}
		if n > 1 {
			out = append(out, flags[i]|8, byte(n-1))
		} else {
			out = append(out, flags[i])
		}
		i += n
	}
	return append(out, coords...)
}
