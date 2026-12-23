package conformance

import (
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/raster"
	"github.com/timzifer/stilus"
)

type glyphCase struct {
	Font string  `json:"font"`
	Text string  `json:"text"`
	Size float32 `json:"size"`
}

// TestGlyphPixels compares glyphs, painted ones and pictures included, with
// those of Chromium.
func TestGlyphPixels(t *testing.T) {
	colr := filepath.Join(moduleDir("github.com/go-text/typesetting-utils"), "opentype", "color", "NotoColorEmoji-Regular.ttf")
	cbdt := filepath.Join(moduleDir("github.com/go-text/typesetting-utils"), "opentype", "bitmap", "NotoColorEmoji.ttf")
	var cases []glyphCase
	for _, f := range []string{colr, cbdt} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Skip(err)
		}
		face, err := font.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for r := rune(0x1F300); r < 0x1FAFF && n < 400; r += 2 {
			if face.Glyph(r) != 0 {
				cases = append(cases, glyphCase{f, string(r), 96})
				n++
			}
		}
	}
	// The test font of github.com/googlefonts/color-fonts (Apache 2.0), which
	// tries everything COLR has.
	const every = "testdata/fonts/test_glyphs-glyf_colr_1.ttf"
	data, err := os.ReadFile(every)
	if err != nil {
		t.Fatal(err)
	}
	face, err := font.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	for r := rune(0xF0100); r < 0xF1500; r++ {
		if face.Glyph(r) != 0 {
			cases = append(cases, glyphCase{every, string(r), 80})
		}
	}
	for r := 'A'; r <= 'z'; r++ {
		cases = append(cases, glyphCase{notoDir + "NotoSans-Regular.ttf", string(r), 96})
	}
	glyphPixels(t, cases)
}

func glyphPixels(t *testing.T, cases []glyphCase) {
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.json"), filepath.Join(dir, "out.png")
	data, _ := json.Marshal(cases)
	if err := os.WriteFile(in, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if msg, err := exec.Command("node", "oracle/glyphs.js", in, out).CombinedOutput(); err != nil {
		t.Skipf("no browser: %v\n%s", err, msg)
	}
	file, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	src, err := png.Decode(file)
	if err != nil {
		t.Fatal(err)
	}
	want := image.NewRGBA(src.Bounds())
	draw.Draw(want, want.Rect, src, image.Point{}, draw.Src)
	got := image.NewRGBA(want.Rect)
	draw.Draw(got, got.Rect, image.White, image.Point{}, draw.Src)
	c := stilus.NewCanvas(got)
	var r raster.Renderer
	fonts := map[string]*font.Font{}
	for i, x := range cases {
		f := fonts[x.Font]
		if f == nil {
			data, _ := os.ReadFile(x.Font)
			if f, err = font.Parse(data); err != nil {
				t.Fatal(err)
			}
			fonts[x.Font] = f
		}
		ch := []rune(x.Text)[0]
		at := image.Pt(i%10*160, i/10*160)
		r.DrawGlyph(c, f, f.Glyph(ch), x.Size, 0, 0, stilus.Translate(float64(at.X+20), float64(at.Y+120)), &stilus.Paint{Color: color.RGBA{A: 255}})
	}
	worst, bad := 0.0, 0
	for i, x := range cases {
		at := image.Pt(i%10*160, i/10*160)
		sum := 0
		for y := range 160 {
			a, b := got.Pix[got.PixOffset(at.X, at.Y+y):][:640], want.Pix[want.PixOffset(at.X, at.Y+y):][:640]
			for k := range a {
				sum += max(int(a[k])-int(b[k]), int(b[k])-int(a[k]))
			}
		}
		d := float64(sum) / (160 * 160 * 3)
		worst = max(worst, d)
		if d > 1 {
			if bad++; bad <= 10 {
				t.Errorf("%s %s U+%04X: the mean difference is %.2f", filepath.Base(x.Font), x.Text, []rune(x.Text)[0], d)
			}
		}
	}
	t.Logf("%d of %d glyphs differ, the worst by %.2f of 255 on average", bad, len(cases), worst)
	if dir := os.Getenv("FORMA_PIXELS"); dir != "" {
		for name, img := range map[string]image.Image{"got.png": got, "want.png": want} {
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			_ = png.Encode(f, img)
			f.Close()
		}
	}
}
