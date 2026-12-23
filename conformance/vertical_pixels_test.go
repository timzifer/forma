package conformance

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/raster"
	"github.com/timzifer/stilus"
)

// TestVerticalPixels compares what vertical text looks like with Chromium. Unlike the
// places of characters it shows whether they are turned, and text side by side.
func TestVerticalPixels(t *testing.T) {
	fonts := []browserFont{{"JP", notoJP}, {"NotoNaskhArabic", notoDir + "NotoNaskhArabic-Regular.ttf"}}
	var loaded []*font.Font
	for _, f := range fonts {
		data, err := os.ReadFile(f.Path)
		if err != nil {
			lack(t, "no Noto fonts:", err)
		}
		x, err := font.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		if len(x.Axes()) > 0 {
			x = x.Instance(font.Variation{Tag: "wght", Value: 400})
		}
		loaded = append(loaded, x)
	}
	const cell, across = 240, 6
	type sample struct {
		text        string
		orientation forma.Orientation
		writing     forma.Writing
	}
	var samples []sample
	for _, w := range []forma.Writing{forma.VerticalRL, forma.VerticalLR} {
		for _, o := range []forma.Orientation{forma.Mixed, forma.Upright, forma.Sideways} {
			for _, s := range []string{"「縦書き」ー（注）、ちょっと。〜…", "Tokyo 東京 AVA (gj) 1", "平成<12>年<5>月<31>日<100>つ<2025>年", "漢字 عليكم و"} {
				if o != forma.Mixed && strings.Contains(s, "ع") {
					continue
				}
				samples = append(samples, sample{s, o, w})
			}
		}
	}
	rows := (len(samples) + across - 1) / across
	got := image.NewRGBA(image.Rect(0, 0, across*cell, rows*cell))
	draw.Draw(got, got.Rect, image.White, image.Point{}, draw.Src)
	c := stilus.NewCanvas(got)
	var r raster.Renderer
	var e forma.Engine
	var html strings.Builder
	for i, s := range samples {
		st := forma.Style{Font: loaded[0], Fallback: loaded[1:], Size: 32, LineHeight: 1.5, Orientation: s.orientation, Language: "ja"}
		var spans []forma.Span
		text := ""
		for part := range strings.SplitAfterSeq(s.text, ">") {
			a, b, _ := strings.Cut(strings.TrimSuffix(part, ">"), "<")
			if text += a; b != "" {
				short := st
				short.Combine = true
				spans = append(spans, forma.Span{Start: len(text), End: len(text) + len(b), Style: short})
				text += b
			}
		}
		l := e.LayoutSpans(text, st, spans, forma.Paragraph{Width: 200, Writing: s.writing})
		x, y := i%across*cell+10, i/across*cell+10
		r.Draw(c, l, stilus.Translate(float64(x), float64(y)), &stilus.Paint{Color: color.RGBA{A: 255}})
		fmt.Fprintf(&html, `<div lang=ja style="left:%dpx;top:%dpx;height:200px;font-size:32px;line-height:1.5;text-spacing-trim:space-all;line-break:strict;writing-mode:%s;text-orientation:%s">%s</div>`,
			x, y, []string{"", "vertical-rl", "vertical-lr"}[s.writing], []string{"mixed", "upright", "sideways"}[s.orientation],
			strings.NewReplacer("<", `<span style="text-combine-upright:all;line-height:1">`, ">", "</span>").Replace(s.text))
	}
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.json"), filepath.Join(dir, "out.png")
	data, _ := json.Marshal(map[string]any{"fonts": fonts, "html": html.String(), "width": got.Rect.Dx(), "height": got.Rect.Dy()})
	if err := os.WriteFile(in, data, 0o644); err != nil {
		t.Fatal(err)
	}
	chromium(t, "page.js", in, out)
	file, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	src, err := png.Decode(file)
	if err != nil {
		t.Fatal(err)
	}
	want := image.NewRGBA(got.Rect)
	draw.Draw(want, want.Rect, src, image.Point{}, draw.Src)
	worst := 0.0
	for i, s := range samples {
		// Chromium puts lines and upright characters on whole pixels, so squares of
		// four pixels are compared. It has combined characters some pixels to the right of
		// the middle; there it is rows.
		w := 4
		if strings.Contains(s.text, "<") {
			w = cell
		}
		d := 255.0
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				sum := 0
				for y := 4; y < cell-4; y += 4 {
					for x := 0; x < cell; x += w {
						n := 0
						for k := range 4 * w {
							p := image.Pt(i%across*cell+x+k%w, i/across*cell+y+k/w)
							n += int(got.RGBAAt(p.X, p.Y).G) - int(want.RGBAAt(p.X+dx, p.Y+dy).G)
						}
						sum += max(n, -n)
					}
				}
				d = min(d, float64(sum)/(cell*cell))
			}
		}
		worst = max(worst, d)
		if d > 2 {
			t.Errorf("%d: %s, writing %d, orientation %d: the mean difference is %.2f", i, s.text, s.writing, s.orientation, d)
		}
	}
	t.Logf("%d samples, the worst differs by %.2f of 255 on average", len(samples), worst)
	if dir := os.Getenv("FORMA_PIXELS"); dir != "" {
		for name, img := range map[string]image.Image{"vertical-got.png": got, "vertical-want.png": want} {
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			_ = png.Encode(f, img)
			f.Close()
		}
	}
}
