// Package brotli decompresses data in the format of RFC 7932.
//
// Hostile data gives an error, never a panic, and takes no more memory than
// the caller allows. The work is bounded by the sizes of input and output.
package brotli

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"slices"
)

var (
	errDamaged = errors.New("brotli: damaged data")
	errLarge   = errors.New("brotli: more data than allowed")
)

//go:embed dictionary.bin
var dictionary string

// wordBits has, for each length of a word, how many there are, as a power of
// two, and wordStart where they begin.
var (
	wordBits  = [25]uint8{4: 10, 10, 11, 11, 10, 10, 10, 10, 10, 9, 9, 8, 7, 7, 8, 7, 7, 6, 6, 5, 5}
	wordStart = func() (s [26]int) {
		for n, b := range wordBits {
			s[n+1] = s[n]
			if b != 0 {
				s[n+1] += n << b
			}
		}
		return s
	}()
)

// A transform changes a word of the dictionary.
type transform struct {
	prefix string
	op     uint8
	suffix string
}

const (
	identity   = 0
	omitLast   = 0 // and 1 to 9 characters
	upperFirst = 10
	upperAll   = 11
	omitFirst  = 11 // and 1 to 9 characters
)

type extra struct {
	bits uint8
	base uint32
}

var (
	insertLengths = [24]extra{{0, 0}, {0, 1}, {0, 2}, {0, 3}, {0, 4}, {0, 5}, {1, 6}, {1, 8}, {2, 10}, {2, 14}, {3, 18}, {3, 26},
		{4, 34}, {4, 50}, {5, 66}, {5, 98}, {6, 130}, {7, 194}, {8, 322}, {9, 578}, {10, 1090}, {12, 2114}, {14, 6210}, {24, 22594}}
	copyLengths = [24]extra{{0, 2}, {0, 3}, {0, 4}, {0, 5}, {0, 6}, {0, 7}, {0, 8}, {0, 9}, {1, 10}, {1, 12}, {2, 14}, {2, 18},
		{3, 22}, {3, 30}, {4, 38}, {4, 54}, {5, 70}, {5, 102}, {6, 134}, {7, 198}, {8, 326}, {9, 582}, {10, 1094}, {24, 2118}}
	blockLengths = [26]extra{{2, 1}, {2, 5}, {2, 9}, {2, 13}, {3, 17}, {3, 25}, {3, 33}, {3, 41}, {4, 49}, {4, 65}, {4, 81}, {4, 97},
		{5, 113}, {5, 145}, {5, 177}, {5, 209}, {6, 241}, {6, 305}, {7, 369}, {8, 497}, {9, 753}, {10, 1265}, {11, 2289},
		{12, 4337}, {13, 8433}, {24, 16625}}
	// The groups of 64 symbols that say how much to insert and to copy.
	insertGroup = [11]uint8{0, 0, 0, 0, 8, 8, 0, 16, 8, 16, 16}
	copyGroup   = [11]uint8{0, 8, 0, 8, 0, 8, 16, 0, 16, 8, 16}
)

// reader reads bits, the lowest first. After the end come zeros, and over says
// how many bits were read of them.
type reader struct {
	in   []byte
	bits uint64
	n    uint
	over uint
}

func (r *reader) fill() {
	if len(r.in) >= 8 {
		r.bits |= binary.LittleEndian.Uint64(r.in) << r.n
		n := (63 - r.n) >> 3
		r.in = r.in[n:]
		r.n += n << 3
		return
	}
	for r.n <= 56 {
		if len(r.in) > 0 {
			r.bits |= uint64(r.in[0]) << r.n
			r.in = r.in[1:]
		} else {
			r.over += 8
		}
		r.n += 8
	}
}

func (r *reader) drop(n uint) { r.bits, r.n = r.bits>>(n&63), r.n-n }

// read reads up to 24 bits.
func (r *reader) read(n uint) uint32 {
	if r.n < n {
		r.fill()
	}
	v := uint32(r.bits & (1<<n - 1))
	r.drop(n)
	return v
}

// ended reports whether more was read than there is.
func (r *reader) ended() bool { return r.over > r.n }

