package segment

import (
	"encoding/binary"
	"errors"
	"iter"
	"strings"
	"unicode/utf8"
)

// A Dictionary knows the words of a script that is written without spaces
// between them. The packages below forma/words have some.
type Dictionary struct {
	base               rune // of the 256 characters it knows
	in, begin, end, no marks
	arcs               string
	roots              [256]uint32 // the arcs of the first character
	thai               bool
}

// marks is a set of characters, counted from the base.
type marks [4]uint64

func (m *marks) has(c byte) bool { return m[c>>6]&(1<<(c&63)) != 0 }

// An arc of the automaton has the character in 8 bits, whether a word ends with it,
// whether it is the last arc of its node, and the first arc of the next node.
const (
	arcFinal = 1 << 8
	arcLast  = 1 << 9
	arcNext  = 10
)

var errDictionary = errors.New("segment: not a dictionary")

const dictionaryHead = 8 + 4*32

// NewDictionary reads a dictionary made by forma/words/gen.
func NewDictionary(data string) (*Dictionary, error) {
	if len(data) < dictionaryHead+4 || len(data)%4 != 0 || !strings.HasPrefix(data, "fwd1") {
		return nil, errDictionary
	}
	head := []byte(data[:dictionaryHead])
	d := &Dictionary{base: rune(binary.LittleEndian.Uint32(head[4:])), arcs: data[dictionaryHead:]}
	if d.base < 0x800 || d.base > 0xD700 {
		return nil, errDictionary // characters are three bytes long
	}
	for i, m := range [...]*marks{&d.in, &d.begin, &d.end, &d.no} {
		for k := range m {
			m[k] = binary.LittleEndian.Uint64(head[8+32*i+8*k:])
		}
	}
	d.thai = d.base == 0x0E00
	for i := 0; i < len(d.arcs)/4; i++ {
		a := d.arc(i)
		d.roots[byte(a)] = a
		if a&arcLast != 0 {
			break
		}
	}
	return d, nil
}

// MustDictionary is NewDictionary for data that is part of the program.
func MustDictionary(data string) *Dictionary {
	d, err := NewDictionary(data)
	if err != nil {
		panic(err)
	}
	return d
}

