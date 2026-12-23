// Package ucd holds the properties of Unicode characters that the text layout
// needs. One lookup returns all of them.
package ucd

import "sort"

//go:generate go run ./gen

type (
	// Category is a General_Category.
	Category uint8
	// Script is a script.
	Script uint8
	// Bidi is a Bidi_Class.
	Bidi uint8
	// Grapheme is a Grapheme_Cluster_Break.
	Grapheme uint8
	// Word is a Word_Break.
	Word uint8
	// Line is a Line_Break after rule LB1, with QU split by category.
	Line uint8
	// Joining is a Joining_Type, with the groups of Syriac that have forms of
	// their own.
	Joining uint8
	// Flags are binary properties.
	Flags uint16
)

// Props are the properties of a character.
type Props struct {
	Category Category
	Class    uint8 // Canonical_Combining_Class
	Script   Script
	Bidi     Bidi
	Grapheme Grapheme
	Word     Word
	Line     Line
	Joining  Joining
	Flags    Flags
}

// Lookup returns the properties of r. What it returns must not be changed.
func Lookup(r rune) *Props { return &records[Index(r)] }

// Index returns the number of the properties of r, for At.
func Index(r rune) uint16 {
	if uint32(r) > 0x10FFFF {
		r = 0x10FFFF
	}
	return propsBlocks[int(propsIndex[uint32(r)>>7])<<7|int(r&127)]
}

// At returns the properties with a number.
func At(i uint16) *Props { return &records[i] }

// Mark reports whether the category is that of a combining mark.
func (c Category) Mark() bool { return c == Mn || c == Mc || c == Me }

// Tag returns the ISO 15924 code of a script.
func (s Script) Tag() string {
	if int(s) < len(scriptTags) {
		return scriptTags[s]
	}
	return "Zzzz"
}

// ScriptByTag returns the script with an ISO 15924 code.
func ScriptByTag(tag string) (Script, bool) {
	for i, t := range scriptTags {
		if t == tag {
			return Script(i), true
		}
	}
	return Unknown, false
}

type extension struct {
	lo, hi rune
	list   string
}

// Uses reports whether text of script s uses the character r, which belongs to
// several scripts.
func Uses(r rune, s Script) bool {
	list := Extensions(r)
	for i := range len(list) {
		if Script(list[i]) == s {
			return true
		}
	}
	return false
}

// Extensions returns the scripts that use r, one in each byte, if they are
// known to be a few.
func Extensions(r rune) string {
	lo, hi := 0, len(extensions)
	for lo < hi {
		m := int(uint(lo+hi) >> 1)
		if extensions[m].hi < r {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo < len(extensions) && extensions[lo].lo <= r {
		return extensions[lo].list
	}
	return ""
}

const (
	hangulS, hangulL, hangulV, hangulT = 0xAC00, 0x1100, 0x1161, 0x11A7
	hangulLs, hangulVs, hangulTs       = 19, 21, 28
)

// Decompose returns the canonical decomposition of r into two characters; b is
// zero if it is a single one.
func Decompose(r rune) (a, b rune, ok bool) {
	if s := r - hangulS; s >= 0 && s < hangulLs*hangulVs*hangulTs {
		if t := s % hangulTs; t != 0 {
			return r - t, hangulT + t, true
		}
		return hangulL + s/(hangulVs*hangulTs), hangulV + s%(hangulVs*hangulTs)/hangulTs, true
	}
	i := sort.Search(len(decompositions), func(i int) bool { return decompositions[i][0] >= r })
	if i < len(decompositions) && decompositions[i][0] == r {
		return decompositions[i][1], decompositions[i][2], true
	}
	return 0, 0, false
}

// Compose returns the canonical composition of a and b.
func Compose(a, b rune) (rune, bool) {
	if l := a - hangulL; l >= 0 && l < hangulLs {
		if v := b - hangulV; v >= 0 && v < hangulVs {
			return hangulS + (l*hangulVs+v)*hangulTs, true
		}
	}
	if s := a - hangulS; s >= 0 && s < hangulLs*hangulVs*hangulTs && s%hangulTs == 0 {
		if t := b - hangulT; t > 0 && t < hangulTs {
			return a + t, true
		}
	}
	i := sort.Search(len(compositions), func(i int) bool {
		c := &compositions[i]
		return c[0] > a || c[0] == a && c[1] >= b
	})
	if i < len(compositions) && compositions[i][0] == a && compositions[i][1] == b {
		return compositions[i][2], true
	}
	return 0, false
}

func pair(t [][2]rune, r rune) (rune, bool) {
	i := sort.Search(len(t), func(i int) bool { return t[i][0] >= r })
	if i < len(t) && t[i][0] == r {
		return t[i][1], true
	}
	return 0, false
}

// Mirror returns the character that looks like r in a mirror.
func Mirror(r rune) (rune, bool) { return pair(mirrors[:], r) }

// Bracket returns the other bracket of the pair of r, and whether r closes it.
func Bracket(r rune) (other rune, closes, ok bool) {
	b, ok := pair(brackets[:], r)
	if b < 0 {
		return -b, true, ok
	}
	return b, false, ok
}
