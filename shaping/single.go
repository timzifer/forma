package shaping

import (
	"slices"

	"github.com/timzifer/forma/font"
)

// Substitute returns the glyph that a feature of a font, such as vert, puts in
// the place of g, or g itself. It is for glyphs that are not text any more, as in
// PDF files, and knows neither script nor neighbours: only substitutions of one
// glyph by one are made, those of the default script or, if it has none, of all
// scripts.
func Substitute(f *font.Font, g font.GID, feature string) font.GID {
	if len(feature) != 4 {
		return g
	}
	t := &layoutOf(f).gsub
	want := tag(feature)
	var lookups []int
	collect := func(i int) {
		if n := t.feature(language(t.d.At16(4).At16(6+6*i), nil), want); n != none {
			t.featureLookups(n, func(l int) { lookups = append(lookups, l) })
		}
	}
	scripts := t.d.At16(4)
	if i := find(scripts, 0, tag("DFLT")); i >= 0 {
		collect(i)
	}
	if len(lookups) == 0 {
		for i := range scripts.Count(0, 2, 6) {
			collect(i)
		}
	}
	slices.Sort(lookups)
	for _, n := range slices.Compact(lookups) {
		l := t.lookup(n)
		for k := range l.subs {
			s := &l.subs[k]
			if s.kind != subSingle {
				continue
			}
			i := s.cov.index(g)
			if i < 0 {
				continue
			}
			if s.format == 1 {
				g += font.GID(s.at)
			} else if i < s.n {
				g = font.GID(s.d.U16(6 + 2*i))
			}
			break
		}
	}
	return g
}
