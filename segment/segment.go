// Package segment finds the boundaries of graphemes and words and the places
// where a line may break, by the rules of UAX #29 and UAX #14.
package segment

import (
	"unicode/utf8"

	"github.com/timzifer/forma/internal/ucd"
)

// Break says what begins at a position in a text.
type Break uint8

const (
	// Grapheme is set where a character begins, as people see it. A caret
	// stands only here.
	Grapheme Break = 1 << iota
	// Word is set between words, spaces and punctuation.
	Word
	// Line is set where a line may break.
	Line
	// Must is set where a line must break: after a line feed and its like.
	Must
)

// A Segmenter finds boundaries. The zero value is ready to use. It keeps its
// memory for the next text and must not be used by several goroutines at once.
type Segmenter struct {
	// Dictionaries find the words of scripts that have no spaces between them.
	// Without one for a script, a line breaks nowhere within its text.
	Dictionaries []*Dictionary

	units []unit
	run   []byte
}

// A unit is a character, or a character with the marks that a rule ignores.
type unit struct {
	at    int32
	class uint8
	flags uint8
}

const (
	eastAsian  uint8 = 1 << iota
	dotted           // U+25CC
	unassigned       // Extended_Pictographic and not assigned
	joins            // ends with a zero width joiner
	pictographic
)

// Breaks returns the boundaries in s: one Break for each byte, for the position
// in front of it, and one for the end of s. It appends them to dst[:0]. Broken
// UTF-8 counts as one U+FFFD for each byte.
func (g *Segmenter) Breaks(dst []Break, s string) []Break {
	n := len(s) + 1
	if cap(dst) < n {
		dst = make([]Break, n, n+n/4)
	}
	dst = dst[:n]
	clear(dst)
	g.graphemes(dst, s)
	g.words(dst, s)
	g.lines(dst, s)
	if len(g.Dictionaries) > 0 && len(s) > 0 {
		g.dictionaries(dst, s)
	}
	return dst
}

// NextGrapheme returns the length of the first grapheme of s in bytes.
func NextGrapheme(s string) int {
	if len(s) > 1 && s[0] >= ' ' && s[0] < 0x7F && s[1] < 0x80 {
		return 1
	}
	var st graphemes
	for i, r := range s {
		if st.boundary(ucd.Lookup(r)) && i > 0 {
			return i
		}
	}
	return len(s)
}

func (g *Segmenter) graphemes(dst []Break, s string) {
	var st graphemes
	for i := 0; i < len(s); {
		// Between printable ASCII there always is one.
		if s[i]-' ' < 0x5F && i > 0 && s[i-1]-' ' < 0x5F {
			dst[i] |= Grapheme
			i++
			st.prev, st.conjunct, st.emoji = ucd.GBOther, false, 0
			continue
		}
		r, size := rune(s[i]), 1
		if r >= utf8.RuneSelf {
			r, size = utf8.DecodeRuneInString(s[i:])
		}
		if st.boundary(ucd.Lookup(r)) {
			dst[i] |= Grapheme
		}
		i += size
	}
	dst[len(s)] |= Grapheme
	dst[0] |= Grapheme
}

// graphemes is the state of the rules for graphemes after some characters.
type graphemes struct {
	prev     ucd.Grapheme
	started  bool
	odd      bool  // an odd number of regional indicators
	conjunct bool  // after a linker
	emoji    uint8 // 1 after a pictograph, 2 after a pictograph and a joiner
}

// boundary reports whether there is a boundary in front of the next character.
func (g *graphemes) boundary(p *ucd.Props) bool {
	a, b := g.prev, p.Grapheme
	brk := true
	switch {
	case !g.started: // GB1
	case a == ucd.GBCR && b == ucd.GBLF: // GB3
		brk = false
	case a == ucd.GBControl || a == ucd.GBCR || a == ucd.GBLF: // GB4
	case b == ucd.GBControl || b == ucd.GBCR || b == ucd.GBLF: // GB5
	case b == ucd.GBExtend || b == ucd.GBZWJ || b == ucd.GBSpacingMark || a == ucd.GBPrepend: // GB9
		brk = false
	case a == ucd.GBOther && b == ucd.GBOther && !g.conjunct && g.emoji != 2:
	case a == ucd.GBL && (b == ucd.GBL || b == ucd.GBV || b == ucd.GBLV || b == ucd.GBLVT): // GB6
		brk = false
	case (a == ucd.GBLV || a == ucd.GBV) && (b == ucd.GBV || b == ucd.GBT): // GB7
		brk = false
	case (a == ucd.GBLVT || a == ucd.GBT) && b == ucd.GBT: // GB8
		brk = false
	case g.conjunct && p.Flags&ucd.Consonant != 0: // GB9c
		brk = false
	case g.emoji == 2 && p.Flags&ucd.Pictographic != 0: // GB11
		brk = false
	case a == ucd.GBRegionalIndicator && b == ucd.GBRegionalIndicator && g.odd: // GB12
		brk = false
	}
	g.started, g.prev = true, b
	g.odd = b == ucd.GBRegionalIndicator && !g.odd
	g.conjunct = p.Flags&ucd.Linker != 0 || g.conjunct && p.Flags&ucd.ConjunctExtend != 0
	switch {
	case p.Flags&ucd.Pictographic != 0:
		g.emoji = 1
	case b == ucd.GBZWJ && g.emoji == 1:
		g.emoji = 2
	case b != ucd.GBExtend || g.emoji == 2:
		g.emoji = 0
	}
	return brk
}

