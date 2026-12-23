package font

import (
	"math"
	"slices"

	"github.com/timzifer/forma/internal/be"
)

// An Axis is something a variable font can vary, such as its weight.
type Axis struct {
	Tag               string
	Name              string
	Min, Default, Max float32
	Hidden            bool

	avar be.Data
}

// A Variation is a value for an axis.
type Variation struct {
	Tag   string
	Value float32
}

// A NamedInstance is a position of the axes that the font gives a name.
type NamedInstance struct {
	Name     string
	Position []Variation
}

const (
	maxAxes    = 64
	maxRegions = 4096
)

func (p *program) readAxes() {
	t := p.Table("fvar")
	if t == nil {
		return
	}
	at, n, size := t.U16(4), t.U16(8), t.U16(10)
	if n == 0 || n > maxAxes || size < 20 || at+n*size > len(t) {
		return
	}
	f := Font{program: p}
	for i := range n {
		a := t[at+i*size:]
		p.axes = append(p.axes, Axis{
			Tag: a.Tag(0), Name: f.Name(a.U16(18)), Hidden: a.U16(16)&1 != 0,
			Min: fixed(a.I32(4)), Default: fixed(a.I32(8)), Max: fixed(a.I32(12)),
		})
		x := &p.axes[i]
		x.Min, x.Max = min(x.Min, x.Default), max(x.Max, x.Default)
	}
	at += n * size
	count, isize := t.U16(12), t.U16(14)
	for i := range count {
		r := t.Slice(at+i*isize, isize)
		if r == nil || isize < 4+4*n {
			break
		}
		in := NamedInstance{Name: f.Name(r.U16(0))}
		for j, a := range p.axes {
			in.Position = append(in.Position, Variation{a.Tag, fixed(r.I32(4 + 4*j))})
		}
		p.named = append(p.named, in)
	}
	if a := p.Table("avar"); a.U16(0) == 1 && a.U16(6) == n {
		at := 8
		for i := range p.axes {
			size := 2 + 4*a.U16(at)
			p.axes[i].avar = a.Slice(at, size)
			at += size
		}
	}
}

func fixed(v int) float32 { return float32(v) / 65536 }

// Axes returns the axes of a variable font, none for others. They must not be
// changed.
func (f *Font) Axes() []Axis { return f.axes }

// Instances returns the positions of the axes that have names. They must not be
// changed.
func (f *Font) Instances() []NamedInstance { return f.named }

func (f *Font) position(tag string) (float32, bool) {
	for i, a := range f.axes {
		if a.Tag == tag {
			if f.user != nil {
				return f.user[i], true
			}
			return a.Default, true
		}
	}
	return 0, false
}

// Instance returns the font at another position of its axes. Axes that vars does
// not name stay at their defaults. It shares everything it can with f.
func (f *Font) Instance(vars ...Variation) *Font {
	n := len(f.axes)
	if n == 0 {
		return f
	}
	out := &Font{program: f.program, id: ids.Add(1), user: make([]float32, n)}
	coords, any := make([]int16, n), false
	for i, a := range f.axes {
		v := a.Default
		for _, x := range vars {
			if x.Tag == a.Tag && x.Value == x.Value {
				v = min(max(x.Value, a.Min), a.Max)
			}
		}
		out.user[i] = v
		coords[i] = a.normalize(v)
		any = any || coords[i] != 0
	}
	if any {
		out.coords = coords
		out.adv = f.hvar.store.scalars(coords)
		out.vadv = f.vvar.store.scalars(coords)
		out.mvar = f.mvarS.scalars(coords)
		out.gvars = f.gvar.scalars(coords)
		out.colr = f.color.store.scalars(coords)
		if f.cff != nil {
			out.cff2 = f.cff.store.scalars(coords)
		}
	}
	out.readMetrics()
	return out
}

// Coords returns the normalized position of the axes in 2.14 fixed point, nil
// at the default position. It must not be changed.
func (f *Font) Coords() []int16 { return f.coords }

func (a *Axis) normalize(v float32) int16 {
	var x float64
	switch {
	case v < a.Default:
		x = float64(v-a.Default) / float64(a.Default-a.Min)
	case v > a.Default:
		x = float64(v-a.Default) / float64(a.Max-a.Default)
	}
	x *= 1 << 14
	n := a.avar.U16(0)
	if n > 0 {
		x = segment(a.avar, n, x)
	}
	return int16(min(max(math.Round(x), -1<<14), 1<<14))
}

