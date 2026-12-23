package conformance

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"testing"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/raster"
	"github.com/timzifer/forma/ximage"
	"github.com/timzifer/stilus"
)

// TestDrawers compares the drawing of packages raster and ximage.
func TestDrawers(t *testing.T) {
	data, err := os.ReadFile(notoJP)
	if err != nil {
		t.Fatal(err)
	}
	f, err := font.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	const text = "漢字（12）Text 12ー"
	for _, w := range []forma.Writing{forma.Horizontal, forma.VerticalRL, forma.VerticalLR} {
		st := forma.Style{Font: f, Size: 32, Slant: 0.2, Embolden: 0.02}
		short := st
		short.Combine = true
		l := new(forma.Engine).LayoutSpans(text, st, []forma.Span{{Start: 19, End: 21, Style: short}}, forma.Paragraph{Width: 180, Writing: w})
		var img [2]*image.RGBA
		for i := range img {
			img[i] = image.NewRGBA(image.Rect(0, 0, 200, 200))
			draw.Draw(img[i], img[i].Rect, image.White, image.Point{}, draw.Src)
		}
		var r raster.Renderer
		r.Draw(stilus.NewCanvas(img[0]), l, stilus.Translate(10, 10), &stilus.Paint{Color: color.RGBA{A: 255}})
		var d ximage.Drawer
		d.Draw(img[1], l, 10, 10, image.Black)
		sum, ink := 0, 0
		for i, v := range img[0].Pix {
			sum += max(int(v)-int(img[1].Pix[i]), int(img[1].Pix[i])-int(v))
			ink += 255 - int(v)
		}
		if share := float64(sum) / float64(ink); share > 0.12 || ink < 100000 {
			t.Errorf("writing %d: %.1f percent of the ink differ", w, 100*share)
		} else {
			t.Logf("writing %d: %.1f percent of the ink differ", w, 100*share)
		}
	}
}
