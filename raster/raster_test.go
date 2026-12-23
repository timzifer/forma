package raster

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/testfonts"
	"github.com/timzifer/stilus"
)

var ink1 = &stilus.Paint{Color: color.RGBA{A: 255}}

func load(tb testing.TB, data []byte) *font.Font {
	tb.Helper()
	f, err := font.Parse(data)
	if err != nil {
		tb.Fatal(err)
	}
	return f
}

func canvas(w, h int) (*stilus.Canvas, *image.RGBA) {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	return stilus.NewCanvas(img), img
}

// bounds returns what is painted, and the sum of its alpha.
func bounds(img *image.RGBA) (b image.Rectangle, sum int) {
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if a := img.RGBAAt(x, y).A; a != 0 {
				b = b.Union(image.Rect(x, y, x+1, y+1))
				sum += int(a)
			}
		}
	}
	return b, sum
}

func TestDraw(t *testing.T) {
	st := forma.Style{Font: load(t, testfonts.Sans), Fallback: []*font.Font{load(t, testfonts.Arabic)}, Size: 24}
	var e forma.Engine
	for _, m := range []stilus.Matrix{stilus.Translate(10, 10), stilus.Scale(2, 2).Mul(stilus.Translate(10, 10)), stilus.Scale(9, 9).Mul(stilus.Translate(10, 10))} {
		l := e.Layout("Hamburg سلام", st, forma.Paragraph{})
		c, img := canvas(1800, 500)
		var r Renderer
		r.Draw(c, l, m, ink1)
		got, _ := bounds(img)
		b := l.Bounds()
		x0, y0 := m.Apply(float64(b.X0), float64(b.Y0))
		x1, y1 := m.Apply(float64(b.X1), float64(b.Y1))
		// Masks are placed to a quarter of a pixel and scaled to a 64th.
		near := func(a int, b float64) bool { return float64(a)-b < 1.6 && b-float64(a) < 1.6 }
		if !near(got.Min.X, x0) || !near(got.Min.Y, y0) || !near(got.Max.X, x1) || !near(got.Max.Y, y1) {
			t.Errorf("%v: drawn at %v, bounds %g %g %g %g", m, got, x0, y0, x1, y1)
		}
		// Again from the cache.
		c2, again := canvas(1800, 500)
		r.Draw(c2, l, m, ink1)
		if !bytes.Equal(img.Pix, again.Pix) {
			t.Errorf("%v: another picture the second time", m)
		}
	}
}

func TestSpans(t *testing.T) {
	st := forma.Style{Font: load(t, testfonts.Sans), Size: 24}
	var e forma.Engine
	l := e.LayoutSpans("aaa bbb", st, []forma.Span{{Start: 4, End: 7, Style: st}}, forma.Paragraph{})
	c, img := canvas(150, 50)
	new(Renderer).Draw(c, l, stilus.Identity, ink1, &stilus.Paint{Color: color.RGBA{R: 255, A: 255}})
	mid := int(l.Caret(forma.Position{Offset: 4}).X)
	for y := range 50 {
		for x := range 150 {
			if p := img.RGBAAt(x, y); p.A == 255 && (p.R == 255) != (x >= mid) {
				t.Fatalf("%v at %d, %d", p, x, y)
			}
		}
	}
}

func TestImitate(t *testing.T) {
	f := load(t, testfonts.Sans)
	var r Renderer
	draw := func(bold, slant float32) (image.Rectangle, int) {
		c, img := canvas(100, 100)
		r.DrawGlyph(c, f, f.Glyph('H'), 60, bold, slant, stilus.Translate(20, 80), ink1)
		return bounds(img)
	}
	plain, a := draw(0, 0)
	bold, b := draw(0.05, 0)
	thin, c := draw(-0.02, 0)
	leaning, _ := draw(0, 0.3)
	if b <= a || c >= a || bold.Dx() <= plain.Dx() || thin.Dx() > plain.Dx() || leaning.Dx() <= plain.Dx()+8 || leaning.Dy() != plain.Dy() {
		t.Errorf("plain %v %d, bold %v %d, thin %v %d, leaning %v", plain, a, bold, b, thin, c, leaning)
	}
}