func segment(m be.Data, n int, x float64) float64 {
	at := func(i int) (from, to float64) { return float64(m.I16(2 + 4*i)), float64(m.I16(4 + 4*i)) }
	f0, t0 := at(0)
	if x <= f0 {
		return x - f0 + t0
	}
	for i := 1; i < n; i++ {
		f1, t1 := at(i)
		if x == f1 {
			return t1
		}
		if x < f1 {
			if f1 == f0 {
				return t0
			}
			return t0 + float64((t1-t0)*(x-f0)/(f1-f0))
		}
		f0, t0 = f1, t1
	}
	return x - f0 + t0
}

// store is an item variation store: numbers that change with the position.
type store struct {
	data    be.Data
	regions int
	axes    int
}

func readStore(d be.Data) store {
	if d.U16(0) != 1 {
		return store{}
	}
	r := d.At32(2)
	return store{d, min(r.Count(2, 4, max(6*r.U16(0), 1)), maxRegions), min(r.U16(0), maxAxes)}
}

// scalars returns how much each region counts at a position.
func (s *store) scalars(coords []int16) []float32 {
	if s.data == nil {
		return nil
	}
	r := s.data.At32(2)
	out := make([]float32, s.regions)
	for i := range out {
		out[i] = 1
		for a := range s.axes {
			at := 4 + (i*s.axes+a)*6
			c := 0
			if a < len(coords) {
				c = int(coords[a])
			}
			out[i] = float32(out[i] * tent(r.I16(at), r.I16(at+2), r.I16(at+4), c))
		}
	}
	return out
}

func tent(start, peak, end, c int) float32 {
	if peak == 0 || c == peak || start > peak || peak > end || start < 0 && end > 0 {
		return 1
	}
	if c <= start || end <= c {
		return 0
	}
	if c < peak {
		return float32(c-start) / float32(peak-start)
	}
	return float32(end-c) / float32(end-peak)
}

func (s *store) delta(outer, inner int, scalars []float32) float32 {
	if len(scalars) == 0 || outer >= s.data.U16(6) {
		return 0
	}
	d := s.data.At32(8 + 4*outer)
	n, words, count := d.U16(0), d.U16(2), d.U16(4)
	if inner >= n {
		return 0
	}
	long := words&0x8000 != 0
	words = min(words&0x7FFF, count)
	size := words + count
	if long {
		size *= 2
	}
	row := d.Slice(6+2*count+inner*size, size)
	if row == nil {
		return 0
	}
	sum, at := float32(0), 0
	for i := range count {
		v := 0
		switch {
		case i < words && long:
			v = row.I32(at)
			at += 4
		case i < words || long:
			v = row.I16(at)
			at += 2
		default:
			v = int(int8(row[at]))
			at++
		}
		if r := d.U16(6 + 2*i); v != 0 && r < len(scalars) {
			sum += float32(scalars[r] * float32(v))
		}
	}
	return sum
}

// deltaMap finds the row of a store for each glyph.
type deltaMap struct {
	store store
	index be.Data
	ok    bool
}

// init reads HVAR or VVAR, whose store is at offset at.
func (m *deltaMap) init(t be.Data, at int) {
	if t.U16(0) != 1 {
		return
	}
	m.store = readStore(t.At32(at))
	m.index = t.At32(at + 4)
	m.ok = m.store.data != nil
}

func (m *deltaMap) delta(g int, scalars []float32) float32 {
	outer, inner := MapDelta(m.index, g)
	return m.store.delta(outer, inner, scalars)
}

// MapDelta looks up an item in a DeltaSetIndexMap.
func MapDelta(t []byte, i int) (outer, inner int) {
	d := be.Data(t)
	if d == nil {
		return i >> 16, i & 0xFFFF
	}
	n, at := d.U16(2), 4
	if d.U8(0) == 1 {
		n, at = int(d.U32(2)), 6
	}
	if n == 0 {
		return 0, 0
	}
	format := d.U8(1)
	i = min(i, n-1)
	size, v := format>>4&3+1, 0
	for k := range size {
		v = v<<8 | d.U8(at+i*size+k)
	}
	bits := format&15 + 1
	return v >> bits, v & (1<<bits - 1)
}