// align goes to the next byte, and reports whether the bits up to it are zero.
func (r *reader) align() bool { return r.read(r.n&7) == 0 }

// more reads a number and then as many bits.
func (r *reader) more(e extra) int { return int(e.base + r.read(uint(e.bits))) }

const direct = 9 // bits of a code that are looked up at once

// A code is a prefix code. An entry of the table is a symbol shifted by 4 with
// the length of its code, or zero for codes that are longer than direct.
type code struct {
	table [1 << direct]uint16
	// For longer codes: how many there are of each length, and the symbols by
	// length.
	count   [16]uint16
	symbols []uint16
	only    bool // a single symbol without bits
}

// make builds the code for the lengths. It must be complete, or have a single
// symbol, which then has no bits.
func (c *code) make(lengths []uint8) bool {
	clear(c.count[:])
	used, only := 0, 0
	for s, l := range lengths {
		if l != 0 {
			c.count[l]++
			used++
			only = s
		}
	}
	if c.only = used == 1; c.only {
		for i := range c.table {
			c.table[i] = uint16(only) << 4
		}
		return true
	}
	space := 1 << 15
	var at [17]uint16
	for l := 1; l <= 15; l++ {
		space -= int(c.count[l]) << (15 - l)
		at[l+1] = at[l] + c.count[l]
	}
	if space != 0 {
		return false
	}
	c.symbols = slices.Grow(c.symbols[:0], used)[:used]
	for s, l := range lengths {
		if l != 0 {
			c.symbols[at[l]] = uint16(s)
			at[l]++
		}
	}
	clear(c.table[:])
	next, i := 0, 0 // the code, highest bit first
	for l := 1; l <= direct; l++ {
		for range c.count[l] {
			rev := 0
			for b := range l {
				rev |= next >> b & 1 << (l - 1 - b)
			}
			e := c.symbols[i]<<4 | uint16(l)
			for ; rev < 1<<direct; rev += 1 << l {
				c.table[rev] = e
			}
			next++
			i++
		}
		next <<= 1
	}
	return true
}

func (c *code) read(r *reader) int {
	if r.n < 15 {
		r.fill()
	}
	e := c.table[r.bits&(1<<direct-1)]
	if e != 0 || c.only {
		r.drop(uint(e & 15))
		return int(e >> 4)
	}
	next, first, at := 0, 0, 0
	for l := 1; l <= 15; l++ {
		next |= int(r.bits >> (l - 1) & 1)
		n := int(c.count[l])
		if next-first < n {
			r.drop(uint(l))
			return int(c.symbols[at+next-first])
		}
		at += n
		first = (first + n) << 1
		next <<= 1
	}
	return 0 // a complete code has no others
}

type decoder struct {
	r       reader
	max     int
	lengths [16 + 15<<3 + 48<<3 + 704]uint8 // more than any alphabet has
	meta    code                            // of the lengths of a code
	zeros   code                            // of a context map
	types   [3]code
	counts  [3]code
	trees   [3][]code
	maps    [2][]uint8
}

// Decode decompresses data, up to max bytes.
func Decode(data []byte, max int) ([]byte, error) {
	d := &decoder{r: reader{in: data}, max: max}
	return d.decode()
}

