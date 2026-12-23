package font

import (
	"bytes"
	"strconv"

	"github.com/timzifer/forma/internal/be"
)

// type1 holds a PostScript font of Type 1.
type type1 struct {
	names    []string
	chars    []be.Data
	subrs    []be.Data
	encoding *[256]string // nil for the standard one
	weights  []float32    // of the masters of a font that has several
	byName   map[string]GID
	shape    *shape
}

// maxSubrs is more than any font has.
const maxSubrs = 1 << 16

// ParseType1 reads a Type 1 program, as in a file .pfa or .pfb or in a PDF file.
// It has no characters and no measures of lines, only glyphs: see GlyphByName
// and GlyphByCode.
func ParseType1(data []byte) (*Font, error) {
	b := joinSegments(data)
	open, secret, found := bytes.Cut(b, []byte("eexec"))
	if !found {
		// Some programs are not encrypted.
		if !bytes.Contains(b, []byte("/CharStrings")) {
			return nil, errNotT1
		}
		secret = b
	} else {
		secret = decrypt(unhex(secret), 55665, 4)
	}
	t := &type1{byName: map[string]GID{}}
	upem := t.readOpen(open)
	t.readPrivate(secret)
	if len(t.names) == 0 {
		return nil, errDamaged
	}
	// Glyph 0 is the one for what is missing.
	if i := t.byName[".notdef"]; i > 0 {
		name, char := t.names[i], t.chars[i]
		copy(t.names[1:i+1], t.names[:i])
		copy(t.chars[1:i+1], t.chars[:i])
		t.names[0], t.chars[0] = name, char
		for g, n := range t.names[:i+1] {
			t.byName[n] = GID(g)
		}
	}
	return newBare(&program{data: data, whole: true, upem: upem, glyphs: len(t.names), t1: t}), nil
}

// joinSegments takes the marks out of a file .pfb.
func joinSegments(b []byte) []byte {
	if len(b) < 6 || b[0] != 0x80 {
		return b
	}
	var out []byte
	for len(b) >= 6 && b[0] == 0x80 && (b[1] == 1 || b[1] == 2) {
		n := int(b[2]) | int(b[3])<<8 | int(b[4])<<16 | int(b[5])<<24
		if b = b[6:]; n < 0 || n > len(b) { // or less than 0, with 32 bits
			n = len(b)
		}
		out = append(out, b[:n]...)
		b = b[n:]
	}
	return out
}

// unhex returns the encrypted part of a program, which can be written in
// hexadecimal digits.
func unhex(b []byte) []byte {
	for len(b) > 0 && space(b[0]) {
		b = b[1:]
	}
	digit := func(c byte) int {
		switch {
		case c >= '0' && c <= '9':
			return int(c - '0')
		case c|32 >= 'a' && c|32 <= 'f':
			return int(c|32-'a') + 10
		}
		return -1
	}
	if len(b) < 4 {
		return b
	}
	for _, c := range b[:4] {
		if digit(c) < 0 {
			return b
		}
	}
	out := make([]byte, 0, len(b)/2)
	high := -1
	for _, c := range b {
		switch v := digit(c); {
		case v < 0 && !space(c):
			return out
		case v < 0:
		case high < 0:
			high = v
		default:
			out = append(out, byte(high<<4|v))
			high = -1
		}
	}
	return out
}

// decrypt undoes the encryption of Type 1, and drops the bytes in front.
func decrypt(b []byte, key uint16, skip int) []byte {
	if len(b) < skip {
		return nil
	}
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = c ^ byte(key>>8)
		key = (uint16(c)+key)*52845 + 22719
	}
	return out[skip:]
}

func space(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0
}

// A scanner splits PostScript into words. A name begins with its slash, and
// brackets are words of their own.
type scanner struct {
	b  []byte
	at int
}

