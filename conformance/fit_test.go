package conformance

import (
	"bufio"
	"encoding/json"
	"image"
	"image/color"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/raster"
	"github.com/timzifer/stilus"
)

// TestFit compares the ink in each row of small characters with the light hinting of FreeType,
// with Renderer.Fit and without.
func TestFit(t *testing.T) {
	const text = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	for _, name := range []string{notoDir + "NotoSans-Regular.ttf", "../fonts/tinos/tinos.ttf", "../fonts/arimo/arimo.ttf", "../fonts/cousine/cousine.ttf"} {
		data, err := os.ReadFile(name)
		if err != nil {
			lack(t, err)
		}
		f, err := font.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		args := []string{"oracle/light.py", name}
		var sizes []float32
		for s := float32(9); s <= 24; s++ {
			sizes = append(sizes, s)
			args = append(args, strconv.Itoa(int(s)))
		}
		cmd := exec.Command("python3", args...)
		cmd.Stdin = strings.NewReader(text)
		out, err := cmd.Output()
		if err != nil {
			lack(t, "no FreeType:", err)
		}
		lines := bufio.NewScanner(strings.NewReader(string(out)))
		lines.Buffer(nil, 1<<20)
		lines.Scan()
		var all [2]float64
		for _, size := range sizes {
			lines.Scan()
			var want [][]float64
			if err := json.Unmarshal(lines.Bytes(), &want); err != nil {
				t.Fatal(err)
			}
			var off [2]float64
			for k := range off {
				r := raster.Renderer{Fit: k == 1}
				for i, c := range text {
					img := image.NewRGBA(image.Rect(0, 0, 60, 60))
					r.DrawGlyph(stilus.NewCanvas(img), f, f.Glyph(c), size, 0, 0, stilus.Translate(20, 40), &stilus.Paint{Color: color.RGBA{A: 255}})
					ink, diff := 0.0, 0.0
					for y := range 60 {
						got := 0.0
						for x := range 60 {
							got += float64(img.RGBAAt(x, y).A) / 255
						}
						w := 0.0
						if j := y - 40 + int(want[i][0]); j >= 0 && j < len(want[i])-1 {
							w = want[i][j+1]
						}
						ink += w
						diff += math.Abs(got - w)
					}
					off[k] += diff / ink / float64(len(text))
				}
				all[k] += off[k] / float64(len(sizes))
			}
			t.Logf("%s at %g: %.1f percent of the ink in other rows, %.1f without", name, size, 100*off[1], 100*off[0])
		}
		if t.Logf("%s: %.1f percent, %.1f without", name, 100*all[1], 100*all[0]); all[1] > all[0]/2 {
			t.Errorf("%s: that is not much nearer", name)
		}
	}
}