func (d *decoder) decode() ([]byte, error) {
	r := &d.r
	window := 16
	if r.read(1) != 0 {
		if n := r.read(3); n != 0 {
			window = 17 + int(n)
		} else if n = r.read(3); n == 1 {
			return nil, errDamaged
		} else if n != 0 {
			window = 8 + int(n)
		} else {
			window = 17
		}
	}
	window = 1<<window - 16
	var out []byte
	last := [4]int{4, 11, 15, 16} // distances, the last one first
	for {
		final := r.read(1) != 0
		if final && r.read(1) != 0 {
			break
		}
		size := 0
		if n := int(r.read(2)) + 4; n == 7 {
			// Not data but something to skip.
			if final || r.read(1) != 0 {
				return nil, errDamaged
			}
			n = int(r.read(2))
			for i := range n {
				b := int(r.read(8))
				if i > 0 && i == n-1 && b == 0 {
					return nil, errDamaged
				}
				size |= b << (8 * i)
			}
			if n > 0 {
				size++
			}
			if !r.align() || r.bytes(size) == nil {
				return nil, errDamaged
			}
			continue
		} else {
			for i := range n {
				b := int(r.read(4))
				if i > 3 && i == n-1 && b == 0 {
					return nil, errDamaged
				}
				size |= b << (4 * i)
			}
			size++
		}
		if r.ended() {
			return nil, errDamaged
		}
		if size > d.max-len(out) {
			return nil, errLarge
		}
		if !final && r.read(1) != 0 {
			b := []byte(nil)
			if r.align() {
				b = r.bytes(size)
			}
			if b == nil {
				return nil, errDamaged
			}
			out = append(out, b...)
			continue
		}
		var err error
		if out, err = d.block(out, len(out)+size, window, &last); err != nil {
			return nil, err
		}
		if final {
			break
		}
	}
	if !r.align() || r.ended() {
		return nil, errDamaged
	}
	return out, nil
}

// bytes returns the next bytes, with the reader at the start of one, or nil if
// there are fewer.
func (r *reader) bytes(n int) []byte {
	// Give back what was read ahead. Behind the end there is nothing.
	if r.over > r.n {
		return nil
	}
	back := int(r.n-r.over) / 8
	if len(r.in)+back < n {
		return nil
	}
	out := make([]byte, 0, n)
	for len(out) < n && back > 0 {
		out = append(out, byte(r.read(8)))
		back--
	}
	if len(out) == n {
		return out
	}
	r.bits, r.n, r.over = 0, 0, 0
	n -= len(out)
	out = append(out, r.in[:n]...)
	r.in = r.in[n:]
	return out
}

// number reads a number from 1 to 256.
func (r *reader) number() int {
	if r.read(1) == 0 {
		return 1
	}
	n := uint(r.read(3))
	return 1 + 1<<n + int(r.read(n))
}

var lengthOrder = [18]uint8{1, 2, 3, 4, 0, 5, 17, 6, 16, 7, 8, 9, 10, 11, 12, 13, 14, 15}

// code reads a prefix code for an alphabet.
func (d *decoder) code(c *code, alphabet int) bool {
	r := &d.r
	skip := int(r.read(2))
	if skip == 1 {
		bits := uint(0)
		for 1<<bits < alphabet {
			bits++
		}
		n := int(r.read(2)) + 1
		var s [4]int
		for i := range n {
			if s[i] = int(r.read(bits)); s[i] >= alphabet || slices.Contains(s[:i], s[i]) {
				return false
			}
		}
		lengths := d.lengths[:alphabet]
		clear(lengths)
		shape := [5][4]uint8{1: {1}, 2: {1, 1}, 3: {1, 2, 2}, 4: {2, 2, 2, 2}}[n]
		if n == 4 && r.read(1) != 0 {
			shape = [4]uint8{1, 2, 3, 3}
		}
		for i := range n {
			lengths[s[i]] = shape[i]
		}
		return c.make(lengths)
	}
	var lens [18]uint8
	space, used := 32, 0
	for _, s := range lengthOrder[skip:] {
		if space <= 0 {
			break
		}
		if r.n < 4 {
			r.fill()
		}
		b := r.bits & 15
		r.drop(uint([16]uint8{2, 2, 2, 3, 2, 2, 2, 4, 2, 2, 2, 3, 2, 2, 2, 4}[b]))
		if l := [16]uint8{0, 4, 3, 2, 0, 4, 3, 1, 0, 4, 3, 2, 0, 4, 3, 5}[b]; l != 0 {
			lens[s] = l
			space -= 32 >> l
			used++
		}
	}
	if used == 0 || used > 1 && space != 0 || !d.meta.make(lens[:]) {
		return false
	}
	lengths := d.lengths[:alphabet]
	clear(lengths)
	space = 1 << 15
	prev, repeated, run := uint8(8), 0, 0
	for i := 0; i < alphabet && space > 0; {
		s := d.meta.read(r)
		if s < 16 {
			lengths[i] = uint8(s)
			i++
			if repeated = 0; s != 0 {
				prev = uint8(s)
				space -= 1 << (15 - s)
			}
			continue
		}
		bits, l := 2, prev
		if s == 17 {
			bits, l = 3, 0
		}
		if repeated != s {
			repeated, run = s, 0
		}
		old := run
		if run > 0 {
			run = (run - 2) << bits
		}
		run += int(r.read(uint(bits))) + 3
		n := run - old
		if n > alphabet-i {
			return false
		}
		if l != 0 {
			for k := range n {
				lengths[i+k] = l
			}
			space -= n << (15 - l)
		}
		i += n
	}
	return space == 0 && !r.ended() && c.make(lengths)
}

