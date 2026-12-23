package font

import (
	"math"
	"slices"

	"github.com/timzifer/forma/internal/be"
)

// Op is a step of an outline.
type Op uint8

const (
	MoveTo  Op = iota // 1 point
	LineTo            // 1 point
	QuadTo            // 2 points
	CubicTo           // 3 points
	Close             // no point
)

// Point is a point in units of the font, with y upwards.
type Point struct{ X, Y float32 }

// Rect is a rectangle in units of the font, with y upwards.
type Rect struct{ X0, Y0, X1, Y1 float32 }

// Empty reports whether the rectangle has no area.
func (r Rect) Empty() bool { return !(r.X0 < r.X1 && r.Y0 < r.Y1) }

// An Outline is the shape of a glyph, to be filled by the nonzero rule. It keeps
// its memory from glyph to glyph. The zero value is ready to use.
type Outline struct {
	Ops    []Op
	Points []Point

	points      []point
	ends        []uint16
	phantom     [4]Point
	phantomOnly bool
	parts       int
	numbers     []uint16
	moved       []Point
	tuple       []Point
	touched     []bool
	cff         *charstring
}

type point struct {
	x, y float32
	on   bool
}

const (
	maxPoints = 1 << 16
	maxParts  = 512
	maxDepth  = 16
)

// Reset empties the outline and keeps its memory.
func (o *Outline) Reset() { o.Ops, o.Points = o.Ops[:0], o.Points[:0] }

func (o *Outline) moveTo(x, y float32) {
	o.Ops = append(o.Ops, MoveTo)
	o.Points = append(o.Points, Point{x, y})
}

func (o *Outline) lineTo(x, y float32) {
	o.Ops = append(o.Ops, LineTo)
	o.Points = append(o.Points, Point{x, y})
}

func (o *Outline) quadTo(cx, cy, x, y float32) {
	o.Ops = append(o.Ops, QuadTo)
	o.Points = append(o.Points, Point{cx, cy}, Point{x, y})
}

func (o *Outline) cubicTo(ax, ay, bx, by, x, y float32) {
	o.Ops = append(o.Ops, CubicTo)
	o.Points = append(o.Points, Point{ax, ay}, Point{bx, by}, Point{x, y})
}

func (o *Outline) close() { o.Ops = append(o.Ops, Close) }

// Bounds returns the smallest rectangle around all points, also those that only
// bend a curve.
func (o *Outline) Bounds() Rect {
	if len(o.Points) == 0 {
		return Rect{}
	}
	p := o.Points[0]
	r := Rect{p.X, p.Y, p.X, p.Y}
	for _, p := range o.Points[1:] {
		r.X0, r.Y0, r.X1, r.Y1 = min(r.X0, p.X), min(r.Y0, p.Y), max(r.X1, p.X), max(r.Y1, p.Y)
	}
	return r
}

// Outline puts the shape of a glyph into o. It returns false if the font has no
// shape for it; a space has an empty one.
func (f *Font) Outline(o *Outline, g GID) bool {
	o.Reset()
	if int(g) >= f.glyphs {
		return false
	}
	if f.cff != nil {
		return f.cff.outline(f, o, g)
	}
	if len(f.glyf) == 0 {
		return false
	}
	o.phantomOnly = false
	f.glyphPoints(o, g)
	o.contours()
	return true
}

// Extents returns the rectangle around a glyph. o is memory to work with.
func (f *Font) Extents(o *Outline, g GID) (Rect, bool) {
	if f.cff == nil && f.coords == nil {
		d := f.glyph(g)
		if len(f.glyf) == 0 {
			return Rect{}, false
		}
		if len(d) < 10 {
			return Rect{}, true
		}
		r := Rect{float32(d.I16(2)), float32(d.I16(4)), float32(d.I16(6)), float32(d.I16(8))}
		if f.hmtx != nil {
			shift := float32(bearing(f.hmtx, f.hlong, g)) - r.X0
			r.X0 += shift
			r.X1 += shift
		}
		return r, true
	}
	ok := f.Outline(o, g)
	return o.exact(), ok
}