// A VarStore holds numbers that change with the position of a variable font.
type VarStore struct {
	s       store
	scalars []float32
}

// VarStore reads the item variation store in a table for this font. It gives
// zeros if the font is at its default position.
func (f *Font) VarStore(data []byte) VarStore {
	if f.coords == nil {
		return VarStore{}
	}
	s := readStore(data)
	return VarStore{s, s.scalars(f.coords)}
}

// Delta returns an item of the store.
func (s *VarStore) Delta(outer, inner int) float32 { return s.s.delta(outer, inner, s.scalars) }

// gvar holds how the points of glyf move.
type gvar struct {
	data   be.Data
	axes   int
	shared be.Data
	count  int
	glyphs int
}

func (v *gvar) init(t be.Data, axes, glyphs int) {
	if t.U16(0) != 1 || t.U16(4) != axes {
		return
	}
	v.data, v.axes, v.count, v.glyphs = t, axes, t.U16(6), min(t.U16(12), glyphs)
	v.shared = t.At32(8)
	v.count = min(v.count, len(v.shared)/(2*axes))
}

// scalars returns how much the shared tuples count without an intermediate
// region.
func (v *gvar) scalars(coords []int16) []float32 {
	if v.data == nil {
		return nil
	}
	out := make([]float32, v.count)
	for i := range out {
		out[i] = v.scalar(v.shared[2*v.axes*i:], nil, nil, coords)
	}
	return out
}

func (v *gvar) scalar(peaks, starts, ends be.Data, coords []int16) float32 {
	s := float32(1)
	for a, c := range coords {
		peak := peaks.I16(2 * a)
		if peak == 0 || int(c) == peak {
			continue
		}
		if starts != nil {
			s = float32(s * tent(starts.I16(2*a), peak, ends.I16(2*a), int(c)))
		} else if c == 0 || int(c) < min(0, peak) || int(c) > max(0, peak) {
			return 0
		} else {
			s = float32(s * float32(c) / float32(peak))
		}
		if s == 0 {
			return 0
		}
	}
	return s
}

// variation returns the data of a glyph.
func (v *gvar) variation(g GID) be.Data {
	if int(g) >= v.glyphs {
		return nil
	}
	var a, b int
	if v.data.U16(14)&1 != 0 {
		a, b = int(v.data.U32(20+4*int(g))), int(v.data.U32(24+4*int(g)))
	} else {
		a, b = 2*v.data.U16(20+2*int(g)), 2*v.data.U16(22+2*int(g))
	}
	base := int(v.data.U32(16))
	return v.data.Slice(base+a, b-a)
}

// vary moves points, the last four of which are the phantom points. ends holds
// the last point of each contour, for the points that have no delta of their
// own; it is empty for the parts of a composite glyph.
func (f *Font) vary(o *Outline, g GID, points []point, ends []uint16) {
	d := f.gvar.variation(g)
	n, at := d.U16(0), 4
	if n&0xFFF == 0 {
		return
	}
	data := d.From(d.U16(2))
	pos := 0
	o.numbers = o.numbers[:0]
	all := false
	if n&0x8000 != 0 {
		pos, all = o.pointNumbers(data, 0, len(points))
	}
	shared := len(o.numbers)
	sharedAll := all
	size := 2 * f.gvar.axes
	o.moved = slices.Grow(o.moved[:0], len(points))[:len(points)]
	clear(o.moved)
	for range n & 0xFFF {
		length, idx := d.U16(at), d.U16(at+2)
		at += 4
		var peak, start, end be.Data
		scalar := float32(-1)
		if idx&0x8000 != 0 {
			peak = d.Slice(at, size)
			at += size
		} else if i := idx & 0xFFF; i < f.gvar.count {
			peak = f.gvar.shared[size*i:]
			scalar = f.gvars[i]
		}
		if idx&0x4000 != 0 {
			start, end = d.Slice(at, size), d.Slice(at+size, size)
			at += 2 * size
			scalar = -1
		}
		if peak == nil {
			return
		}
		from := pos
		pos += length
		if scalar < 0 {
			scalar = f.gvar.scalar(peak, start, end, f.coords)
		}
		if scalar == 0 {
			continue
		}
		o.numbers = o.numbers[:shared]
		numbers, all := o.numbers, sharedAll
		if idx&0x2000 != 0 {
			from, all = o.pointNumbers(data, from, len(points))
			numbers = o.numbers[shared:]
		}
		o.applyTuple(points, ends, data, from, numbers, all, scalar)
	}
	for i := range points {
		points[i].x += o.moved[i].X
		points[i].y += o.moved[i].Y
	}
}

