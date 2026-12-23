package conformance

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
)

// TestTrim compares text with many brackets and full stops, which lose their empty half,
// with Chromium.
func TestTrim(t *testing.T) {
	data, err := os.ReadFile(notoJP)
	if err != nil {
		t.Fatal(err)
	}
	jp, err := font.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	jp = jp.Instance(font.Variation{Tag: "wght", Value: 400})
	// There is no …: Chromium kerns what follows it.
	marks := []rune("「（『【〈」）』】〉、。，．：；・！？\u3000()[]“”‘’〝〟")
	letters := []rune("日本語漢字かなカナー12a")
	n := 3000
	if testing.Short() {
		n = 100
	}
	r := rand.New(rand.NewPCG(*seed, 21))
	cases := make([]browserCase, n)
	for i := range cases {
		c := &cases[i]
		c.Size, c.Width = float32(10+r.IntN(30)), float32(80+r.IntN(500))
		if i%3 == 0 {
			c.Width = 0
		}
		c.style = forma.Style{Font: jp, Size: c.Size, Language: "ja"}
		c.p = forma.Paragraph{Width: c.Width, Direction: forma.LTR}
		c.Dir, c.Lang, c.CSS = "ltr", "ja", "line-break:strict;"
		set := marks
		if r.IntN(3) == 0 {
			c.p.Writing, c.CSS = forma.VerticalRL, c.CSS+"writing-mode:vertical-rl;"
			set = marks[:len(marks)-6] // see verticalWords
		}
		if r.IntN(4) == 0 {
			c.p.Align, c.CSS = forma.Center, c.CSS+"text-align:center;"
		}
		if r.IntN(4) == 0 {
			c.style.LetterSpacing, c.CSS = 2, c.CSS+"letter-spacing:2px;"
		}
		var b strings.Builder
		for range 1 + r.IntN(60) {
			if r.IntN(5) < 2 {
				b.WriteRune(set[r.IntN(len(set))])
			} else {
				b.WriteRune(letters[r.IntN(len(letters))])
			}
		}
		c.Text = strings.TrimSpace(b.String())
	}
	var e forma.Engine
	bad, single := 0, 0
	for i, want := range browse(t, []browserFont{{"JP", notoJP}}, cases) {
		c := &cases[i]
		for _, w := range want.Chars {
			if w != nil && c.p.Writing != forma.Horizontal {
				*w = [4]float32{w[2], w[3], -w[0]}
			}
		}
		if msg := compareLayout(e.Layout(c.Text, c.style, c.p), c, &want); msg != "" {
			if c.Width == 0 {
				single++
			}
			if bad++; bad <= 12 || c.Width == 0 && single < 10 {
				t.Logf("%d: %s\n%q\nsize %g width %g %s", i, msg, c.Text, c.Size, c.Width, c.CSS)
			}
		}
	}
	if t.Logf("%d of %d differ, %d of them with one line", bad, len(cases), single); bad*100 > len(cases) {
		t.Error("too many differences")
	}
}
