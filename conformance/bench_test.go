package conformance

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-text/typesetting/di"
	gotextfont "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
	gotext "github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/shaping"
)

// The texts and fonts of the benchmarks of HarfBuzz. oracle/bench.py measures
// HarfBuzz itself with the same.
var benches = []struct{ font, text, script, language string }{
	{"Roboto-Regular.ttf", "en-thelittleprince.txt", "Latn", "en"},
	{"Roboto-Regular.ttf", "en-words.txt", "Latn", "en"},
	{"Amiri-Regular.ttf", "fa-thelittleprince.txt", "Arab", "fa"},
	{"NotoNastaliqUrdu-Regular.ttf", "fa-thelittleprince.txt", "Arab", "fa"},
}

func perfFile(b *testing.B, kind, name string) []byte {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(reference()), "perf_reference", kind, name))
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

func BenchmarkShapeForma(b *testing.B) {
	for _, c := range benches {
		b.Run(c.font+"/"+c.text, func(b *testing.B) {
			f, err := font.Parse(perfFile(b, "fonts", c.font))
			if err != nil {
				b.Fatal(err)
			}
			text := perfFile(b, "texts", c.text)
			in := shaping.Input{Font: f, Script: shaping.MakeTag(c.script), Language: c.language}
			if c.script == "Arab" {
				in.Direction = shaping.RTL
			}
			var s shaping.Shaper
			var dst []shaping.Glyph
			ls, n := lines(text), 0
			for _, l := range ls {
				in.Text = l
				dst = s.Shape(dst[:0], &in)
				n += len(dst)
			}
			b.SetBytes(int64(len(text)))
			b.ReportAllocs()
			for b.Loop() {
				for _, l := range ls {
					in.Text = l
					dst = s.Shape(dst[:0], &in)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/glyph")
		})
	}
}

func BenchmarkShapeGoText(b *testing.B) {
	for _, c := range benches {
		b.Run(c.font+"/"+c.text, func(b *testing.B) {
			f, err := gotextfont.ParseTTF(bytes.NewReader(perfFile(b, "fonts", c.font)))
			if err != nil {
				b.Fatal(err)
			}
			text := perfFile(b, "texts", c.text)
			in := gotext.Input{Face: f, Size: fixed.I(int(f.Upem())), Language: language.NewLanguage(c.language), Script: language.Latin}
			if c.script == "Arab" {
				in.Direction, in.Script = di.DirectionRTL, language.Arabic
			}
			var ls [][]rune
			for _, l := range lines(text) {
				ls = append(ls, []rune(l))
			}
			var s gotext.HarfbuzzShaper
			n := 0
			for _, l := range ls {
				in.Text, in.RunEnd = l, len(l)
				n += len(s.Shape(in).Glyphs)
			}
			b.SetBytes(int64(len(text)))
			b.ReportAllocs()
			for b.Loop() {
				for _, l := range ls {
					in.Text, in.RunEnd = l, len(l)
					s.Shape(in)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/glyph")
		})
	}
}
