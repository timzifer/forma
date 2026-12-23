package conformance

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/timzifer/forma/font"
)

// TestSubsetTrueType checks that glyphs look the same in a subset, in all fonts
// with TrueType outlines, and for variable ones at the ends of their axes. It
// is compared with FreeType too that others can read the result.
func TestSubsetTrueType(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var paths []string
	fonts, glyphs := 0, 0
	for i, path := range allFonts(t) {
		if s, err := os.Stat(path); err != nil || s.Size() > 4<<20 {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		base, err := font.Parse(data)
		if err != nil || len(base.Table("glyf")) == 0 {
			continue
		}
		all := []*font.Font{base}
		if axes := base.Axes(); len(axes) > 0 {
			var lo, hi []font.Variation
			for _, a := range axes {
				lo = append(lo, font.Variation{Tag: a.Tag, Value: a.Min})
				hi = append(hi, font.Variation{Tag: a.Tag, Value: a.Max})
			}
			all = append(all, base.Instance(lo...), base.Instance(hi...))
		}
		for k, f := range all {
			var keep []font.GID
			for g := 0; g < f.NumGlyphs() && len(keep) < 60; g += 1 + f.NumGlyphs()/60 {
				keep = append(keep, font.GID(g))
			}
			sub, to, err := f.SubsetTrueType(keep)
			if err != nil {
				t.Errorf("%s: %v", path, err)
				continue
			}
			s, err := font.Parse(sub)
			if err != nil {
				t.Errorf("%s: %v", path, err)
				continue
			}
			fonts++
			var a, b font.Outline
			for _, g := range keep {
				f.Outline(&a, g)
				s.Outline(&b, to[g])
				if f.Advance(g) != s.Advance(to[g]) {
					t.Errorf("%s %d: glyph %d is %d wide, want %d", path, k, g, s.Advance(to[g]), f.Advance(g))
				}
				same := len(a.Points) == len(b.Points)
				for i := range a.Points {
					// The points of a variable font are rounded.
					same = same && math.Abs(float64(a.Points[i].X-b.Points[i].X)) <= 1 && math.Abs(float64(a.Points[i].Y-b.Points[i].Y)) <= 1
					same = same && (k > 0 || a.Points[i] == b.Points[i])
				}
				if !same {
					t.Errorf("%s %d: glyph %d differs", path, k, g)
				}
				glyphs++
			}
			if i%10 == 0 {
				name := filepath.Join(dir, strconv.Itoa(i)+"-"+strconv.Itoa(k)+".ttf")
				if err := os.WriteFile(name, sub, 0o644); err != nil {
					t.Fatal(err)
				}
				paths = append(paths, name)
			}
		}
	}
	t.Log(fonts, "fonts,", glyphs, "glyphs")
	for i, ref := range freeType(t, paths) {
		if ref == nil {
			t.Errorf("%s: FreeType cannot read it", paths[i])
			continue
		}
		for g, x := range ref.glyphs {
			if x == nil {
				t.Errorf("%s: FreeType cannot read glyph %d", paths[i], g)
			}
		}
	}
}
