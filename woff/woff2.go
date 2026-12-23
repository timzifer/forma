package woff

import (
	"encoding/binary"
	"slices"

	"github.com/timzifer/forma/internal/be"
	"github.com/timzifer/forma/internal/brotli"
)

const knownTags = "cmapheadhheahmtxmaxpnameOS/2postcvt fpgmglyflocaprepCFF VORGEBDTEBLCgasphdmxkernLTSHPCLTVDMXvheavmtx" +
	"BASEGDEFGPOSGSUBEBSCJSTFMATHCBDTCBLCCOLRCPALSVG sbixacntavarbdatblocbslncvarfdscfeatfmtxfvargvarhstyjustlcarmortmorx" +
	"opbdproptrakZapfSilfGlatGlocFeatSill"

const (
	glyfTag = 'g'<<24 | 'l'<<16 | 'y'<<8 | 'f'
	locaTag = 'l'<<24 | 'o'<<16 | 'c'<<8 | 'a'
	hmtxTag = 'h'<<24 | 'm'<<16 | 't'<<8 | 'x'
	hheaTag = 'h'<<24 | 'h'<<16 | 'e'<<8 | 'a'
	maxpTag = 'm'<<24 | 'a'<<16 | 'x'<<8 | 'p'
)

// stream reads numbers. Behind the end it gives zeros and sets bad.
type stream struct {
	b   []byte
	bad bool
}

func (s *stream) take(n int) []byte {
	if n < 0 || n > len(s.b) {
		s.bad = true
		s.b = nil
		return nil
	}
	out := s.b[:n:n]
	s.b = s.b[n:]
	return out
}

func (s *stream) u8() int {
	if len(s.b) == 0 {
		s.bad = true
		return 0
	}
	v := s.b[0]
	s.b = s.b[1:]
	return int(v)
}

func (s *stream) u16() int    { return s.u8()<<8 | s.u8() }
func (s *stream) u32() uint32 { return uint32(s.u16())<<16 | uint32(s.u16()) }

// short reads a number of the type 255UInt16.
func (s *stream) short() int {
	switch v := s.u8(); v {
	case 253:
		return s.u16()
	case 254:
		return 506 + s.u8()
	case 255:
		return 253 + s.u8()
	default:
		return v
	}
}

// long reads a number of the type UIntBase128.
func (s *stream) long() uint32 {
	var v uint32
	for i := range 5 {
		b := s.u8()
		if i == 0 && b == 0x80 || v>>25 != 0 {
			break
		}
		v = v<<7 | uint32(b&0x7f)
		if b&0x80 == 0 {
			return v
		}
	}
	s.bad = true
	return 0
}

// entry is a table as the file describes it.
type entry struct {
	tag         uint32
	size        int // of what is packed
	transformed bool
}