// contextMap reads which of the codes to use in each context.
func (d *decoder) contextMap(m []uint8, trees int) bool {
	r := &d.r
	zeros := 0
	if r.read(1) != 0 {
		zeros = int(r.read(4)) + 1
	}
	c := &d.zeros
	if !d.code(c, trees+zeros) {
		return false
	}
	for i := 0; i < len(m); {
		switch s := c.read(r); {
		case s == 0:
			m[i] = 0
			i++
		case s <= zeros:
			n := 1<<s + int(r.read(uint(s)))
			if n > len(m)-i {
				return false
			}
			clear(m[i : i+n])
			i += n
		default:
			m[i] = uint8(s - zeros)
			i++
		}
	}
	if r.read(1) != 0 {
		var order [256]uint8
		for i := range order {
			order[i] = uint8(i)
		}
		for i, k := range m {
			v := order[k]
			copy(order[1:int(k)+1], order[:k])
			order[0] = v
			m[i] = v
		}
	}
	return !r.ended()
}

// kind is the state of the blocks of one kind: of literals, of commands or of
// distances.
type kind struct {
	n          int // of types
	typ, other int // now and before
	left       int
}

// next begins the next block.
func (d *decoder) next(k *kind, i int) {
	if k.n < 2 {
		k.left = 1 << 30
		return
	}
	t := d.types[i].read(&d.r)
	switch t {
	case 0:
		t = k.other
	case 1:
		if t = k.typ + 1; t == k.n {
			t = 0
		}
	default:
		t -= 2
	}
	k.other, k.typ = k.typ, t
	k.left = d.r.more(blockLengths[d.counts[i].read(&d.r)])
}

