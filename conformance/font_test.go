package conformance

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/timzifer/forma/font"
)

type hbGlyph struct {
	Advance  int       `json:"advance"`
	VAdvance int       `json:"vadvance"`
	VOrigin  []int     `json:"vorigin"`
	Shape    [][]any   `json:"shape"`
	Extents  []float64 `json:"extents"`
}

func shapeOf(o *font.Outline) (out [][]any) {
	i := 0
	for _, op := range o.Ops {
		n := [...]int{1, 1, 2, 3, 0}[op]
		s := []any{"MLQCZ"[op : op+1]}
		for _, p := range o.Points[i : i+n] {
			s = append(s, float64(p.X), float64(p.Y))
		}
		i += n
		out = append(out, s)
	}
	return out
}

// tidy removes what does not change a shape: contours of one point, and lines
// that lead back to where a contour began.
func tidy(s [][]any) (out [][]any) {
	start := 0
	for _, x := range s {
		if x[0] == "M" {
			start = len(out)
		}
		if x[0] == "Z" {
			for l := len(out) - 1; l > start && out[l][0] == "L" && same(out[l][1:], out[start][1:], 0.01); l-- {
				out = out[:l]

			}
			if len(out) <= start+1 {
				out = out[:start]
				continue
			}
		}
		out = append(out, x)
	}
	return out
}

func same(a, b []any, eps float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, ok := a[i].(float64)
		y, ok2 := b[i].(float64)
		if !ok || !ok2 {
			if a[i] != b[i] {
				return false
			}
		} else if math.Abs(x-y) > eps {
			return false
		}
	}
	return true
}

// TestGlyphs compares outlines, widths and characters with HarfBuzz.
func TestGlyphs(t *testing.T) {
	o := theOracle(t)
	for _, path := range allFonts(t) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			base, err := font.Parse(data)
			if err != nil {
				t.Skip(err)
			}
			positions := []map[string]float32{nil}
			if ax := base.Axes(); len(ax) > 0 {
				lo, mid := map[string]float32{}, map[string]float32{}
				for i, a := range ax {
					lo[a.Tag] = a.Min
					mid[a.Tag] = a.Default + (a.Max-a.Default)*float32(i+2)/float32(i+5)
				}
				positions = append(positions, lo, mid)
			}
			for _, pos := range positions {
				compareGlyphs(t, o, path, base, pos)
			}
		})
	}
}

func compareGlyphs(t *testing.T, o *oracle, path string, f *font.Font, pos map[string]float32) {
	var vars []font.Variation
	for tag, v := range pos {
		vars = append(vars, font.Variation{Tag: tag, Value: v})
	}
	if pos != nil {
		f = f.Instance(vars...)
	}
	var gids []int
	step := max(f.NumGlyphs()/150, 1)
	for g := 0; g < f.NumGlyphs(); g += step {
		gids = append(gids, g)
	}
	var infos []struct{ Upem, Count int }
	o.ask(t, []question{{"kind": "info", "font": path}}, &infos)
	if infos[0].Count != f.NumGlyphs() || infos[0].Upem != f.UnitsPerEm() {
		t.Errorf("%d glyphs of %d units, want %v", f.NumGlyphs(), f.UnitsPerEm(), infos[0])
		return
	}
	var ans [][]hbGlyph
	o.ask(t, []question{{"kind": "glyphs", "font": path, "vars": pos, "glyphs": gids}}, &ans)
	var ol font.Outline
	bad := map[string]int{}
	report := func(kind string, g int, format string, args ...any) {
		if bad[kind]++; bad[kind] <= 2 {
			t.Errorf("%v glyph %d: %s %s", pos, g, kind, fmt.Sprintf(format, args...))
		}
	}
	for i, g := range gids {
		want := ans[0][i]
		gid := font.GID(g)
		if a := f.Advance(gid); a != want.Advance {
			report("advance", g, "%d, want %d", a, want.Advance)
		}
		f.Outline(&ol, gid)
		got, exp := tidy(shapeOf(&ol)), tidy(want.Shape)
		ok := len(got) == len(exp)
		for k := 0; ok && k < len(got); k++ {
			ok = got[k][0] == exp[k][0] && same(got[k], exp[k], 0.05)
			if !ok {
				report("outline", g, "step %d: %v, want %v", k, got[k], exp[k])
			}
		}
		if len(got) != len(exp) {
			report("outline", g, "%d steps, want %d", len(got), len(exp))
		}
		if f.Table("vmtx") != nil && want.VAdvance != 0 {
			if a := f.VAdvance(gid); a != -want.VAdvance {
				report("height", g, "%d, want %d", a, -want.VAdvance)
			}
		}
	}
	if pos != nil {
		return
	}
	var maps [][][2]int
	o.ask(t, []question{{"kind": "cmap", "font": path, "max": 70000}}, &maps)
	for _, m := range maps[0] {
		if g := f.Glyph(rune(m[0])); int(g) != m[1] && m[1] < f.NumGlyphs() {
			report("character", m[0], "%d, want %d", g, m[1])
		}
	}
}