// exact returns the rectangle around the curves themselves.
func (o *Outline) exact() Rect {
	first := true
	var r Rect
	add := func(x, y float32) {
		if first {
			r, first = Rect{x, y, x, y}, false
			return
		}
		r.X0, r.Y0, r.X1, r.Y1 = min(r.X0, x), min(r.Y0, y), max(r.X1, x), max(r.Y1, y)
	}
	var last Point
	i := 0
	for _, op := range o.Ops {
		p := o.Points[i:]
		switch op {
		case MoveTo, LineTo:
			i++
			last = p[0]
		case QuadTo:
			i += 2
			at := func(a, b, c float32) float32 {
				if d := a - 2*b + c; d != 0 {
					if t := (a - b) / d; t > 0 && t < 1 {
						return a + float32(2*t*(b-a)) + float32(t*t*d)
					}
				}
				return a
			}
			add(at(last.X, p[0].X, p[1].X), at(last.Y, p[0].Y, p[1].Y))
			last = p[1]
		case CubicTo:
			i += 3
			for _, s := range [2]float64{-1, 1} {
				at := func(a, b, c, d float32) float32 {
					A, B, C, D := float64(a), float64(b), float64(c), float64(d)
					q2, q1, q0 := D-3*C+3*B-A, 2*(A-2*B+C), B-A
					t := -1.0
					if math.Abs(q2) < 1e-9 {
						if q1 != 0 {
							t = -q0 / q1
						}
					} else if disc := q1*q1 - 4*q2*q0; disc >= 0 {
						t = (-q1 + s*math.Sqrt(disc)) / (2 * q2)
					}
					if t > 0 && t < 1 {
						u := 1 - t
						return float32(u*u*u*A + 3*u*u*t*B + 3*u*t*t*C + t*t*t*D)
					}
					return a
				}
				add(at(last.X, p[0].X, p[1].X, p[2].X), at(last.Y, p[0].Y, p[1].Y, p[2].Y))
			}
			last = p[2]
		default:
			continue
		}
		add(last.X, last.Y)
	}
	return r
}

// glyph returns the data of a glyph in glyf.
func (f *Font) glyph(g GID) be.Data {
	var a, b int
	if f.long {
		if 4*int(g)+8 > len(f.loca) {
			return nil
		}
		a, b = int(f.loca.U32(4*int(g))), int(f.loca.U32(4*int(g)+4))
	} else {
		if 2*int(g)+4 > len(f.loca) {
			return nil
		}
		a, b = 2*f.loca.U16(2*int(g)), 2*f.loca.U16(2*int(g)+2)
	}
	if a >= b {
		return nil
	}
	return f.glyf.Slice(a, min(b, len(f.glyf))-a)
}

// glyphPoints puts the points of a glyph into o.points, moved so that its origin
// is at zero.
func (f *Font) glyphPoints(o *Outline, g GID) {
	o.points, o.ends, o.parts = o.points[:0], o.ends[:0], 0
	f.component(o, g, 0)
	if dx := o.phantom[0].X; dx != 0 {
		for i := range o.points {
			o.points[i].x -= dx
		}
	}
}

// phantoms returns the points that stand for the metrics of a glyph.
func (f *Font) phantoms(d be.Data, g GID) [4]point {
	x0 := float32(d.I16(2))
	y1 := float32(d.I16(8))
	left := float32(0)
	if f.hmtx != nil {
		left = x0 - float32(bearing(f.hmtx, f.hlong, g))
	}
	top := y1
	adv := float32(0)
	if f.vlong > 0 {
		top += float32(bearing(f.vmtx, f.vlong, g))
		adv = float32(f.vmtx.U16(4 * min(int(g), f.vlong-1)))
	}
	return [4]point{{x: left}, {x: left + float32(f.defaultAdvance(g))}, {y: top}, {y: top - adv}}
}