func decode2(data []byte) ([]byte, error) {
	if len(data) < 48 {
		return nil, errDamaged
	}
	d := be.Data(data)
	flavor, n, packed := d.U32(4), d.U16(12), d.U32(20)
	s := &stream{b: data[48:]}
	var entries []entry
	total := 0
	for range n {
		flags := s.u8()
		var e entry
		if k := flags & 63; k == 63 {
			e.tag = s.u32()
		} else {
			e.tag = be.Data(knownTags).U32(4 * k)
		}
		size := s.long()
		version := flags >> 6
		if e.tag == glyfTag || e.tag == locaTag {
			e.transformed = version == 0
			if version != 0 && version != 3 {
				return nil, errDamaged
			}
		} else if e.transformed = version != 0; e.transformed && (e.tag != hmtxTag || version != 1) {
			return nil, errDamaged
		}
		if e.transformed {
			if size = s.long(); e.tag == locaTag && size != 0 {
				return nil, errDamaged
			}
		}
		if s.bad {
			return nil, errDamaged
		}
		if int64(size) > int64(MaxSize-total) {
			return nil, errLarge
		}
		e.size = int(size)
		total += e.size
		entries = append(entries, e)
	}
	faces := []face{{flavor: flavor}}
	collection := be.Data(data).Tag(4) == "ttcf"
	if collection {
		s.u32() // the version
		faces = make([]face, 0, 8)
		for range s.short() {
			var f face
			count := s.short()
			f.flavor = s.u32()
			for range count {
				k := s.short()
				if s.bad || k >= len(entries) {
					return nil, errDamaged
				}
				f.tables = append(f.tables, k)
			}
			faces = append(faces, f)
			if s.bad {
				return nil, errDamaged
			}
		}
	} else {
		for i := range entries {
			faces[0].tables = append(faces[0].tables, i)
		}
	}
	if n == 0 || len(faces) == 0 || s.bad || uint64(packed) > uint64(len(s.b)) {
		return nil, errDamaged
	}
	raw, err := brotli.Decode(s.b[:packed], total)
	if err != nil {
		return nil, err
	}
	if len(raw) != total {
		return nil, errDamaged
	}

	tables := make([]table, len(entries))
	for i, e := range entries {
		tables[i] = table{tag: e.tag, data: raw[:e.size:e.size]}
		raw = raw[e.size:]
	}
	// Undo the transformations, which need several tables of a font.
	left := MaxSize - total
	done := make([]bool, len(entries))
	sides := map[int][]int16{} // the left edges of the glyphs of a table
	for _, f := range faces {
		find := func(tag uint32) int {
			return slices.IndexFunc(f.tables, func(k int) bool { return tables[k].tag == tag })
		}
		glyf, loca, hmtx, hhea := find(glyfTag), find(locaTag), find(hmtxTag), find(hheaTag)
		if (glyf < 0) != (loca < 0) {
			return nil, errDamaged
		}
		var edges []int16
		if glyf >= 0 {
			g, l := f.tables[glyf], f.tables[loca]
			if entries[g].transformed != entries[l].transformed || done[g] != done[l] && entries[g].transformed {
				return nil, errDamaged
			}
			if entries[g].transformed && !done[g] {
				var ok bool
				if tables[g].data, tables[l].data, sides[g], ok = glyphs(tables[g].data, left); !ok {
					return nil, errDamaged
				}
				left -= len(tables[g].data) + len(tables[l].data)
				done[g], done[l] = true, true
			}
			edges = sides[g]
		}
		if hmtx >= 0 {
			if h := f.tables[hmtx]; entries[h].transformed && !done[h] {
				if head, maxp := find(headTag), find(maxpTag); edges == nil && glyf >= 0 && head >= 0 && maxp >= 0 {
					edges = leftEdges(tables[f.tables[glyf]].data, tables[f.tables[loca]].data,
						be.Data(tables[f.tables[maxp]].data).U16(4), be.Data(tables[f.tables[head]].data).U16(50) != 0)
				}
				if hhea < 0 || edges == nil {
					return nil, errDamaged
				}
				b, ok := metrics(tables[h].data, be.Data(tables[f.tables[hhea]].data).U16(34), edges)
				if left -= len(b); !ok || left < 0 {
					return nil, errDamaged
				}
				tables[h].data, done[h] = b, true
			}
		}
	}
	for i := range entries {
		if entries[i].transformed && !done[i] {
			return nil, errDamaged
		}
	}
	return build(tables, faces, collection)
}

// leftEdges reads the left edges of n glyphs from the tables glyf and loca, or
// returns nil if loca is too short.
func leftEdges(glyf, loca be.Data, n int, long bool) []int16 {
	size := 2
	if long {
		size = 4
	}
	if len(loca) < size*(n+1) {
		return nil
	}
	at := func(g int) int {
		if long {
			return int(loca.U32(4 * g))
		}
		return 2 * loca.U16(2*g)
	}
	left := make([]int16, n)
	for g := range left {
		if from, to := at(g), at(g+1); from+10 <= to && to <= len(glyf) {
			left[g] = int16(glyf.U16(from + 2))
		}
	}
	return left
}