func (s *scanner) next() []byte {
	for s.at < len(s.b) {
		c := s.b[s.at]
		if c == '%' {
			for s.at < len(s.b) && s.b[s.at] != '\n' && s.b[s.at] != '\r' {
				s.at++
			}
		} else if space(c) {
			s.at++
		} else {
			break
		}
	}
	if s.at >= len(s.b) {
		return nil
	}
	from := s.at
	s.at++
	switch s.b[from] {
	case '[', ']', '{', '}', '(', ')', '<', '>':
		return s.b[from:s.at]
	}
	for s.at < len(s.b) {
		switch c := s.b[s.at]; {
		case space(c), c == '/', c == '[', c == ']', c == '{', c == '}', c == '(', c == ')', c == '%':
			return s.b[from:s.at]
		}
		s.at++
	}
	return s.b[from:]
}

// number reads a number, which can name its base as in 8#101.
func number(b []byte) (int, bool) {
	base := 10
	if a, z, ok := bytes.Cut(b, []byte("#")); ok {
		if base, _ = strconv.Atoi(string(a)); base < 2 || base > 36 {
			return 0, false
		}
		b = z
	}
	if len(b) == 0 || len(b) > 10 {
		return 0, false
	}
	v, err := strconv.ParseInt(string(b), base, 32)
	return int(v), err == nil
}

// after returns a scanner behind a name, or nil if it is not there.
func after(b []byte, name string) *scanner {
	for at := 0; ; {
		i := bytes.Index(b[at:], []byte(name))
		if i < 0 {
			return nil
		}
		at += i + len(name)
		if at >= len(b) || space(b[at]) || b[at] == '[' || b[at] == '{' || b[at] == '/' {
			return &scanner{b, at}
		}
	}
}

func (s *scanner) list() []float64 {
	if w := s.next(); len(w) != 1 || w[0] != '[' && w[0] != '{' {
		return nil
	}
	var out []float64
	for len(out) < 64 {
		v, err := strconv.ParseFloat(string(s.next()), 64)
		if err != nil {
			break
		}
		out = append(out, v)
	}
	return out
}

// readOpen reads the part that is not encrypted, and returns the units per em.
func (t *type1) readOpen(b []byte) int {
	upem := 1000
	if s := after(b, "/FontMatrix"); s != nil {
		if l := s.list(); len(l) == 6 {
			var m matrix
			copy(m[:], l)
			upem = m.em()
			t.shape = m.shape(upem)
		}
	}
	if s := after(b, "/WeightVector"); s != nil {
		for _, w := range s.list() {
			t.weights = append(t.weights, float32(w))
		}
	}
	// Where there are several, the last one counts.
	for s := after(b, "/Encoding"); s != nil; s = after(s.b[s.at:], "/Encoding") {
		t.encoding = s.encoding()
	}
	return upem
}

// encoding reads an encoding, and returns nil for the standard one.
func (s *scanner) encoding() *[256]string {
	first := s.next()
	if string(first) == "StandardEncoding" {
		return nil
	}
	var enc [256]string
	found := false
	put := func(code int, name []byte) {
		if code >= 0 && code < 256 && len(name) > 1 && name[0] == '/' {
			enc[code] = string(name[1:])
			found = true
		}
	}
	if string(first) == "[" {
		for i := range 256 {
			w := s.next()
			if len(w) == 0 || w[0] != '/' {
				break
			}
			put(i, w)
		}
	} else {
		for w := first; w != nil && string(w) != "def" && string(w) != "readonly"; w = s.next() {
			if string(w) != "dup" {
				continue
			}
			if code, ok := number(s.next()); ok {
				put(code, s.next())
			}
		}
	}
	if !found {
		return nil
	}
	return &enc
}