func (f *Font) component(o *Outline, g GID, depth int) {
	d := f.glyph(g)
	ph := f.phantoms(d, g)
	setPhantom := func(p []point) {
		for i := range o.phantom {
			o.phantom[i] = Point{p[i].x, p[i].y}
		}
	}
	setPhantom(ph[:])
	n := d.I16(0)
	if len(d) < 10 {
		n = 0
	}
	if n >= 0 {
		first, firstEnd := len(o.points), len(o.ends)
		if n > 0 && !o.simple(d, n) {
			o.points, o.ends = o.points[:first], o.ends[:firstEnd]
		}
		if f.coords != nil && f.gvar.data != nil {
			o.points = append(o.points, ph[:]...)
			pts := o.points[first:]
			// The ends count from the first point of this glyph.
			f.vary(o, g, pts, o.ends[firstEnd:])
			setPhantom(pts[len(pts)-4:])
			o.points = o.points[:len(o.points)-4]
		}
		for i := firstEnd; i < len(o.ends); i++ {
			o.ends[i] += uint16(first)
		}
		return
	}
	if depth >= maxDepth {
		return
	}

	// The parts of a composite glyph. Their offsets vary like points.
	var small [16]point
	offs := small[:0]
	count := 0
	for at := 10; at < len(d) && count < maxParts; {
		p, next, more := readPart(d, at)
		offs = append(offs, point{x: p.dx, y: p.dy})
		count++
		if at = next; !more {
			break
		}
	}
	if f.coords != nil && f.gvar.data != nil {
		offs = append(offs, ph[:]...)
		f.vary(o, g, offs, nil)
		copy(ph[:], offs[count:])
	}
	base := len(o.points)
	at := 10
	for i := range count {
		p, next, _ := readPart(d, at)
		at = next
		if o.parts++; o.parts > maxParts || len(o.points) > maxPoints {
			break
		}
		first := len(o.points)
		if o.phantomOnly && !p.metrics {
			continue
		}
		f.component(o, p.g, depth+1)
		if p.metrics {
			for i := range ph {
				ph[i] = point{x: o.phantom[i].X, y: o.phantom[i].Y}
			}
		}
		if len(o.points) == first {
			continue
		}
		pts := o.points[first:]
		if p.scaled {
			for i := range pts {
				x, y := pts[i].x, pts[i].y
				pts[i].x = float32(x*p.xx) + float32(y*p.yx)
				pts[i].y = float32(x*p.xy) + float32(y*p.yy)
			}
		}
		dx, dy := offs[i].x, offs[i].y
		if p.match {
			a, b := base+p.a, first+p.b
			dx, dy = 0, 0
			if a < first && b < len(o.points) {
				dx, dy = o.points[a].x-o.points[b].x, o.points[a].y-o.points[b].y
			}
		} else if p.scaled && p.scaledOffset {
			dx = float32(dx * float32(math.Hypot(float64(p.xx), float64(p.xy))))
			dy = float32(dy * float32(math.Hypot(float64(p.yx), float64(p.yy))))
		}
		if dx != 0 || dy != 0 {
			for i := range pts {
				pts[i].x += dx
				pts[i].y += dy
			}
		}
	}
	setPhantom(ph[:])
}

type part struct {
	g              GID
	dx, dy         float32
	a, b           int // points to match
	match          bool
	metrics        bool
	scaled         bool
	scaledOffset   bool
	xx, xy, yx, yy float32
}

func readPart(d be.Data, at int) (p part, next int, more bool) {
	flags := d.U16(at)
	p.g = GID(d.U16(at + 2))
	at += 4
	p.match = flags&2 == 0
	if flags&1 != 0 {
		if p.match {
			p.a, p.b = d.U16(at), d.U16(at+2)
		} else {
			p.dx, p.dy = float32(d.I16(at)), float32(d.I16(at+2))
		}
		at += 4
	} else {
		if p.match {
			p.a, p.b = d.U8(at), d.U8(at+1)
		} else {
			p.dx, p.dy = float32(int8(d.U8(at))), float32(int8(d.U8(at+1)))
		}
		at += 2
	}
	f := func(i int) float32 { return float32(d.I16(at+2*i)) / (1 << 14) }
	switch {
	case flags&8 != 0:
		p.scaled = true
		p.xx, p.yy = f(0), f(0)
		at += 2
	case flags&0x40 != 0:
		p.scaled = true
		p.xx, p.yy = f(0), f(1)
		at += 4
	case flags&0x80 != 0:
		p.scaled = true
		p.xx, p.xy, p.yx, p.yy = f(0), f(1), f(2), f(3)
		at += 8
	}
	p.metrics = flags&0x200 != 0
	p.scaledOffset = flags&0x1800 == 0x800
	return p, at, flags&0x20 != 0
}

