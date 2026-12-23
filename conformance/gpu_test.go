package conformance

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/gogpu/wgpu/hal/allbackends"
	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/fonts/notosans"
	"github.com/timzifer/forma/fonts/notosansarabic"
	"github.com/timzifer/forma/raster"
	"github.com/timzifer/stilus"
	"github.com/timzifer/stilus/gpu"
)

var white = color.RGBA{255, 255, 255, 255}

// device opens a GPU, or with FORMA_GPU=software the adapter of wgpu that
// interprets the shaders. A strict run does not ask for one.
func device(t testing.TB) *gpu.Device {
	t.Helper()
	d, err := gpu.Open(&gpu.Options{Fallback: os.Getenv("FORMA_GPU") == "software"})
	if err != nil {
		t.Skip("no GPU: ", err)
	}
	t.Cleanup(d.Close)
	t.Log("adapter:", d.AdapterName())
	return d
}

func mustParse(t testing.TB, data []byte) *font.Font {
	t.Helper()
	f, err := font.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// page is a layout with whatever package raster draws in a way of its own.
func page(t testing.TB) *forma.Layout {
	emoji, err := os.ReadFile(filepath.Join(moduleDir("github.com/go-text/typesetting-utils"), "opentype", "color", "NotoColorEmoji-Regular.ttf"))
	if err != nil {
		lack(t, err)
	}
	st := forma.Style{Font: mustParse(t, notosans.TTF), Size: 15, Fallback: []*font.Font{mustParse(t, notosansarabic.TTF), mustParse(t, emoji)}}
	const text = "The quick brown fox, الإنترنت؟ 😀🎉 and Voltaire's office. "
	var e forma.Engine
	return e.Layout(strings.Repeat(text, 3), st, forma.Paragraph{Width: 300})
}

func scene(r *raster.Renderer, c *stilus.Canvas, l *forma.Layout) {
	c.ClipRect(stilus.Rect{X0: 1.5, Y0: 1.5, X1: 310.3, Y1: 190.6}, stilus.Identity)
	r.Draw(c, l, stilus.Translate(5.3, 5), &stilus.Paint{Color: color.RGBA{0, 0, 0, 255}})
	r.Draw(c, l, stilus.Matrix{0.8, 0.1, -0.1, 0.8, 20, 90}, &stilus.Paint{Color: color.RGBA{0, 40, 90, 150}})
	c.PopClip()
}

// TestGPU draws text on a GPU and compares it with the canvas in memory.
func TestGPU(t *testing.T) {
	d := device(t)
	l := page(t)
	tg, err := d.NewTarget(320, 200)
	if err != nil {
		t.Fatal(err)
	}
	defer tg.Close()
	want, got := image.NewRGBA(tg.Bounds()), image.NewRGBA(tg.Bounds())
	draw.Draw(want, want.Rect, image.NewUniform(white), image.Point{}, draw.Src)
	var r raster.Renderer
	c := stilus.NewCanvas(want)
	scene(&r, c, l)
	tg.Clear(white)
	c.ResetCompositor(tg, tg.Bounds())
	scene(&r, c, l)
	if c.Err() != nil {
		t.Fatal(c.Err())
	}
	if err := tg.ReadRGBA(got); err != nil {
		t.Fatal(err)
	}
	worst, sum, ink := 0, 0, 0
	for i := range want.Pix {
		d := int(want.Pix[i]) - int(got.Pix[i])
		worst, sum = max(worst, d, -d), sum+max(d, -d)
		if want.Pix[i] < 128 {
			ink++
		}
	}
	mean := float64(sum) / float64(len(want.Pix))
	t.Logf("the worst differs by %d of 255, the mean by %.4f", worst, mean)
	if worst > 2 || mean > 0.05 || ink < 1000 {
		t.Errorf("not the same text (%d dark values)", ink)
	}
}

// BenchmarkGPU draws a page of text to the canvas in memory, and records it
// for a GPU, or has the GPU draw it as well.
func BenchmarkGPU(b *testing.B) {
	st := forma.Style{Font: mustParse(b, notosans.TTF), Size: 14}
	var e forma.Engine
	l := e.Layout(strings.Repeat("The quick brown fox jumps over the lazy dog. ", 220), st, forma.Paragraph{Width: 1180})
	black := &stilus.Paint{Color: color.RGBA{A: 255}}
	d := device(b)
	for _, scale := range []float64{1, 2} {
		size := image.Rect(0, 0, int(1200*scale), int(500*scale))
		tg, err := d.NewTarget(size.Dx(), size.Dy())
		if err != nil {
			b.Fatal(err)
		}
		defer tg.Close()
		c := stilus.NewCanvas(image.NewRGBA(size))
		for _, what := range []string{"canvas", "record", "flush"} {
			b.Run(fmt.Sprintf("%s/%gx", what, scale), func(b *testing.B) {
				var r raster.Renderer
				b.ReportAllocs()
				for b.Loop() {
					if what != "canvas" {
						tg.Clear(white)
						c.ResetCompositor(tg, size)
					}
					r.Draw(c, l, stilus.Matrix{scale, 0, 0, scale, 5, 5}, black)
					if what == "flush" {
						if err := tg.Flush(); err != nil {
							b.Fatal(err)
						}
					}
				}
			})
		}
	}
}