func TestAllocs(t *testing.T) {
	st := forma.Style{Font: load(t, testfonts.Sans), Size: 14, Embolden: 0.03}
	var e forma.Engine
	l := e.Layout(strings.Repeat("The quick brown fox. ", 10), st, forma.Paragraph{Width: 200})
	c, _ := canvas(220, 220)
	var r Renderer
	run := func() { r.Draw(c, l, stilus.Translate(5, 5), ink1) }
	run()
	if n := testing.AllocsPerRun(20, run); n != 0 {
		t.Errorf("%g allocations", n)
	}
}

// colorful returns a font whose glyph for a is painted by a COLR table of
// version 1, with a palette of red and blue.
func colorful(tb testing.TB, paint []byte) *font.Font {
	f := load(tb, testfonts.Sans)
	g := f.Glyph('a')
	colr := []byte{0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 34, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 1, byte(g >> 8), byte(g), 0, 0, 0, 10}
	cpal := []byte{0, 0, 0, 2, 0, 1, 0, 2, 0, 0, 0, 14, 0, 0, 0, 0, 255, 255, 255, 0, 0, 255}
	return load(tb, testfonts.WithTables(testfonts.Sans, map[string][]byte{"COLR": append(colr, paint...), "CPAL": cpal}))
}

func solid(color byte) []byte { return []byte{2, 0, color, 0x40, 0} }

func TestPaint(t *testing.T) {
	g := load(t, testfonts.Sans).Glyph('H')
	glyph := func(fill []byte) []byte { return append([]byte{10, 0, 0, 6, byte(g >> 8), byte(g)}, fill...) }
	join := func(mode byte, src, back []byte) []byte {
		at := 8 + len(src)
		return append(append([]byte{32, 0, 0, 8, mode, 0, byte(at >> 8), byte(at)}, src...), back...)
	}
	red, blue := color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}
	for _, c := range []struct {
		name  string
		paint []byte
		want  color.RGBA // in the left stem of the H
	}{
		{"glyph", glyph(solid(0)), red},
		{"text", glyph([]byte{2, 0xFF, 0xFF, 0x40, 0}), color.RGBA{G: 255, A: 255}},
		{"over", join(3, glyph(solid(1)), glyph(solid(0))), blue},
		{"below", join(4, glyph(solid(1)), glyph(solid(0))), red},
		{"out", join(7, glyph(solid(1)), glyph(solid(0))), color.RGBA{}},
		{"plus", join(12, glyph(solid(1)), glyph(solid(0))), color.RGBA{R: 255, B: 255, A: 255}},
		{"multiply", join(23, glyph(solid(1)), glyph(solid(0))), color.RGBA{A: 255}},
	} {
		f := colorful(t, c.paint)
		if !f.HasPaint(f.Glyph('a')) {
			t.Fatalf("%s: the font has no paint", c.name)
		}
		for _, size := range []float32{100, 200} { // kept, and drawn at once
			for _, a := range []uint8{255, 128} {
				cv, img := canvas(200, 200)
				new(Renderer).DrawGlyph(cv, f, f.Glyph('a'), size, 0, 0, stilus.Translate(20, 180), &stilus.Paint{Color: color.RGBA{G: a, A: a}})
				x, y := 20+int(size*0.14), 180-int(size*0.2)
				got, want := img.RGBAAt(x, y), c.want
				k := func(v uint8) int { return int(v) * int(a) / 255 }
				if d := func(a uint8, b int) int { return max(int(a)-b, b-int(a)) }; d(got.R, k(want.R))+d(got.G, k(want.G))+d(got.B, k(want.B))+d(got.A, k(want.A)) > 4 {
					t.Errorf("%s at %g with %d: %v, want %v", c.name, size, a, got, want)
				}
			}
		}
	}
}

// FuzzPaint draws from tables that make no sense.
// TestNoSize draws glyphs of sizes that make no sense, which must neither draw
// nor take memory.
func TestNoSize(t *testing.T) {
	fo := colorful(t, []byte{10, 0, 0, 6, 0, 40, 2, 0, 0, 0x40, 0})
	c, img := canvas(100, 100)
	before := bytes.Clone(img.Pix)
	for _, size := range []float32{0, -20, -1e30, float32(math.Inf(-1)), float32(math.NaN())} {
		new(Renderer).DrawGlyph(c, fo, fo.Glyph('a'), size, 0, 0.1, stilus.Translate(10, 80), ink1)
	}
	if !bytes.Equal(img.Pix, before) {
		t.Error("something was drawn")
	}
}

