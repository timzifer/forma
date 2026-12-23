package shaping

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/testfonts"
)

func parse(t testing.TB, data []byte) *font.Font {
	t.Helper()
	f, err := font.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

type sample struct {
	name   string
	font   []byte
	script string
	dir    Direction
	text   string
}

var samples = []sample{
	{"latin", testfonts.Sans, "Latn", LTR, "The quick brown fox: AVATAR, office, e\u0301t\u00e9."},
	{"arabic", testfonts.Arabic, "Arab", RTL, "السلام عليكم ورحمة الله"},
	{"devanagari", testfonts.Devanagari, "Deva", LTR, "क्षत्रिय हिन्दी में र्कि"},
	{"variable", testfonts.Variable, "Latn", TTB, "abc"},
}

func (c *sample) input(t testing.TB) *Input {
	return &Input{Font: parse(t, c.font), Text: c.text, Script: MakeTag(c.script), Direction: c.dir, Language: "en"}
}

func show(gs []Glyph) string {
	var b strings.Builder
	for _, g := range gs {
		fmt.Fprintf(&b, "%d@%d ", g.Cluster, g.XAdvance)
	}
	return strings.TrimSpace(b.String())
}

// The results themselves are compared with HarfBuzz in conformance; here are
// only some of the things that the API promises.
func TestShape(t *testing.T) {
	var s Shaper
	f := parse(t, testfonts.Sans)
	shape := func(in Input) []Glyph {
		in.Font, in.Script = f, MakeTag("Latn")
		return s.Shape(nil, &in)
	}
	if got := show(shape(Input{Text: "abc", Start: 1, End: 2})); got != "1@615" {
		t.Errorf("part: %s", got)
	}
	if got := shape(Input{Text: "abc", Start: 3}); got != nil {
		t.Errorf("nothing: %v", got)
	}
	if got := shape(Input{Text: "e\u0301"}); len(got) != 1 || got[0].GID != f.Glyph('é') {
		t.Errorf("accent: %v", got)
	}
	kerned, plain := shape(Input{Text: "AV"}), shape(Input{Text: "AV", Features: []Feature{{Tag: MakeTag("kern")}}})
	if kerned[0].XAdvance >= plain[0].XAdvance || kerned[1].Flags&UnsafeToBreak == 0 || plain[1].Flags != 0 {
		t.Errorf("kerning: %v and %v", kerned, plain)
	}
	if got := shape(Input{Text: "a\xffb"}); len(got) != 3 || got[1].Cluster != 1 {
		t.Errorf("not UTF-8: %v", got)
	}
	if got := s.Shape(kerned[:1], &Input{Font: f, Text: "x"}); len(got) != 2 || got[0] != kerned[0] {
		t.Errorf("appended: %v", got)
	}
	// Glyphs go from left to right also where the text does not.
	if gs := s.Shape(nil, samples[1].input(t)); gs[0].Cluster <= gs[len(gs)-1].Cluster {
		t.Errorf("arabic: %s", show(gs))
	}
}

func TestAllocs(t *testing.T) {
	var s Shaper
	var dst []Glyph
	for _, c := range samples {
		in := c.input(t)
		in.Features = []Feature{{Tag: MakeTag("liga"), Value: 1, Start: 1, End: 3}}
		dst = s.Shape(dst[:0], in)
		if n := testing.AllocsPerRun(20, func() { dst = s.Shape(dst[:0], in) }); n != 0 {
			t.Errorf("%s: %v allocations", c.name, n)
		}
	}
}

// Breaking at a safe place and shaping the parts gives the same.
func checkBreaks(t *testing.T, in *Input) {
	var s Shaper
	all := s.Shape(nil, in)
	if in.Direction&1 != 0 {
		return
	}
	for i := 1; i < len(all); i++ {
		if all[i].Flags&UnsafeToBreak != 0 || all[i].Cluster == all[i-1].Cluster {
			continue
		}
		a, b := *in, *in
		a.End, b.Start = int(all[i].Cluster), int(all[i].Cluster)
		if a.End == 0 {
			continue
		}
		parts := s.Shape(s.Shape(nil, &a), &b)
		if len(parts) != len(all) {
			t.Fatalf("%q at %d: %v, and in one %v", in.Text, a.End, parts, all)
		}
		for k := range all {
			parts[k].Flags = all[k].Flags
			if parts[k] != all[k] {
				t.Fatalf("%q at %d: glyph %d: %v, and in one %v", in.Text, a.End, k, parts[k], all[k])
			}
		}
	}
}

func TestSafeBreaks(t *testing.T) {
	for _, c := range samples {
		checkBreaks(t, c.input(t))
	}
}

var fuzzScripts = []string{"Latn", "Arab", "Deva", "Hebr", "Hang", "Thai", "Khmr", "Mymr", "Tibt", "Beng", "Syrc", "Zyyy"}

func check(t *testing.T, gs []Glyph, text string) {
	for i, g := range gs {
		if g.Cluster < 0 || int(g.Cluster) >= len(text) {
			t.Fatalf("%q: glyph %d is for %d", text, i, g.Cluster)
		}
	}
	for i := 1; i < len(gs); i++ {
		if gs[0].Cluster <= gs[len(gs)-1].Cluster != (gs[i-1].Cluster <= gs[i].Cluster) && gs[i-1].Cluster != gs[i].Cluster {
			t.Fatalf("%q: clusters go back at glyph %d", text, i)
		}
	}
}

func FuzzText(f *testing.F) {
	for i, c := range samples {
		f.Add(c.text, uint8(i), uint8(i), uint8(c.dir))
	}
	f.Add("\u0905\u0945\u200d\u25cc", uint8(2), uint8(2), uint8(0))
	fonts := make([]*font.Font, len(testfonts.All))
	for i, data := range testfonts.All {
		fonts[i] = parse(f, data)
	}
	var s Shaper
	f.Fuzz(func(t *testing.T, text string, which, script, dir uint8) {
		if len(text) > 2000 {
			return
		}
		in := &Input{Font: fonts[int(which)%len(fonts)], Text: text, Script: MakeTag(fuzzScripts[int(script)%len(fuzzScripts)]), Direction: Direction(dir % 4)}
		check(t, s.Shape(nil, in), text)
	})
}

func FuzzDamage(f *testing.F) {
	f.Add(uint8(0), []byte{0, 1, 2, 3, 4})
	var s Shaper
	f.Fuzz(func(t *testing.T, which uint8, edits []byte) {
		c := &samples[int(which)%len(samples)]
		data := bytes.Clone(c.font)
		for ; len(edits) >= 4; edits = edits[4:] {
			data[(int(edits[0])<<16|int(edits[1])<<8|int(edits[2]))%len(data)] = edits[3]
		}
		if x, err := font.Parse(data); err == nil {
			in := &Input{Font: x, Text: c.text, Script: MakeTag(c.script), Direction: c.dir}
			check(t, s.Shape(nil, in), in.Text)
			in.Font = x.Instance(font.Variation{Tag: "wght", Value: 650})
			check(t, s.Shape(nil, in), in.Text)
		}
	})
}

func BenchmarkShape(b *testing.B) {
	for _, c := range samples {
		b.Run(c.name, func(b *testing.B) {
			var s Shaper
			in := c.input(b)
			dst := s.Shape(nil, in)
			b.ReportAllocs()
			b.SetBytes(int64(len(c.text)))
			for b.Loop() {
				dst = s.Shape(dst[:0], in)
			}
		})
	}
}

func TestScriptOf(t *testing.T) {
	for s, want := range map[string]string{"(abc": "Latn", "1 \u0301سلام": "Arab", "नमस्ते": "Deva"} {
		if got := ScriptOf(s).String(); got != want {
			t.Errorf("%q: %s, want %s", s, got, want)
		}
	}
	if ScriptOf("12 !") != 0 {
		t.Error("digits have a script")
	}
}
