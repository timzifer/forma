package font

import "math"

// Embolden makes the strokes of the outline thicker by strength units, half of
// it on each side, or thinner if it is negative. It imitates a bold font where
// there is none.
func (o *Outline) Embolden(strength float32) {
	if strength == 0 || strength != strength || len(o.Points) == 0 {
		return
	}
	// The outer contours of the two kinds of fonts turn different ways.
	area := 0.0
	o.contoursOf(func(p []Point) {
		for i, a := range p {
			b := p[(i+1)%len(p)]
			area += float64(a.X)*float64(b.Y) - float64(b.X)*float64(a.Y)
		}
	})
	d := float64(strength) / 2
	if area > 0 {
		d = -d
	}
	o.contoursOf(func(p []Point) { shift(p, d) })
}

// contoursOf calls f for the points of each contour, those that only bend a
// curve included.
func (o *Outline) contoursOf(f func(p []Point)) {
	from, at := 0, 0
	for _, op := range o.Ops {
		switch op {
		case MoveTo:
			if at > from {
				f(o.Points[from:at])
			}
			from = at
			at++
		case LineTo:
			at++
		case QuadTo:
			at += 2
		case CubicTo:
			at += 3
		}
	}
	if at > from {
		f(o.Points[from:at])
	}
}

// shift moves the sides of a polygon to the left by d.
func shift(p []Point, d float64) {
	n := len(p)
	for n > 1 && p[n-1] == p[0] {
		n-- // it ends where it begins
	}
	first := p[0]
	// dir returns the direction and the length of the side from a to b.
	dir := func(a, b Point) (x, y, l float64) {
		x, y = float64(b.X)-float64(a.X), float64(b.Y)-float64(a.Y)
		if l = math.Sqrt(float64(x*x) + float64(y*y)); l > 0 {
			x, y = x/l, y/l
		}
		return
	}
	// The side before the first point.
	var ix, iy, il float64
	for i := n - 1; i > 0 && il == 0; i-- {
		ix, iy, il = dir(p[i], first)
	}
	if il == 0 {
		return
	}
	for i := 0; i < n; {
		// Points in the same place move together.
		j := i + 1
		for j < n && p[j] == p[i] {
			j++
		}
		next := first
		if j < n {
			next = p[j]
		}
		ox, oy, ol := dir(p[i], next)
		if ol == 0 {
			ox, oy, ol = ix, iy, il
		}
		var mx, my float64
		if c := float64(ix*ox) + float64(iy*oy); c > -0.9375 { // not a sharp turn back
			// Along the sum of the normals, so that both sides move by d, but not
			// further than the shorter side is long.
			k := d / (1 + c)
			if s := math.Abs(float64(ox*iy) - float64(oy*ix)); math.Abs(k)*s > min(il, ol) {
				k = math.Copysign(min(il, ol)/s, d)
			}
			mx, my = -float64((iy+oy)*k), float64((ix+ox)*k)
		}
		x, y := float32(float64(p[i].X)+mx), float32(float64(p[i].Y)+my)
		for ; i < j; i++ {
			p[i] = Point{x, y}
		}
		ix, iy, il = ox, oy, ol
	}
	for ; n < len(p); n++ {
		p[n] = p[0]
	}
}
