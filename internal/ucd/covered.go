package ucd

import (
	"strings"
	"unicode/utf8"
)

// Covered reports whether a font that has some characters can show one as people
// see it, which can be several in Unicode. See forma.Covers.
func Covered(has func(rune) bool, character string) bool {
	last := rune(0)
	for _, r := range character {
		if !has(r) {
			p := Lookup(r)
			if p.Flags&(Ignorable|VariationSelector) != 0 || p.Category == Cc {
				continue
			}
			ok := false
			if x, composes := Compose(last, r); last != 0 && composes {
				ok = has(x)
				r = x
			}
			if !ok {
				a, b, splits := Decompose(r)
				ok = splits && has(a) && (b == 0 || has(b))
			}
			if !ok {
				return false
			}
		}
		last = r
	}
	return true
}

// IsPicture reports whether a character as people see it wants a font with
// colours, by itself or because a variation selector says so.
func IsPicture(character string) bool {
	r, n := utf8.DecodeRuneInString(character)
	p := Lookup(r)
	if p.Flags&(Pictographic|EmojiPresentation) != 0 || r < 0x80 {
		if strings.Contains(character, "\uFE0F") {
			return true
		}
		if strings.HasPrefix(character[n:], "\uFE0E") {
			return false
		}
	}
	return p.Flags&EmojiPresentation != 0
}
