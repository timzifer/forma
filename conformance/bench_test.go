package conformance

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-text/typesetting/di"
	gotextfont "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
	gotext "github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/shaping"
)

var rounds = flag.Int("rounds", 0, "how often TestSpeed measures")

// The texts and fonts of the benchmarks of HarfBuzz. TestSpeed measures
// HarfBuzz itself with the same.
type bench struct{ font, text, script, language string }

var benches = []bench{
	{"Roboto-Regular.ttf", "en-thelittleprince.txt", "Latn", "en"},
	{"Roboto-Regular.ttf", "en-words.txt", "Latn", "en"},
	{"Amiri-Regular.ttf", "fa-thelittleprince.txt", "Arab", "fa"},
	{"NotoNastaliqUrdu-Regular.ttf", "fa-thelittleprince.txt", "Arab", "fa"},
}

func perfPath(kind, name string) string {
	return filepath.Join(filepath.Dir(reference()), "perf_reference", kind, name)
}

func perfFile(b testing.TB, kind, name string) []byte {
	data, err := os.ReadFile(perfPath(kind, name))
	if err != nil {
		b.Skip(err)
	}
	return data
}

func lines(data []byte) []string {
	var out []string
	for l := range strings.Lines(string(data)) {
		if l = strings.TrimRight(l, "\r\n"); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// forma returns a function that shapes each line of the text once and returns
// the number of glyphs. It has run once.
func (c bench) forma(b testing.TB) func() int {
	f, err := font.Parse(perfFile(b, "fonts", c.font))
	if err != nil {
		b.Fatal(err)
	}
	in := shaping.Input{Font: f, Script: shaping.MakeTag(c.script), Language: c.language}
	if c.script == "Arab" {
		in.Direction = shaping.RTL
	}
	var s shaping.Shaper
	var dst []shaping.Glyph
	ls := lines(perfFile(b, "texts", c.text))
	round := func() (n int) {
		for _, l := range ls {
			in.Text = l
			dst = s.Shape(dst[:0], &in)
			n += len(dst)
		}
		return n
	}
	round()
	return round
}

// goText is forma for go-text.
func (c bench) goText(b testing.TB) func() int {
	f, err := gotextfont.ParseTTF(bytes.NewReader(perfFile(b, "fonts", c.font)))
	if err != nil {
		b.Fatal(err)
	}
	in := gotext.Input{Face: f, Size: fixed.I(int(f.Upem())), Language: language.NewLanguage(c.language), Script: language.Latin}
	if c.script == "Arab" {
		in.Direction, in.Script = di.DirectionRTL, language.Arabic
	}
	var ls [][]rune
	for _, l := range lines(perfFile(b, "texts", c.text)) {
		ls = append(ls, []rune(l))
	}
	var s gotext.HarfbuzzShaper
	round := func() (n int) {
		for _, l := range ls {
			in.Text, in.RunEnd = l, len(l)
			n += len(s.Shape(in).Glyphs)
		}
		return n
	}
	round()
	return round
}

func BenchmarkShapeForma(b *testing.B)  { benchmark(b, bench.forma) }
func BenchmarkShapeGoText(b *testing.B) { benchmark(b, bench.goText) }

func benchmark(b *testing.B, engine func(bench, testing.TB) func() int) {
	for _, c := range benches {
		b.Run(c.font+"/"+c.text, func(b *testing.B) {
			round := engine(c, b)
			b.SetBytes(int64(len(perfFile(b, "texts", c.text))))
			b.ReportAllocs()
			n := 0
			for b.Loop() {
				n = round()
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/glyph")
		})
	}
}

// TestSpeed measures forma, HarfBuzz and go-text in turn, a round of all lines
// of a text each, and writes the time for a glyph: of the fastest round, the
// median and the slowest tenth. HarfBuzz is called from Python. What a call
// costs without a text is measured in each round and taken off; the share is
// written too.
func TestSpeed(t *testing.T) {
	if *rounds == 0 {
		t.Skip("only with -rounds")
	}
	o := theOracle(t)
	t.Logf("%s, %s/%s, HarfBuzz %s, %d rounds", runtime.Version(), runtime.GOOS, runtime.GOARCH, o.version, *rounds)
	for _, c := range benches {
		direction := "ltr"
		if c.script == "Arab" {
			direction = "rtl"
		}
		ask := []question{{"kind": "time", "font": perfPath("fonts", c.font), "lines": lines(perfFile(t, "texts", c.text)),
			"script": c.script, "language": c.language, "direction": direction}}
		var calls []float64
		harfbuzz := func() float64 {
			var a []struct{ NS, Glyphs, Calls float64 }
			o.ask(t, ask, &a)
			calls = append(calls, a[0].Calls/a[0].NS)
			return (a[0].NS - a[0].Calls) / a[0].Glyphs
		}
		timed := func(round func() int) func() float64 {
			return func() float64 {
				start := time.Now()
				n := round()
				return float64(time.Since(start).Nanoseconds()) / float64(n)
			}
		}
		names := []string{"HarfBuzz", "forma", "go-text"}
		engines := []func() float64{harfbuzz, timed(c.forma(t)), timed(c.goText(t))}
		harfbuzz()
		var ns [3][]float64
		for range *rounds {
			for i, f := range engines {
				ns[i] = append(ns[i], f())
			}
		}
		slices.Sort(calls)
		t.Logf("%s, %s (%.0f%% of the time of HarfBuzz taken off for calls)", c.font, c.text, 100*calls[len(calls)/2])
		for i, v := range ns {
			slices.Sort(v)
			t.Logf("  %-8s best %6.1f  median %6.1f  90%% %6.1f ns/glyph, %.2f of HarfBuzz", names[i], v[0], v[len(v)/2], v[len(v)*9/10], v[len(v)/2]/ns[0][len(v)/2])
		}
	}
}