// metrics makes the table hmtx, in which the left edges of the glyphs can be
// missing.
func metrics(data []byte, full int, left []int16) ([]byte, bool) {
	s := &stream{b: data}
	flags := s.u8()
	n := len(left)
	if flags&^3 != 0 || flags == 0 || full < 1 || full > n {
		return nil, false
	}
	advances := s.take(2 * full)
	var first, rest []byte
	if flags&1 == 0 {
		first = s.take(2 * full)
	}
	if flags&2 == 0 {
		rest = s.take(2 * (n - full))
	}
	if s.bad {
		return nil, false
	}
	out := make([]byte, 0, 2*n+2*full)
	for i := range n {
		if i < full {
			out = append(out, advances[2*i:2*i+2]...)
		}
		switch {
		case i < full && first != nil:
			out = append(out, first[2*i:2*i+2]...)
		case i >= full && rest != nil:
			out = append(out, rest[2*(i-full):][:2]...)
		default:
			out = binary.BigEndian.AppendUint16(out, uint16(left[i]))
		}
	}
	return out, true
}

type point struct {
	x, y int
	on   bool
}

// glyphs makes the tables glyf and loca, up to limit bytes, and returns the left
// edge of each glyph.
func glyphs(data []byte, limit int) (glyf, loca []byte, left []int16, ok bool) {
	head := &stream{b: data}
	head.u16()
	options, n, format := head.u16(), head.u16(), head.u16()
	var sizes [7]uint32
	for i := range sizes {
		sizes[i] = head.u32()
	}
	var part [7]stream
	for i, size := range sizes {
		if uint64(size) > uint64(len(head.b)) {
			return nil, nil, nil, false
		}
		part[i].b = head.take(int(size))
	}
	contours, counts, flags, coords, composite, boxes, code := &part[0], &part[1], &part[2], &part[3], &part[4], &part[5], &part[6]
	boxed := boxes.take((n + 31) / 32 * 4)
	var overlap []byte
	if options&1 != 0 {
		overlap = head.take((n + 7) / 8)
	}
	if head.bad || boxes.bad || format > 1 {
		return nil, nil, nil, false
	}
	bit := func(b []byte, i int) bool { return b != nil && b[i>>3]&(0x80>>(i&7)) != 0 }
	u16 := func(v int) { glyf = binary.BigEndian.AppendUint16(glyf, uint16(v)) }
	var points []point
	var ends []int
	left = make([]int16, n)
	for i := range n {
		if format == 0 {
			loca = binary.BigEndian.AppendUint16(loca, uint16(len(glyf)/2))
		} else {
			loca = binary.BigEndian.AppendUint32(loca, uint32(len(glyf)))
		}
		if len(glyf)+4*n+4 > limit || format == 0 && len(glyf) > 2*0xffff {
			return nil, nil, nil, false
		}
		nc, box := contours.u16(), bit(boxed, i)
		if contours.bad || nc == 0 && box {
			return nil, nil, nil, false
		}
		if nc == 0 {
			continue
		}
		u16(nc)
		at := len(glyf)
		if box {
			glyf = append(glyf, boxes.take(8)...)
		}
		if nc == 0xffff {
			if !box {
				return nil, nil, nil, false
			}
			instructions := false
			for more := true; more && !composite.bad; {
				f := be.Data(composite.b).U16(0)
				size := 4 + 2
				if f&0x0001 != 0 { // the arguments are words
					size += 2
				}
				switch {
				case f&0x0008 != 0:
					size += 2
				case f&0x0040 != 0:
					size += 4
				case f&0x0080 != 0:
					size += 8
				}
				glyf = append(glyf, composite.take(size)...)
				more, instructions = f&0x0020 != 0, instructions || f&0x0100 != 0
			}
			if instructions {
				size := coords.short()
				u16(size)
				glyf = append(glyf, code.take(size)...)
			}
		} else {
			ends, points = ends[:0], points[:0]
			total := 0
			for range nc {
				if total += counts.short(); total > 0xffff || counts.bad {
					return nil, nil, nil, false
				}
				ends = append(ends, total-1)
			}
			x, y := 0, 0
			x0, y0, x1, y1 := 0, 0, 0, 0
			for k, f := range flags.take(total) {
				dx, dy := coords.triplet(int(f & 0x7f))
				x, y = x+dx, y+dy
				if k == 0 {
					x0, y0, x1, y1 = x, y, x, y
				}
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				points = append(points, point{dx, dy, f&0x80 == 0})
			}
			if !box {
				for _, v := range [4]int{x0, y0, x1, y1} {
					u16(v)
				}
			}
			for _, e := range ends {
				u16(e)
			}
			size := coords.short()
			u16(size)
			glyf = append(glyf, code.take(size)...)
			glyf = outline(glyf, points, bit(overlap, i))
		}
		if flags.bad || coords.bad || composite.bad || boxes.bad || code.bad {
			return nil, nil, nil, false
		}
		left[i] = int16(binary.BigEndian.Uint16(glyf[at:]))
		glyf = append(glyf, 0, 0, 0)[:pad(len(glyf))]
	}
	if format == 0 {
		if len(glyf) > 2*0xffff {
			return nil, nil, nil, false
		}
		loca = binary.BigEndian.AppendUint16(loca, uint16(len(glyf)/2))
	} else {
		loca = binary.BigEndian.AppendUint32(loca, uint32(len(glyf)))
	}
	return glyf, loca, left, len(glyf)+len(loca) <= limit
}

