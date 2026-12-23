package conformance

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
)

const notoJP = "../fonts/cjk/notosansjp/notosansjp.ttf"

// There are no quotation marks like “ and ”: if a font has no vertical ones, Chromium has
// them upright all the same, and forma turned like the letters, as UAX #50 says.
var verticalWords = [][]string{
	strings.Fields("日本語の 「文章」、 縦書き。 平成 2025年 １２月 コーヒー ちょっと （注）を 東京・大阪 今〜後 注： です；と 何！ 『本』が 時―分 また…… 漢字 仮名"),
	strings.Fields("the offices of AVATAR, fluent (in) Voltaire's 1,234.50 I"),
	strings.Fields("Привет мир, Ελληνικά κείμενα"),
	strings.Fields("שלום עולם! (ספר) 12"),
	strings.Fields("السلام عليكم (كتاب) ١٢٣"),
}

// TestVertical compares the place of every character of vertical text with Chromium.
func TestVertical(t *testing.T) {
	fonts := []browserFont{{"JP", notoJP}, {"NotoSans", notoDir + "NotoSans-Regular.ttf"}, {"NotoNaskhArabic", notoDir + "NotoNaskhArabic-Regular.ttf"}, {"NotoSansHebrew", notoDir + "NotoSansHebrew-Regular.ttf"}}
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
			x = x.Instance(font.Variation{Tag: "wght", Value: 400}) // what CSS asks for
		}
		loaded = append(loaded, x)
	}
	n := 2000
	if testing.Short() {
		n = 100
	}
	r := rand.New(rand.NewPCG(*seed, 20))
	cases := make([]browserCase, n)
	for i := range cases {
		c := &cases[i]
		c.Size, c.Width = float32(10+r.IntN(30)), float32(80+r.IntN(500))
		c.style = forma.Style{Font: loaded[0], Fallback: loaded[1:], Size: c.Size, Language: "ja"}
		c.Lang = "ja" // without it, line-break:strict does nothing in Chromium 153
		c.p = forma.Paragraph{Width: c.Width, Writing: forma.VerticalRL, FullWidth: true}
		c.CSS = "text-spacing-trim:space-all;line-break:strict;writing-mode:vertical-rl;"
		if r.IntN(3) == 0 {
			c.p.Writing, c.CSS = forma.VerticalLR, "text-spacing-trim:space-all;line-break:strict;writing-mode:vertical-lr;"
		}
		orientation := r.IntN(7)
		switch orientation {
		case 0:
			c.style.Orientation, c.CSS = forma.Upright, c.CSS+"text-orientation:upright;"
		case 1:
			c.style.Orientation, c.CSS = forma.Sideways, c.CSS+"text-orientation:sideways;"
		case 2:
			c.p.Writing, c.CSS = forma.Horizontal, "text-spacing-trim:space-all;line-break:strict;"
		}
		if r.IntN(4) == 0 {
			c.p.Align, c.CSS = forma.Center, c.CSS+"text-align:center;"
		}
		a := r.IntN(len(verticalWords))
		if orientation == 0 {
			a %= 3
		}
		if r.IntN(4) == 0 && a < 3 {
			c.style.LetterSpacing, c.CSS = 2, c.CSS+"letter-spacing:2px;"
		}
		var b strings.Builder
		for range 1 + r.IntN(25) {
			w := verticalWords[0]
			if r.IntN(3) == 0 {
				w = verticalWords[a]
			}
			b.WriteString(w[r.IntN(len(w))])
			if a != 0 || r.IntN(4) == 0 {
				b.WriteString(" ")
			}
		}
		c.Text = strings.TrimRight(b.String(), " ")
	}
	var e forma.Engine
	bad := 0
	by := map[string]int{}
	for i, want := range browse(t, fonts, cases) {
		c := &cases[i]
		// To the coordinates of the layout.
		for _, w := range want.Chars {
			if w != nil && c.p.Writing != forma.Horizontal {
				line := -w[0]
				if c.p.Writing == forma.VerticalLR {
					line = w[0]
				}
				*w = [4]float32{w[2], w[3], line}
			}
		}
		if msg := compareLayout(e.Layout(c.Text, c.style, c.p), c, &want); msg != "" {
			by[c.CSS]++
			if bad++; bad <= 12 {
				t.Logf("%d: %s\n%q\nsize %g width %g %s", i, msg, c.Text, c.Size, c.Width, c.CSS)
			}
		}
	}
	if t.Logf("%d of %d differ %v", bad, len(cases), by); bad*100 > len(cases) {
		t.Error("too many differences")
	}
}