func FuzzPaint(f *testing.F) {
	f.Add([]byte{10, 0, 0, 6, 0, 40, 2, 0, 0, 0x40, 0}, float32(30))
	f.Add([]byte{10, 0, 0, 6, 0, 40, 2, 0, 0, 0x40, 0}, float32(-1e30))
	f.Add([]byte{32, 0, 0, 8, 3, 0, 0, 13, 2, 0, 0, 0x40, 0, 2, 0, 1, 0x40, 0}, float32(300))
	f.Add([]byte{4, 0, 0, 16, 0, 0, 0, 0, 1, 0, 1, 0, 0, 5, 0, 5, 1, 0, 2, 0, 0, 0, 0, 0x40, 0, 0x40, 0, 0, 1, 0x40, 0}, float32(60))
	f.Fuzz(func(t *testing.T, paint []byte, size float32) {
		if len(paint) > 4000 || !(size < 400) {
			return
		}
		fo := colorful(t, paint)
		c, _ := canvas(100, 100)
		new(Renderer).DrawGlyph(c, fo, fo.Glyph('a'), size, 0, 0.1, stilus.Translate(10, 80), ink1)
	})
}

func BenchmarkDraw(b *testing.B) {
	st := forma.Style{Font: load(b, testfonts.Sans), Size: 14}
	var e forma.Engine
	l := e.Layout(strings.Repeat("The quick brown fox jumps over the lazy dog. ", 20), st, forma.Paragraph{Width: 400})
	c, img := canvas(420, 500)
	var r Renderer
	b.Run("warm", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			c.Reset(img, img.Rect)
			r.Draw(c, l, stilus.Translate(5, 5), ink1)
		}
	})
	b.Run("cold", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			c.Reset(img, img.Rect)
			new(Renderer).Draw(c, l, stilus.Translate(5, 5), ink1)
		}
	})
}

func TestFit(t *testing.T) {
	sans, arabic := load(t, testfonts.Sans), load(t, testfonts.Arabic)
	draw := func(r *Renderer, f *font.Font, c rune, m stilus.Matrix) *image.RGBA {
		cv, img := canvas(60, 60)
		r.DrawGlyph(cv, f, f.Glyph(c), 13, 0, 0, m, ink1)
		return img
	}
	var plain Renderer
	fit := Renderer{Fit: true}
	at := stilus.Translate(20, 30.3)
	// Rows of an x are full or empty but for its strokes: it begins and ends on a whole pixel.
	b, _ := bounds(draw(&fit, sans, 'x', at))
	if b.Max.Y != 30 || b.Dy() != 7 {
		t.Errorf("x is in %v", b)
	}
	row := func(img *image.RGBA, y int) (sum int) {
		for x := range 60 {
			sum += int(img.RGBAAt(x, y).A)
		}
		return sum
	}
	z := draw(&fit, sans, 'z', at)
	if a, b := row(z, 23), row(draw(&plain, sans, 'z', at), 23); a <= b || row(z, 22) != 0 || row(z, 30) != 0 {
		t.Errorf("the upper stroke of z has %d, without %d", a, b)
	}
	for name, c := range map[string]struct {
		f *font.Font
		r rune
		m stilus.Matrix
	}{
		"arabic": {arabic, 'س', at},
		"turned": {sans, 'x', stilus.Matrix{0, 1, -1, 0, 30, 30}},
		"large":  {sans, 'x', stilus.Scale(4, 4)},
	} {
		if !bytes.Equal(draw(&fit, c.f, c.r, c.m).Pix, draw(&plain, c.f, c.r, c.m).Pix) {
			t.Errorf("%s: not the same as without", name)
		}
	}
	if n := testing.AllocsPerRun(20, func() {
		fit.DrawGlyph(sheet, sans, sans.Glyph('x'), 13, 0, 0, at, ink1)
	}); n != 0 {
		t.Errorf("%g allocations", n)
	}
}

var sheet, _ = canvas(60, 60)