// block decodes a part of the data, up to end.
func (d *decoder) block(out []byte, end, window int, last *[4]int) ([]byte, error) {
	r := &d.r
	var kinds [3]kind
	for i := range kinds {
		k := &kinds[i]
		k.other, k.left = 1, 1<<30
		if k.n = r.number(); k.n >= 2 {
			if !d.code(&d.types[i], k.n+2) || !d.code(&d.counts[i], 26) {
				return nil, errDamaged
			}
			k.left = r.more(blockLengths[d.counts[i].read(r)])
		}
	}
	postfix := uint(r.read(2))
	near := int(r.read(4)) << postfix
	var modes [256]uint8
	for i := range kinds[0].n {
		modes[i] = uint8(r.read(2))
	}
	n := [3]int{1, kinds[1].n, 1}
	for i := range d.maps {
		size, of := kinds[0].n<<6, 0
		if i == 1 {
			size, of = kinds[2].n<<2, 2
		}
		d.maps[i] = slices.Grow(d.maps[i][:0], size)[:size]
		clear(d.maps[i])
		if n[of] = r.number(); n[of] >= 2 && !d.contextMap(d.maps[i], n[of]) {
			return nil, errDamaged
		}
	}
	for i, alphabet := range [3]int{256, 704, 16 + near + 48<<postfix} {
		for len(d.trees[i]) < n[i] {
			d.trees[i] = append(d.trees[i], code{})
		}
		for k := range n[i] {
			if !d.code(&d.trees[i][k], alphabet) {
				return nil, errDamaged
			}
		}
	}

	for len(out) < end {
		if r.ended() {
			return nil, errDamaged
		}
		k := &kinds[1]
		if k.left == 0 {
			d.next(k, 1)
		}
		k.left--
		s := d.trees[1][k.typ].read(r)
		insert := r.more(insertLengths[int(insertGroup[s>>6])+s>>3&7])
		size := r.more(copyLengths[int(copyGroup[s>>6])+s&7])
		if insert > end-len(out) {
			return nil, errDamaged
		}
		k = &kinds[0]
		var p1, p2 uint8
		if n := len(out); n > 1 {
			p1, p2 = out[n-1], out[n-2]
		} else if n > 0 {
			p1 = out[0]
		}
		for insert > 0 {
			if k.left == 0 {
				d.next(k, 0)
			}
			n := min(insert, k.left)
			insert -= n
			k.left -= n
			table := &contexts[modes[k.typ]]
			trees := d.maps[0][k.typ<<6:][:64]
			for range n {
				c := uint8(d.trees[0][trees[(table[p1]|table[256+int(p2)])&63]].read(r))
				out = append(out, c)
				p1, p2 = c, p1
			}
			if r.ended() {
				return nil, errDamaged
			}
		}
		if len(out) == end {
			break
		}

		distance, fresh := last[0], false
		if s >= 128 {
			k = &kinds[2]
			if k.left == 0 {
				d.next(k, 2)
			}
			k.left--
			c := d.trees[2][d.maps[1][k.typ<<2+min(size, 5)-2]].read(r)
			distance, fresh = readDistance(r, c, near, postfix, last), c != 0
			if distance <= 0 {
				return nil, errDamaged
			}
		}
		reach := min(window, len(out))
		if distance <= reach {
			if fresh {
				last[3], last[2], last[1], last[0] = last[2], last[1], last[0], distance
			}
			if size > end-len(out) {
				return nil, errDamaged
			}
			for size > 0 { // what is copied can be longer than the distance
				from := out[len(out)-distance:]
				n := min(size, len(from))
				out = append(out, from[:n]...)
				size -= n
			}
			continue
		}
		var ok bool
		if out, ok = word(out, size, distance-reach-1); !ok || len(out) > end {
			return nil, errDamaged
		}
	}
	return out, nil
}

func readDistance(r *reader, c, near int, postfix uint, last *[4]int) int {
	switch {
	case c < 4:
		return last[c]
	case c < 16:
		of, c := last[0], c-4
		if c >= 6 {
			of, c = last[1], c-6
		}
		if n := c/2 + 1; c&1 == 0 {
			return of - n
		} else {
			return of + n
		}
	case c < 16+near:
		return c - 15
	}
	c -= 16 + near
	high, low := c>>postfix, c&(1<<postfix-1)
	bits := uint(1 + high>>1)
	offset := (2+high&1)<<bits - 4
	return (offset+int(r.read(bits)))<<postfix + low + near + 1
}

// word appends word id of the given length from the dictionary.
func word(out []byte, size, id int) ([]byte, bool) {
	if size >= len(wordBits) || wordBits[size] == 0 {
		return out, false
	}
	bits := wordBits[size]
	i := id & (1<<bits - 1)
	if id >>= bits; id >= len(transforms) {
		return out, false
	}
	w := dictionary[wordStart[size]+i*size:][:size]
	t := &transforms[id]
	out = append(out, t.prefix...)
	switch {
	case t.op < upperFirst:
		w = w[:max(size-int(t.op)-omitLast, 0)]
	case t.op > omitFirst:
		w = w[min(int(t.op)-omitFirst, size):]
	}
	at := len(out)
	out = append(out, w...)
	if t.op == upperFirst || t.op == upperAll {
		for b := out[at:]; len(b) > 0; {
			n := 1
			switch {
			case b[0] < 0xc0:
				if b[0] >= 'a' && b[0] <= 'z' {
					b[0] ^= 32
				}
			case b[0] < 0xe0:
				if n = 2; len(b) > 1 {
					b[1] ^= 32
				}
			default:
				if n = 3; len(b) > 2 {
					b[2] ^= 5
				}
			}
			if t.op == upperFirst {
				break
			}
			b = b[min(n, len(b)):]
		}
	}
	return append(out, t.suffix...), true
}