func (d *Dictionary) arc(i int) uint32 {
	b := d.arcs[4*i:]
	_ = b[3]
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

// Knows reports whether a character belongs to the words of the script.
func (d *Dictionary) Knows(r rune) bool {
	return uint32(r-d.base) < 256 && d.in.has(byte(r-d.base))
}

// Words goes through the words, sorted by their characters.
func (d *Dictionary) Words() iter.Seq[string] {
	return func(yield func(string) bool) {
		var walk func(word []byte, i int) bool
		walk = func(word []byte, i int) bool {
			for ; 4*i < len(d.arcs) && len(word) < 3*255; i++ {
				a := d.arc(i)
				w := utf8.AppendRune(word, d.base+rune(a&0xFF))
				if a&arcFinal != 0 && !yield(string(w)) {
					return false
				}
				if next := int(a >> arcNext); next != 0 && !walk(w, next) {
					return false
				}
				if a&arcLast != 0 {
					break
				}
			}
			return true
		}
		walk(nil, 0)
	}
}

const maxWords = 20 // that begin at a place

// A place is where a word may begin, with the words that do.
type place struct {
	at     int // -1 if none was looked at
	n      int
	prefix int // how many characters were looked at
	mark   int // the word that is liked best
	now    int // the word that is being looked at
	length [maxWords]uint8
}

// words finds the words of t that begin at i, and returns how many there are and
// where the longest ends.
func (d *Dictionary) words(p *place, t []byte, i int) (n, end int) {
	if p.at != i {
		p.at, p.n, p.prefix = i, 0, 0
		var a uint32
		for k := i; k < len(t); k++ {
			c := t[k]
			p.prefix++
			if k == i {
				if a = d.roots[c]; a == 0 {
					break
				}
			} else {
				next := int(a >> arcNext)
				if next == 0 || 4*next >= len(d.arcs) {
					break
				}
				found := false
				for a = d.arc(next); ; a = d.arc(next) {
					if byte(a) == c {
						found = true
						break
					}
					if next++; a&arcLast != 0 || byte(a) > c || 4*next >= len(d.arcs) {
						break
					}
				}
				if !found {
					break
				}
			}
			if a&arcFinal != 0 && p.n < maxWords && k-i < 255 {
				p.length[p.n] = uint8(k - i + 1)
				p.n++
			}
		}
	}
	p.now = p.n - 1
	p.mark = p.now
	if p.n > 0 {
		return p.n, i + int(p.length[p.n-1])
	}
	return 0, i
}

// shorter goes on to the next shorter word.
func (p *place) shorter() (end int, ok bool) {
	if p.now <= 0 {
		return 0, false
	}
	p.now--
	return p.at + int(p.length[p.now]), true
}

const (
	shortWord = 3 // a word of fewer characters can get what follows it and is none
	fewWords  = 3 // what shares fewer characters with a word is none
)

// divide calls found for the places in t where a word begins, but for the first.
//
// It takes the longest word that is followed by two others, or else by one.
// What is no word is added to the short one before it, up to the next word. The
// algorithm is that of ICU (dictbe.cpp), so that the results are the same.
func (d *Dictionary) divide(t []byte, found func(int)) {
	if len(t) < 4 || d.thai && len(t) == 4 {
		return // too short for two words
	}
	places := [3]place{{at: -1}, {at: -1}, {at: -1}}
	at := func(i int) *place { return &places[i%3] }
	word := 0
	for start := 0; start < len(t); {
		n, end := d.words(at(word), t, start)
		if n > 1 && end < len(t) {
		search:
			for first := end; ; {
				if n, second := d.words(at(word+1), t, first); n > 0 {
					at(word).mark = at(word).now
					if second >= len(t) {
						break
					}
					for {
						if n, _ := d.words(at(word+2), t, second); n > 0 {
							at(word).mark = at(word).now
							break search
						}
						var ok bool
						if second, ok = at(word + 1).shorter(); !ok {
							break
						}
					}
				}
				var ok bool
				if first, ok = at(word).shorter(); !ok {
					break
				}
			}
		}
		length := 0
		if n > 0 {
			length = int(at(word).length[at(word).mark])
			word++
		}
		end = start + length

		if end < len(t) && length < shortWord {
			if n, _ := d.words(at(word), t, end); n == 0 && (length == 0 || at(word).prefix < fewWords) {
				// To the next place where a word can begin and does.
				for end++; end < len(t); end++ {
					if d.end.has(t[end-1]) && d.begin.has(t[end]) {
						if n, _ := d.words(at(word+1), t, end); n > 0 {
							break
						}
					}
				}
				if length == 0 {
					word++
				}
			}
		}
		for end < len(t) && d.no.has(t[end]) {
			end++
		}
		if d.thai && end < len(t) {
			end = d.suffix(at(word), t, end)
		}
		if end < len(t) {
			found(end)
		}
		start = end
	}
}

// The signs for what is left out and for what is repeated, which belong to the
// word before them.
const (
	paiyannoi = 0x2F
	maiyamok  = 0x46
)

func (d *Dictionary) suffix(p *place, t []byte, end int) int {
	if c := t[end]; c != paiyannoi && c != maiyamok {
		return end
	}
	if n, _ := d.words(p, t, end); n > 0 {
		return end
	}
	if before := t[end-1]; t[end] == paiyannoi && before != paiyannoi && before != maiyamok {
		if end++; end == len(t) {
			return end
		}
	}
	if t[end] == maiyamok && t[end-1] != maiyamok {
		end++
	}
	return end
}

// dictionaries sets the breaks between words that only a dictionary knows, for
// words and for lines.
func (g *Segmenter) dictionaries(dst []Break, s string) {
	var d *Dictionary
	start, joined := 0, -1 // of the run, and where one ended with a joiner behind it
	run := g.run[:0]
	flush := func(end int) {
		if len(run) == 0 {
			return
		}
		for i := start + 3; i < end; i += 3 {
			dst[i] &^= Word
		}
		if joined == start {
			dst[start] &^= Word
		}
		d.divide(run, func(i int) {
			// Never within what people see as one character.
			if at := start + 3*i; dst[at]&Grapheme != 0 {
				dst[at] |= Word | Line
			}
		})
		run = run[:0]
	}
	for i := 0; i < len(s); {
		if s[i] < 0xE0 { // the scripts are all further up
			flush(i)
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if len(run) > 0 && !d.Knows(r) {
			flush(i)
			if r == 0x200C || r == 0x200D {
				joined = i + size
			}
		}
		if len(run) == 0 {
			d = nil
			for _, x := range g.Dictionaries {
				// A mark here belongs to what is before the run.
				if x != nil && x.Knows(r) && !x.no.has(byte(r-x.base)) {
					d, start = x, i
					break
				}
			}
		}
		if d != nil && size == 3 {
			run = append(run, byte(r-d.base))
		}
		i += size
	}
	flush(len(s))
	g.run = run
}