// triplet reads how far a point is from the one before.
func (s *stream) triplet(f int) (dx, dy int) {
	sign := func(f, v int) int {
		if f&1 != 0 {
			return v
		}
		return -v
	}
	switch {
	case f < 10:
		return 0, sign(f, f&14<<7+s.u8())
	case f < 20:
		return sign(f, (f-10)&14<<7+s.u8()), 0
	case f < 84:
		a, b := f-20, s.u8()
		return sign(f, 1+a&0x30+b>>4), sign(f>>1, 1+a&0x0c<<2+b&15)
	case f < 120:
		a := f - 84
		b, c := s.u8(), s.u8()
		return sign(f, 1+a/12<<8+b), sign(f>>1, 1+a%12>>2<<8+c)
	case f < 124:
		a, b, c := s.u8(), s.u8(), s.u8()
		return sign(f, a<<4+b>>4), sign(f>>1, b&15<<8+c)
	}
	a, b := s.u16(), s.u16()
	return sign(f, a), sign(f>>1, b)
}

// outline writes the flags and the coordinates of a glyph as short as they get.
func outline(out []byte, points []point, overlap bool) []byte {
	last, repeat := -1, 0
	for i, p := range points {
		f := 0
		if p.on {
			f = 1
		}
		if i == 0 && overlap {
			f |= 0x40
		}
		f |= kind(p.x, 0x02, 0x10) | kind(p.y, 0x04, 0x20)
		if f == last && repeat < 255 {
			if repeat++; repeat == 1 {
				out[len(out)-1] |= 0x08
				out = append(out, 1)
			} else {
				out[len(out)-1] = byte(repeat)
			}
			continue
		}
		out = append(out, byte(f))
		last, repeat = f, 0
	}
	for _, p := range points {
		out = delta(out, p.x)
	}
	for _, p := range points {
		out = delta(out, p.y)
	}
	return out
}

func kind(v, short, same int) int {
	switch {
	case v == 0:
		return same
	case v > -256 && v < 0:
		return short
	case v > 0 && v < 256:
		return short | same
	}
	return 0
}

func delta(out []byte, v int) []byte {
	switch {
	case v == 0:
		return out
	case v > -256 && v < 0:
		return append(out, byte(-v))
	case v > 0 && v < 256:
		return append(out, byte(v))
	}
	return binary.BigEndian.AppendUint16(out, uint16(v))
}