// pointNumbers appends packed point numbers to o.numbers. all means every
// point.
func (o *Outline) pointNumbers(d be.Data, at, points int) (next int, all bool) {
	n := d.U8(at)
	at++
	if n&0x80 != 0 {
		n = n&0x7F<<8 | d.U8(at)
		at++
	}
	if n == 0 {
		return at, true
	}
	p := 0
	for n > 0 && at < len(d) {
		c := d.U8(at)
		at++
		for range min(c&0x7F+1, n) {
			if c&0x80 != 0 {
				p += d.U16(at)
				at += 2
			} else {
				p += d.U8(at)
				at++
			}
			o.numbers = append(o.numbers, uint16(min(p, 0xFFFF)))
			n--
		}
	}
	return at, false
}

// deltas reads n packed deltas.
func deltas(d be.Data, at, n int, f func(i, v int)) int {
	for i := 0; i < n && at < len(d); {
		c := d.U8(at)
		at++
		for range min(c&0x3F+1, n-i) {
			switch c & 0xC0 {
			case 0x80:
				f(i, 0)
			case 0x40:
				f(i, d.I16(at))
				at += 2
			case 0xC0:
				f(i, d.I32(at))
				at += 4
			default:
				f(i, int(int8(d.U8(at))))
				at++
			}
			i++
		}
	}
	return at
}

func (o *Outline) applyTuple(points []point, ends []uint16, d be.Data, at int, numbers []uint16, all bool, scalar float32) {
	if all {
		at = deltas(d, at, len(points), func(i, v int) { o.moved[i].X += float32(scalar * float32(v)) })
		deltas(d, at, len(points), func(i, v int) { o.moved[i].Y += float32(scalar * float32(v)) })
		return
	}
	n := len(points)
	o.tuple = slices.Grow(o.tuple[:0], n)[:n]
	o.touched = slices.Grow(o.touched[:0], n)[:n]
	clear(o.tuple)
	clear(o.touched)
	at = deltas(d, at, len(numbers), func(i, v int) {
		if p := int(numbers[i]); p < n {
			o.tuple[p].X += float32(v)
			o.touched[p] = true
		}
	})
	deltas(d, at, len(numbers), func(i, v int) {
		if p := int(numbers[i]); p < n {
			o.tuple[p].Y += float32(v)
		}
	})
	start := 0
	for _, e := range ends {
		end := int(e)
		if end >= n {
			break
		}
		o.interpolate(points, start, end)
		start = end + 1
	}
	for i, t := range o.tuple {
		o.moved[i].X += float32(scalar * t.X)
		o.moved[i].Y += float32(scalar * t.Y)
	}
}

// interpolate finds the deltas of the points of a contour that have none from
// their neighbours that do.
func (o *Outline) interpolate(points []point, start, end int) {
	first := -1
	for i := start; i <= end; i++ {
		if o.touched[i] {
			first = i
			break
		}
	}
	if first < 0 {
		return
	}
	next := func(i int) int {
		if i == end {
			return start
		}
		return i + 1
	}
	for a := first; ; {
		b := next(a)
		for !o.touched[b] {
			b = next(b)
		}
		for i := next(a); i != b; i = next(i) {
			o.tuple[i].X = between(points[a].x, points[b].x, points[i].x, o.tuple[a].X, o.tuple[b].X)
			o.tuple[i].Y = between(points[a].y, points[b].y, points[i].y, o.tuple[a].Y, o.tuple[b].Y)
		}
		if a = b; a == first {
			return
		}
	}
}

func between(a, b, x, da, db float32) float32 {
	if a == b {
		if da == db {
			return da
		}
		return 0
	}
	if x <= min(a, b) {
		if a < b {
			return da
		}
		return db
	}
	if x >= max(a, b) {
		if a > b {
			return da
		}
		return db
	}
	return da + float32((x-a)/(b-a)*(db-da))
}
