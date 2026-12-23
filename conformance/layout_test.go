package conformance

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
)

type browserFont struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type browserCase struct {
	Text  string  `json:"text"`
	Size  float32 `json:"size"`
	Width float32 `json:"width"`
	CSS   string  `json:"css"`
	Dir   string  `json:"dir"`

	style forma.Style
	p     forma.Paragraph
}

type browserResult struct {
	Chars         []*[3]float32
	Width, Height float32
}

const notoDir = "/usr/share/fonts/truetype/noto/"

// browse lays out cases with Chromium.
func browse(t *testing.T, fonts []browserFont, cases []browserCase) (out []browserResult) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	dir := t.TempDir()
	in, res := filepath.Join(dir, "in.json"), filepath.Join(dir, "out.json")
	data, err := json.Marshal(map[string]any{"fonts": fonts, "cases": cases})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if msg, err := exec.Command("node", "oracle/browser.js", in, res).CombinedOutput(); err != nil {
		t.Skipf("no browser: %v\n%s", err, msg)
	}
	if data, err = os.ReadFile(res); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// There are no slashes: Chromium has rules of its own for addresses.
var layoutWords = [][]string{
	strings.Fields("the offices of AVATAR, fluent (in) Voltaire's 1,234.50 well-known co-operation a I “quoted” e.g. Donaudampfschifffahrt naïve 50% $20"),
	strings.Fields("السلام عليكم ورحمة الله وبركاته، (كتاب) ١٢٣ مُحَمَّد الإنترنت؟ لا"),
	strings.Fields("नमस्ते दुनिया क्षत्रिय हिन्दी। में कार्य श्री १२३"),
	strings.Fields("שלום עולם! בְּרֵאשִׁית (ספר) 12"),
	strings.Fields("Привет мир, Ελληνικά κείμενα"),
}

func layoutCases(n int, seed uint64, base forma.Style) []browserCase {
	r := rand.New(rand.NewPCG(seed, 1))
	cases := make([]browserCase, n)
	for i := range cases {
		c := &cases[i]
		c.Size = float32(10 + r.IntN(30))
		c.style = base
		c.style.Size = c.Size
		var b strings.Builder
		a, z := r.IntN(len(layoutWords)), r.IntN(len(layoutWords))
		for range 1 + r.IntN(25) {
			w := layoutWords[a]
			if r.IntN(3) == 0 {
				w = layoutWords[z]
			}
			b.WriteString(w[r.IntN(len(w))])
			switch r.IntN(20) {
			case 0:
				b.WriteString("  ")
			case 1:
				if rtl := a == 1 || a == 3 || z == 1 || z == 3; rtl {
					// Chromium carries the direction of brackets from one
					// paragraph to the next.
					b.WriteString(" ")
				} else {
					b.WriteString("\n")
				}
			default:
				b.WriteString(" ")
			}
		}
		c.Text = strings.TrimRight(b.String(), " \n")
		c.Width = float32(60 + r.IntN(500))
		c.p.Width = c.Width
		if r.IntN(4) == 0 && a != 1 && z != 1 && a != 2 && z != 2 { // Forma does not tear Arabic nor conjuncts apart
			c.style.LetterSpacing = float32(r.IntN(9)) / 4
			c.CSS += fmt.Sprintf("letter-spacing:%gpx;", c.style.LetterSpacing)
		}
		if r.IntN(4) == 0 {
			c.style.WordSpacing = float32(r.IntN(9)) / 2
			c.CSS += fmt.Sprintf("word-spacing:%gpx;", c.style.WordSpacing)
		}
		switch r.IntN(5) {
		case 0:
			c.p.Align, c.CSS = forma.Center, c.CSS+"text-align:center;"
		case 1:
			c.p.Align, c.CSS = forma.End, c.CSS+"text-align:end;"
		case 2:
			c.p.Align, c.CSS = forma.Justify, c.CSS+"text-align:justify;"
		}
	}
	return cases
}

// TestLayout compares the place of every character with Chromium.
func TestLayout(t *testing.T) {
	var fonts []browserFont
	var loaded []*font.Font
	for _, n := range []string{"NotoSans", "NotoNaskhArabic", "NotoSansDevanagari", "NotoSansHebrew"} {
		p := notoDir + n + "-Regular.ttf"
		data, err := os.ReadFile(p)
		if err != nil {
			t.Skip("no Noto fonts")
		}
		f, err := font.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		fonts, loaded = append(fonts, browserFont{n, p}), append(loaded, f)
	}
	n := 3000
	if testing.Short() {
		n = 100
	}
	cases := layoutCases(n, 1, forma.Style{Font: loaded[0], Fallback: loaded[1:]})
	var e forma.Engine
	bad := 0
	for i, want := range browse(t, fonts, cases) {
		c := &cases[i]
		l := e.Layout(c.Text, c.style, c.p)
		if msg := compareLayout(l, c, &want); msg != "" {
			if bad++; bad <= 5 {
				t.Logf("%d: %s\n%q\nsize %g width %g %s", i, msg, c.Text, c.Size, c.Width, c.CSS)
			}
		}
	}
	// What remains is kerning next to quotation marks, which Chromium gives
	// another script, and lines of a part of a word and a space.
	if t.Logf("%d of %d differ", bad, len(cases)); bad*100 > len(cases) {
		t.Error("too many differences")
	}
}

func compareLayout(l *forma.Layout, c *browserCase, want *browserResult) string {
	k, line, top := 0, 0, float32(-1e9)
	for at, r := range c.Text {
		w := want.Chars[k]
		k++
		if w == nil || r == '\n' || r == ' ' || l.Previous(l.Next(at)) != at {
			continue
		}
		// Forma divides a ligature of lam and alef between them, and Chromium
		// does not.
		if strings.ContainsRune("اأإآ", r) && strings.HasSuffix(c.Text[:at], "ل") {
			continue
		}
		got := l.Caret(forma.Position{Offset: at})
		if w[2] > top+c.Size/2 { // the browser begins a line
			if top = w[2]; at > 0 && got.Line == line {
				return fmt.Sprintf("the browser breaks before %q", c.Text[at:min(at+20, len(c.Text))])
			}
			line = got.Line
		} else if got.Line != line {
			return fmt.Sprintf("a break before %q", c.Text[at:min(at+20, len(c.Text))])
		}
		x := w[0]
		if got.RTL {
			x = w[1]
		}
		if d := got.X - x; d > 0.6 || d < -0.6 {
			return fmt.Sprintf("%q is at %g, in the browser at %g", c.Text[at:min(at+12, len(c.Text))], got.X, x)
		}
	}
	return ""
}