func (g *Segmenter) words(dst []Break, s string) {
	u := g.units[:0]
	for i, r := range s {
		var p *ucd.Props
		if r < utf8.RuneSelf {
			p = ucd.Lookup(r & 0x7F)
		} else {
			p = ucd.Lookup(r)
		}
		c := p.Word
		if (c == ucd.WBExtend || c == ucd.WBFormat || c == ucd.WBZWJ) && len(u) > 0 {
			// WB4
			l := &u[len(u)-1]
			if k := ucd.Word(l.class); k != ucd.WBCR && k != ucd.WBLF && k != ucd.WBNewline {
				if l.flags &^= joins; c == ucd.WBZWJ {
					l.flags |= joins
				}
				// WB3d wants its spaces side by side.
				if k == ucd.WBWSegSpace {
					l.class = uint8(ucd.WBOther)
				}
				continue
			}
		}
		x := unit{at: int32(i), class: uint8(c)}
		if p.Flags&ucd.Pictographic != 0 {
			x.flags |= pictographic
		}
		if c == ucd.WBZWJ {
			x.flags |= joins
		}
		u = append(u, x)
	}
	g.units = u

	dst[0] |= Word
	dst[len(s)] |= Word
	class := func(i int) ucd.Word {
		if i < 0 || i >= len(u) {
			return ucd.WBOther
		}
		return ucd.Word(u[i].class)
	}
	odd := false
	for i := 1; i < len(u); i++ {
		a, b := ucd.Word(u[i-1].class), ucd.Word(u[i].class)
		odd = a == ucd.WBRegionalIndicator && !odd
		join := false
		switch {
		case a == b && a == ucd.WBALetter:
			join = true
		case a == ucd.WBCR && b == ucd.WBLF: // WB3
			join = true
		case newline(a) || newline(b): // WB3a, WB3b
		case u[i-1].flags&joins != 0 && u[i].flags&pictographic != 0: // WB3c
			join = true
		case a == ucd.WBWSegSpace && b == ucd.WBWSegSpace: // WB3d
			join = true
		case letter(a) && letter(b): // WB5
			join = true
		case letter(a) && (midLetter(b)) && letter(class(i+1)): // WB6
			join = true
		case midLetter(a) && letter(b) && letter(class(i-2)): // WB7
			join = true
		case a == ucd.WBHebrewLetter && b == ucd.WBSingleQuote: // WB7a
			join = true
		case a == ucd.WBHebrewLetter && b == ucd.WBDoubleQuote && class(i+1) == ucd.WBHebrewLetter: // WB7b
			join = true
		case a == ucd.WBDoubleQuote && b == ucd.WBHebrewLetter && class(i-2) == ucd.WBHebrewLetter: // WB7c
			join = true
		case (a == ucd.WBNumeric || letter(a)) && b == ucd.WBNumeric: // WB8, WB9
			join = true
		case a == ucd.WBNumeric && letter(b): // WB10
			join = true
		case midNumber(a) && b == ucd.WBNumeric && class(i-2) == ucd.WBNumeric: // WB11
			join = true
		case a == ucd.WBNumeric && midNumber(b) && class(i+1) == ucd.WBNumeric: // WB12
			join = true
		case a == ucd.WBKatakana && b == ucd.WBKatakana: // WB13
			join = true
		case (letter(a) || a == ucd.WBNumeric || a == ucd.WBKatakana || a == ucd.WBExtendNumLet) && b == ucd.WBExtendNumLet: // WB13a
			join = true
		case a == ucd.WBExtendNumLet && (letter(b) || b == ucd.WBNumeric || b == ucd.WBKatakana): // WB13b
			join = true
		case a == ucd.WBRegionalIndicator && b == ucd.WBRegionalIndicator && odd: // WB15
			join = true
		}
		if !join {
			dst[u[i].at] |= Word
		}
	}
}

func newline(c ucd.Word) bool { return c == ucd.WBCR || c == ucd.WBLF || c == ucd.WBNewline }
func letter(c ucd.Word) bool  { return c == ucd.WBALetter || c == ucd.WBHebrewLetter }
func midLetter(c ucd.Word) bool {
	return c == ucd.WBMidLetter || c == ucd.WBMidNumLet || c == ucd.WBSingleQuote
}
func midNumber(c ucd.Word) bool {
	return c == ucd.WBMidNum || c == ucd.WBMidNumLet || c == ucd.WBSingleQuote
}

// IsWord reports whether s has a letter, a digit or a picture, so that it is
// not only space and punctuation.
func IsWord(s string) bool {
	for _, r := range s {
		p := ucd.Lookup(r)
		switch p.Category {
		case ucd.Lu, ucd.Ll, ucd.Lt, ucd.Lm, ucd.Lo, ucd.Nd, ucd.Nl, ucd.No:
			return true
		}
		if p.Flags&ucd.EmojiPresentation != 0 {
			return true
		}
	}
	return false
}
