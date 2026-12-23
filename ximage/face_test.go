package ximage

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/testfonts"
	xfont "golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func load(t testing.TB, data []byte) *font.Font {
	t.Helper()
	f, err := font.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func apart(a, b fixed.Int26_6) int { return int(max(a-b, b-a)) }

// TestFace compares a face with that of x/image for the same font.
func TestFace(t *testing.T) {
	for name, data := range map[string][]byte{"goregular": goregular.TTF, "sans": testfonts.Sans} {
		o, err := opentype.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, size := range []float32{9, 16, 33.5} {
			want, _ := opentype.NewFace(o, &opentype.FaceOptions{Size: float64(size), DPI: 72})
			got := NewFace(load(t, data), size)
			a, b := got.Metrics(), want.Metrics()
			if apart(a.Ascent, b.Ascent) > 1 || apart(a.Descent, b.Descent) > 1 || apart(a.Height, b.Height) > 2 || apart(a.XHeight, b.XHeight) > 1 || apart(a.CapHeight, b.CapHeight) > 1 || a.CaretSlope != b.CaretSlope {
				t.Errorf("%s at %g: metrics %+v, want %+v", name, size, a, b)
			}
			for r := rune(' '); r < 0x250; r++ {
				adv, ok := got.GlyphAdvance(r)
				xadv, xok := want.GlyphAdvance(r)
				if ok != xok || apart(adv, xadv) > 1 {
					t.Fatalf("%s at %g: %c is %v wide, want %v", name, size, r, adv, xadv)
				}
				if !ok {
					continue
				}
				box, _, _ := got.GlyphBounds(r)
				xbox, _, _ := want.GlyphBounds(r)
				if apart(box.Min.X, xbox.Min.X) > 2 || apart(box.Min.Y, xbox.Min.Y) > 2 || apart(box.Max.X, xbox.Max.X) > 2 || apart(box.Max.Y, xbox.Max.Y) > 2 {
					t.Fatalf("%s at %g: %c is in %v, want %v", name, size, r, box, xbox)
				}
				dot := fixed.Point26_6{X: fixed.Int26_6(1000 + r), Y: 1300}
				// In small sizes x/image is too far from the shape, see TestPixels.
				if d := pixels(got, dot, r, want); size > 30 && d > 40 {
					t.Fatalf("%s at %g: a pixel of %c differs by %d", name, size, r, d)
				}
			}
		}
	}
}

// TestPixels compares small characters with ones that are 32 times as large and made smaller.
func TestPixels(t *testing.T) {
	const n = 32
	small, large := NewFace(load(t, goregular.TTF), 9), NewFace(load(t, goregular.TTF), 9*n)
	for r := rune('!'); r < 0x180; r++ {
		if _, ok := small.GlyphAdvance(r); !ok {
			continue
		}
		dot := fixed.Point26_6{X: 85, Y: 660}
		dr, m, _, _, _ := small.Glyph(dot, r)
		DR, M, _, _, _ := large.Glyph(fixed.Point26_6{X: dot.X * n, Y: dot.Y * n}, r)
		for y := range 16 {
			for x := range 16 {
				sum := 0
				for k := range n * n {
					sum += int(M.(*image.Alpha).AlphaAt(x*n+k%n-DR.Min.X, y*n+k/n-DR.Min.Y).A)
				}
				got, want := int(m.(*image.Alpha).AlphaAt(x-dr.Min.X, y-dr.Min.Y).A), sum/(n*n)
				if got-want > 8 || want-got > 8 {
					t.Fatalf("%c: pixel %d, %d is %d, want %d", r, x, y, got, want)
				}
			}
		}
	}
}

// pixels returns the largest difference of a pixel.
func pixels(a *Face, dot fixed.Point26_6, r rune, b xfont.Face) (d int) {
	var img [2]*image.Alpha
	for i, f := range []xfont.Face{a, b} {
		img[i] = image.NewAlpha(image.Rect(0, 0, 100, 80))
		dr, mask, p, _, _ := f.Glyph(dot, r)
		draw.DrawMask(img[i], dr, image.Opaque, image.Point{}, mask, p, draw.Over)
	}
	for i, v := range img[0].Pix {
		w := img[1].Pix[i]
		d = max(d, int(v)-int(w), int(w)-int(v))
	}
	return d
}

