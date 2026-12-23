package font

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/timzifer/forma/internal/testfonts"
)

func load(t testing.TB, data []byte) *Font {
	t.Helper()
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestParse(t *testing.T) {
	f := load(t, testfonts.Sans)
	if f.UnitsPerEm() != 1000 || f.Family() != "Noto Sans" || f.Style() != "Regular" || f.Weight() != 400 || f.Italic() || f.Monospaced() || f.CFF() || !f.HasOutlines() || f.HasColor() || f.HasBitmaps() {
		t.Errorf("%d %q %q %d", f.UnitsPerEm(), f.Family(), f.Style(), f.Weight())
	}
	if m := f.Metrics(); m.Ascent != 1069 || m.Descent != -293 || m.CapHeight != 714 || m.XHeight != 536 {
		t.Errorf("%+v", m)
	}
	if g := f.Glyph('A'); g == 0 || f.Advance(g) != 639 {
		t.Errorf("A is %d with %d", g, f.Advance(g))
	}
	if g := f.Glyph('ж'); g != 0 {
		t.Errorf("ж is %d", g)
	}
	if !bytes.Equal(f.Data(), testfonts.Sans) {
		t.Error("other data")
	}
	for _, data := range [][]byte{nil, []byte("OTTO"), []byte("ttcf\x00\x01\x00\x00\xff\xff\xff\xff"), testfonts.Sans[:100]} {
		if _, err := Parse(data); err == nil {
			t.Errorf("%.12q is a font", data)
		}
	}
}

func TestInstance(t *testing.T) {
	f := load(t, testfonts.Variable)
	if len(f.Axes()) == 0 || f.Axes()[0].Tag != "wght" {
		t.Fatalf("%+v", f.Axes())
	}
	g := f.Glyph('a')
	bold := f.Instance(Variation{"wght", 1e9})
	if f.Advance(g) == bold.Advance(g) || bold.Weight() != int(f.Axes()[0].Max) || f.ID() == bold.ID() {
		t.Errorf("advances %d and %d, weight %d", f.Advance(g), bold.Advance(g), bold.Weight())
	}
	var a, b Outline
	f.Outline(&a, g)
	bold.Outline(&b, g)
	if len(a.Points) != len(b.Points) || a.Bounds() == b.Bounds() {
		t.Errorf("%v and %v", a.Bounds(), b.Bounds())
	}
	again := bold.Instance()
	again.Outline(&b, g)
	if a.Bounds() != b.Bounds() {
		t.Error("back at the default, the outline is another")
	}
}

func TestAllocs(t *testing.T) {
	for _, data := range testfonts.All {
		f := load(t, data)
		for _, f := range []*Font{f, f.Instance(Variation{"wght", 650})} {
			var o Outline
			use := func() {
				for g := range GID(min(f.NumGlyphs(), 40)) {
					f.Outline(&o, g)
					f.Extents(&o, g)
					f.VOrigin(&o, g)
					f.Advance(g)
				}
				for r := range rune(0x3000) {
					f.Glyph(r)
				}
			}
			use()
			if n := testing.AllocsPerRun(5, use); n != 0 {
				t.Errorf("%s: %v allocations", f.Family(), n)
			}
		}
	}
}

type nothing struct{ n int }

func (p *nothing) PushClip(GID, Affine)           { p.n++ }
func (p *nothing) PushClipBox(Rect, Affine)       { p.n++ }
func (p *nothing) PopClip()                       {}
func (p *nothing) Fill(PaintColor)                {}
func (p *nothing) FillGradient(*Gradient, Affine) {}
func (p *nothing) PushGroup()                     { p.n++ }
func (p *nothing) PopGroup(Composite)             {}

// exercise asks a font for everything it has.
func exercise(f *Font) {
	var o Outline
	f.Metrics()
	names(f)
	f.Weight()
	f.Stretch()
	f.Italic()
	f.Monospaced()
	for _, r := range []rune{0, 'A', 'a', 0x300, 0x627, 0x915, 0xFFFF, 0x1F600, 0x10FFFF, -1} {
		f.Glyph(r)
		f.GlyphVariation(r, 0xFE0F)
	}
	n := f.NumGlyphs()
	for _, g := range []int{0, 1, 2, 3, n / 2, n - 1, n, 0xFFFF} {
		g := GID(g)
		f.Outline(&o, g)
		f.Extents(&o, g)
		f.VOrigin(&o, g)
		f.Advance(g)
		f.VAdvance(g)
		f.ContourPoint(&o, g, 3)
		f.Bitmap(g, 32)
		f.Paint(g, 0, new(nothing))
		f.CID(g)
	}
}

// names reads the names that have numbers of their own.
func names(f *Font) {
	for i := range 26 {
		f.Name(i)
	}
}

func FuzzParse(f *testing.F) {
	for _, data := range testfonts.All {
		f.Add(data, float32(700))
	}
	f.Fuzz(func(t *testing.T, data []byte, at float32) {
		fs, err := ParseCollection(data)
		if err != nil {
			return
		}
		for _, x := range fs[:min(len(fs), 3)] {
			exercise(x)
			var vs []Variation
			for _, a := range x.Axes() {
				vs = append(vs, Variation{a.Tag, at})
			}
			exercise(x.Instance(vs...))
		}
	})
}

// FuzzDamage changes single bytes of real fonts, which gets further than what
// the fuzzer makes up.
func FuzzDamage(f *testing.F) {
	f.Add(uint8(0), []byte{0, 1, 2, 3, 4})
	f.Fuzz(func(t *testing.T, which uint8, edits []byte) {
		exerciseDamaged(testfonts.All[int(which)%len(testfonts.All)], edits)
	})
}

func exerciseDamaged(font, edits []byte) {
	data := bytes.Clone(font)
	for ; len(edits) >= 4; edits = edits[4:] {
		data[(int(edits[0])<<16|int(edits[1])<<8|int(edits[2]))%len(data)] = edits[3]
	}
	if f, err := Parse(data); err == nil {
		exercise(f)
		exercise(f.Instance(Variation{"wght", 650}))
	}
}

func BenchmarkOutline(b *testing.B) {
	f := load(b, testfonts.Sans)
	g := f.Glyph('g')
	var o Outline
	b.ReportAllocs()
	for b.Loop() {
		f.Outline(&o, g)
	}
}

func BenchmarkGlyph(b *testing.B) {
	f := load(b, testfonts.Sans)
	b.ReportAllocs()
	for b.Loop() {
		f.Glyph('g')
	}
}

func BenchmarkParse(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		load(b, testfonts.Sans)
	}
}

// TestCharacters asks for each character on its own.
func TestCharacters(t *testing.T) {
	files, _ := filepath.Glob("../internal/testfonts/data/*.[to]tf")
	for _, name := range files {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f := load(t, b)
		got := slices.Collect(f.Characters())
		var want []rune
		for r := range rune(0x110000) {
			if f.Glyph(r) != 0 {
				want = append(want, r)
			}
		}
		if !slices.Equal(got, want) || len(got) == 0 {
			t.Errorf("%s: %d characters, want %d", name, len(got), len(want))
		}
		for range f.Characters() {
			break
		}
	}
}