// simple appends the points of a glyph with n contours. The ends count from its
// first point.
func (o *Outline) simple(d be.Data, n int) bool {
	at := 10
	last := -1
	for range n {
		e := d.U16(at)
		if e < last || at+2 > len(d) {
			return false
		}
		last = e
		o.ends = append(o.ends, uint16(e))
		at += 2
	}
	count := last + 1
	first := len(o.points)
	if count > len(d)*256 || first+count > maxPoints {
		return false
	}
	at += 2 + d.U16(at)
	flags := at
	// Find where the coordinates begin.
	xs := 0
	for i := 0; i < count; {
		if at >= len(d) {
			return false
		}
		fl := d[at]
		at++
		rep := 1
		if fl&8 != 0 {
			rep += d.U8(at)
			at++
		}
		rep = min(rep, count-i)
		switch {
		case fl&2 != 0:
			xs += rep
		case fl&16 == 0:
			xs += 2 * rep
		}
		i += rep
	}
	o.points = slices.Grow(o.points, count)[:first+count]
	pts := o.points[first:]
	xat, yat := at, at+xs
	x, y := 0, 0
	at = flags
	for i := 0; i < count; {
		fl := d.U8(at)
		at++
		rep := 1
		if fl&8 != 0 {
			rep += d.U8(at)
			at++
		}
		for rep = min(rep, count-i); rep > 0; rep-- {
			switch {
			case fl&2 != 0:
				v := d.U8(xat)
				if xat++; fl&16 == 0 {
					v = -v
				}
				x += v
			case fl&16 == 0:
				x += d.I16(xat)
				xat += 2
			}
			switch {
			case fl&4 != 0:
				v := d.U8(yat)
				if yat++; fl&32 == 0 {
					v = -v
				}
				y += v
			case fl&32 == 0:
				y += d.I16(yat)
				yat += 2
			}
			pts[i] = point{float32(x), float32(y), fl&1 != 0}
			i++
		}
	}
	return true
}

// contours turns the points into curves.
func (o *Outline) contours() {
	start := 0
	for _, e := range o.ends {
		end := int(e) + 1
		if end > len(o.points) {
			return
		}
		if end-start >= 2 {
			o.contour(o.points[start:end])
		}
		start = end
	}
}

func (o *Outline) contour(p []point) {
	mid := func(a, b point) point { return point{x: (a.x + b.x) / 2, y: (a.y + b.y) / 2} }
	n := len(p)
	first := 0
	var from point
	if p[0].on {
		from, first = p[0], 1
	} else if p[n-1].on {
		from = p[n-1]
		n--
	} else {
		from = mid(p[n-1], p[0])
	}
	o.moveTo(from.x, from.y)
	var ctrl point
	bent := false
	for _, q := range p[first:n] {
		switch {
		case q.on && bent:
			o.quadTo(ctrl.x, ctrl.y, q.x, q.y)
			bent = false
		case q.on:
			o.lineTo(q.x, q.y)
		case bent:
			m := mid(ctrl, q)
			o.quadTo(ctrl.x, ctrl.y, m.x, m.y)
			ctrl = q
		default:
			ctrl, bent = q, true
		}
	}
	if bent {
		o.quadTo(ctrl.x, ctrl.y, from.x, from.y)
	}
	o.close()
}

// ContourPoint returns the place of a point of a glyph with TrueType outlines,
// by its number in the font. o is used as scratch space.
func (f *Font) ContourPoint(o *Outline, g GID, i int) (x, y float32, ok bool) {
	if f.glyf == nil {
		return 0, 0, false
	}
	f.glyphPoints(o, g)
	if i >= len(o.points) {
		return 0, 0, false
	}
	return o.points[i].x, o.points[i].y, true
}