func TestKern(t *testing.T) {
	f := NewFace(load(t, testfonts.Sans), 100, load(t, testfonts.Arabic))
	if k := f.Kern('A', 'V'); k >= 0 {
		t.Errorf("A and V are %v apart", k)
	}
	if k := f.Kern('n', 'n'); k != 0 {
		t.Errorf("two n are %v apart", k)
	}
	// What a Drawer of x/image measures is what a layout is wide.
	l := new(forma.Engine).Layout("AVATAR To", forma.Style{Font: load(t, testfonts.Sans), Size: 100}, forma.Paragraph{})
	d := xfont.Drawer{Face: f}
	if got, want := float32(d.MeasureString("AVATAR To"))/64, l.Metrics().Width; got-want > 0.2 || want-got > 0.2 {
		t.Errorf("%g wide, the layout is %g", got, want)
	}
	if _, ok := f.GlyphAdvance('س'); !ok {
		t.Error("the fallback was not asked")
	}
	if dr, _, _, _, ok := f.Glyph(fixed.Point26_6{}, 0x10FFFD); ok || dr.Empty() {
		t.Error("no sign for a character that is missing")
	}
}

// TestDrawer compares a layout with what the Drawer of x/image makes of a Face, and text that is
// cut off at the edge of the picture with one that is not.
func TestDrawer(t *testing.T) {
	sans := load(t, testfonts.Sans)
	const text = "AVATAR Wo?"
	l := new(forma.Engine).Layout(text, forma.Style{Font: sans, Size: 30}, forma.Paragraph{})
	var d Drawer
	a, b := image.NewRGBA(image.Rect(0, 0, 250, 60)), image.NewRGBA(image.Rect(0, 0, 250, 60))
	d.Draw(a, l, 7, 5, image.Black)
	x := xfont.Drawer{Dst: b, Src: image.Black, Face: NewFace(sans, 30), Dot: fixed.Point26_6{X: 7 * 64, Y: toFixed(5 + l.Metrics().Baseline)}}
	x.DrawString(text)
	for i, v := range a.Pix {
		if w := b.Pix[i]; int(v)-int(w) > 16 || int(w)-int(v) > 16 {
			t.Fatalf("pixel %d, %d is %d, want %d", i%a.Stride/4, i/a.Stride, v, w)
		}
	}
	part := image.NewRGBA(image.Rect(50, 20, 120, 30))
	d.Draw(part, l, 7, 5, image.Black)
	if cut := a.SubImage(part.Rect).(*image.RGBA); !bytes.Equal(cut.Pix[:280], part.Pix[:280]) {
		t.Error("a part of the picture is not the same")
	}
	// Two colours, and no memory for each drawing.
	l = new(forma.Engine).LayoutSpans("ab", forma.Style{Font: sans, Size: 30}, []forma.Span{{Start: 1, End: 2, Style: forma.Style{Font: sans, Size: 30}}}, forma.Paragraph{})
	red := image.NewUniform(color.RGBA{255, 0, 0, 255})
	a = image.NewRGBA(a.Rect)
	d.Draw(a, l, 0, 0, image.Black, red)
	seen := false
	for i := 0; i < len(a.Pix); i += 4 {
		seen = seen || a.Pix[i] == 255
	}
	if !seen {
		t.Error("no red")
	}
	if n := testing.AllocsPerRun(20, func() { d.Draw(a, l, 0, 0, image.Black, red) }); n > 4 {
		t.Errorf("%g allocations", n)
	} else {
		t.Logf("%g allocations", n)
	}
	d.Draw(a, new(forma.Engine).Layout("a", forma.Style{Font: sans, Size: 1e7}, forma.Paragraph{}), 0, 0, image.Black)
	NewFace(sans, 1e7).Glyph(fixed.Point26_6{}, 'a')
}
