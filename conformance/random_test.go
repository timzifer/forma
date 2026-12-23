package conformance

import (
	"flag"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/ucd"
	"github.com/timzifer/forma/shaping"
)

var (
	seed    = flag.Uint64("seed", 1, "of the random texts")
	perFont = flag.Int("texts", 24, "random texts for each font and script")
	only    = flag.String("only", "", "fonts whose path contains this")
)

// scriptsOf lists the characters of a font by script. Those of all scripts and
// marks that fit anywhere are under "".
func scriptsOf(cs []rune) map[string][]rune {
	out := map[string][]rune{}
	for _, r := range cs {
		s := ucd.Lookup(r).Script.Tag()
		if s == "Zyyy" || s == "Zinh" || s == "Zzzz" {
			s = ""
		}
		out[s] = append(out[s], r)
	}
	return out
}

func randomText(r *rand.Rand, own, common []rune) string {
	var b strings.Builder
	for range 1 + r.IntN(14) {
		switch n := r.IntN(40); {
		case n == 0 && len(common) > 0:
			b.WriteRune(common[r.IntN(len(common))])
		case n == 1:
			b.WriteRune([]rune{0x200C, 0x200D, 0x25CC, 0x34F, 0x2060, 0xFE0F}[r.IntN(6)])
		case n < 4:
			b.WriteByte(' ')
		default:
			b.WriteRune(own[r.IntN(len(own))])
		}
	}
	return b.String()
}

// characters lists what a font has glyphs for.
func characters(f *font.Font) (out []rune) {
	for r := rune(0x20); r <= 0x10FFFF; r++ {
		if f.Glyph(r) != 0 {
			out = append(out, r)
		}
	}
	return out
}

// randomCases makes texts for each script of a font.
func randomCases(t testing.TB, file string) (cases []shapeCase) {
	c := shapeCase{font: file}
	f := c.load(t)
	if f == nil {
		return nil
	}
	// By what the font is and not where, so that a failure is the same on every
	// machine.
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	h := fnv.New64a()
	h.Write(data)
	r := rand.New(rand.NewPCG(*seed, h.Sum64()))
	by := scriptsOf(characters(f))
	var names []string
	for s := range by {
		names = append(names, s)
	}
	slices.Sort(names)
	for _, s := range names {
		if s == "" && len(names) > 1 || s == "Hani" && len(names) > 3 {
			continue
		}
		for i := range *perFont {
			x := c
			x.name = fmt.Sprintf("%s:%s:%d", filepath.Base(file), s, i)
			x.text = randomText(r, by[s], by[""])
			x.script = s
			if i%8 == 7 {
				x.direction = "ttb"
			}
			if i%5 == 4 {
				// The middle of a text.
				a := []rune(x.text)
				x.start = len(string(a[:len(a)/3]))
				x.end = len(string(a[:len(a)-len(a)/4]))
			}
			if i%6 == 5 {
				x.features = []shaping.Feature{{Tag: shaping.MakeTag("liga"), Value: 0}, {Tag: shaping.MakeTag("frac"), Value: 1},
					{Tag: shaping.MakeTag("smcp"), Value: 1, Start: 2, End: 9}}
			}
			cases = append(cases, x)
		}
	}
	return cases
}

// TestRandom shapes random texts in the scripts of all fonts there are.
func TestRandom(t *testing.T) {
	var n tally
	for _, file := range allFonts(t) {
		if strings.Contains(file, *only) && randomExceptions[filepath.Base(file)] == "" {
			compare(t, randomCases(t, file), &n)
		}
	}
	n.report(t)
}

// TestTexts shapes the lines of real texts.
func TestTexts(t *testing.T) {
	dir := filepath.Join(filepath.Dir(reference()), "perf_reference")
	texts, _ := filepath.Glob(filepath.Join(dir, "texts", "*"))
	fonts, _ := filepath.Glob(filepath.Join(dir, "fonts", "*"))
	var n tally
	for _, text := range texts {
		b, err := os.ReadFile(text)
		if err != nil {
			t.Fatal(err)
		}
		lines := slices.DeleteFunc(strings.Split(string(b), "\n"), func(s string) bool { return strings.TrimSpace(s) == "" })
		if len(lines) > 150 {
			lines = lines[:150]
		}
		for _, f := range fonts {
			var cases []shapeCase
			for i, l := range lines {
				cases = append(cases, shapeCase{name: fmt.Sprintf("%s:%d", filepath.Base(text), i), font: f, text: l})
			}
			compare(t, cases, &n)
		}
	}
	n.report(t)
}