// readPrivate reads the subroutines and the glyphs.
func (t *type1) readPrivate(b []byte) {
	s := scanner{b: b}
	skip := 4
	program := func() (be.Data, bool) {
		n, ok := number(s.next())
		if !ok || n < 0 || s.next() == nil || n > len(b)-s.at-1 {
			return nil, false
		}
		// One space, and then the bytes.
		d := b[s.at+1 : s.at+1+n]
		s.at += 1 + n
		if skip < 0 {
			return be.Data(d), true
		}
		return be.Data(decrypt(d, 4330, skip)), true
	}
	subrs, chars := false, false
	for w := s.next(); w != nil; w = s.next() {
		switch {
		case string(w) == "/lenIV":
			if n, ok := number(s.next()); ok && n < 256 {
				skip = n
			}
		case string(w) == "/Subrs":
			subrs, chars = t.subrs == nil, false
		case string(w) == "/CharStrings":
			// A slanted font can have those of the upright one behind its own.
			subrs, chars = false, len(t.names) == 0
		case subrs && string(w) == "dup":
			at := s.at
			i, ok := number(s.next())
			if !ok || i < 0 || i >= maxSubrs {
				s.at = at
				continue
			}
			d, ok := program()
			if !ok {
				s.at = at
				continue
			}
			for len(t.subrs) <= i {
				t.subrs = append(t.subrs, nil)
			}
			t.subrs[i] = d
		case chars && w[0] == '/':
			at := s.at
			d, ok := program()
			if !ok {
				s.at = at
				continue
			}
			name := string(w[1:])
			if _, seen := t.byName[name]; !seen && len(t.names) < 1<<16-1 {
				t.byName[name] = GID(len(t.names))
				t.names = append(t.names, name)
				t.chars = append(t.chars, d)
			}
		case chars && string(w) == "end" && len(t.names) > 0:
			chars = false
		}
	}
}

func (t *type1) codes(f *Font) *[256]GID {
	out := new([256]GID)
	std := standardNames()
	for code := range out {
		if t.encoding != nil {
			out[code] = t.byName[t.encoding[code]]
		} else if sid := standardSID(code); sid != 0 {
			out[code] = t.byName[std[sid]]
		}
	}
	return out
}

// machine runs the programs of glyphs of Type 1.
type machine struct {
	charstring
	t        *type1
	left     float32 // the side bearing
	post     [24]float32
	posts    int
	flex     bool
	points   [7]Point
	n1       int // of points
	dx, dy   float32
	inAccent bool
}

func (t *type1) outline(o *Outline, g GID) bool {
	t.run(o, g, false)
	t.shape.apply(o)
	return true
}

func (t *type1) width(o *Outline, g GID) float32 { return t.shape.wide(t.run(o, g, true)) }

func (t *type1) run(o *Outline, g GID, measure bool) float32 {
	if o.t1 == nil {
		o.t1 = new(machine)
	}
	m := o.t1
	m.t, m.o, m.measure, m.steps = t, o, measure, 0
	m.dx, m.dy, m.inAccent, m.advance = 0, 0, false, 0
	m.glyph(g)
	m.t, m.o = nil, nil
	return m.advance
}

func (m *machine) glyph(g GID) {
	m.n, m.posts, m.flex, m.open, m.done = 0, 0, false, false, false
	m.x, m.y = m.dx, m.dy
	m.program(m.t.chars[g], 0)
	m.closePath()
}

func (m *machine) program(d be.Data, depth int) {
	for at := 0; at < len(d) && !m.done; {
		if m.steps++; m.steps > maxSteps || len(m.o.Points) > maxPoints {
			m.done = true
			return
		}
		b := int(d[at])
		at++
		switch {
		case b >= 32 && b <= 246:
			m.push(float32(b - 139))
			continue
		case b >= 247 && b <= 250:
			m.push(float32((b-247)*256 + d.U8(at) + 108))
			at++
			continue
		case b >= 251 && b <= 254:
			m.push(float32(-(b-251)*256 - d.U8(at) - 108))
			at++
			continue
		case b == 255:
			m.push(float32(d.I32(at)))
			at += 4
			continue
		}
		v := m.stack[:m.n]
		n := len(v)
		switch b {
		case 13: // hsbw
			if n >= 2 {
				m.begins(v[0], 0, v[1])
			}
		case 21: // rmoveto
			if n >= 2 {
				m.go1(v[n-2], v[n-1])
			}
		case 22: // hmoveto
			if n >= 1 {
				m.go1(v[n-1], 0)
			}
		case 4: // vmoveto
			if n >= 1 {
				m.go1(0, v[n-1])
			}
		case 5: // rlineto
			if n >= 2 {
				m.line(v[0], v[1])
			}
		case 6: // hlineto
			if n >= 1 {
				m.line(v[0], 0)
			}
		case 7: // vlineto
			if n >= 1 {
				m.line(0, v[0])
			}
		case 8: // rrcurveto
			if n >= 6 {
				m.curve(v[0], v[1], v[2], v[3], v[4], v[5])
			}
		case 30: // vhcurveto
			if n >= 4 {
				m.curve(0, v[0], v[1], v[2], v[3], 0)
			}
		case 31: // hvcurveto
			if n >= 4 {
				m.curve(v[0], 0, v[1], v[2], 0, v[3])
			}
		case 9: // closepath
			m.closePath()
		case 10: // callsubr
			i := int(m.pop())
			if i >= 0 && i < len(m.t.subrs) && depth < maxCalls {
				m.program(m.t.subrs[i], depth+1)
			}
			continue
		case 11: // return
			return
		case 14: // endchar
			m.done = true
			return
		case 12:
			op := d.U8(at)
			at++
			if m.escape1(op) {
				continue
			}
		}
		m.n = 0
	}
}

// begins sets the side bearing and the width.
func (m *machine) begins(x, y, width float32) {
	m.left = x
	m.x, m.y = m.dx+x, m.dy+y
	if !m.inAccent {
		m.advance = width
	}
	m.done = m.done || m.measure
}

func (m *machine) go1(dx, dy float32) {
	if m.flex { // to a point of a curve
		m.x += dx
		m.y += dy
		return
	}
	m.move(dx, dy)
}

// escape1 runs the operators of two bytes. It reports whether the stack stays.
func (m *machine) escape1(op int) bool {
	v := m.stack[:m.n]
	switch op {
	case 6: // seac
		if len(v) >= 5 {
			m.accented(v[0], v[1], v[2], int(v[3]), int(v[4]))
		}
	case 7: // sbw
		if len(v) >= 4 {
			m.begins(v[0], v[1], v[2])
		}
	case 12: // div
		b, a := m.pop(), m.pop()
		if b != 0 {
			a /= b
		}
		m.push(a)
		return true
	case 16: // callothersubr
		m.other()
		return true
	case 17: // pop
		x := float32(0)
		if m.posts > 0 {
			m.posts--
			x = m.post[m.posts]
		}
		m.push(x)
		return true
	}
	return false
}

// other calls one of the procedures in PostScript, which all fonts have alike.
func (m *machine) other() {
	which, n := int(m.pop()), int(m.pop())
	n = max(0, min(n, m.n))
	v := m.stack[m.n-n : m.n]
	m.n -= n
	m.posts = 0
	give := func(x float32) {
		if m.posts < len(m.post) {
			m.post[m.posts] = x
			m.posts++
		}
	}
	switch which {
	case 1: // the points of two flat curves follow
		m.begin()
		m.flex, m.n1 = true, 0
	case 2:
		if m.flex && m.n1 < len(m.points) {
			m.points[m.n1] = Point{m.x, m.y}
			m.n1++
		}
	case 0:
		if m.flex && m.n1 == len(m.points) {
			p := &m.points // the first is only to measure from
			m.o.cubicTo(p[1].X, p[1].Y, p[2].X, p[2].Y, p[3].X, p[3].Y)
			m.o.cubicTo(p[4].X, p[4].Y, p[5].X, p[5].Y, p[6].X, p[6].Y)
		}
		m.flex = false
		give(m.y - m.dy)
		give(m.x - m.dx)
	case 14, 15, 16, 17, 18: // blends between masters
		k, w := [...]int{1, 2, 3, 4, 6}[which-14], m.t.weights
		if len(w) == 0 || len(v) < k*len(w) {
			break
		}
		for i := k - 1; i >= 0; i-- {
			x := v[i]
			for j := 1; j < len(w); j++ {
				x += float32(w[j] * v[k+i*(len(w)-1)+j-1])
			}
			give(x)
		}
	default: // 3 chooses hints; others are not known
		for i := len(v) - 1; i >= 0; i-- {
			give(v[i])
		}
	}
}

// accented draws a letter and an accent, given by their codes in the standard
// encoding.
func (m *machine) accented(asb, adx, ady float32, base, mark int) {
	if m.inAccent {
		return
	}
	m.inAccent = true
	left, std := m.left, standardNames()
	for i, code := range [2]int{base, mark} {
		if g, ok := m.t.byName[std[standardSID(code)]]; ok {
			if i == 1 {
				m.dx, m.dy = left+adx-asb, ady
			}
			m.closePath()
			m.glyph(g)
		}
	}
	m.done = true
}
