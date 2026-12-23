package segment

import (
	"testing"
)

func TestBreaks(t *testing.T) {
	var g Segmenter
	marks := func(s string, b Break) string {
		out := ""
		for i, x := range g.Breaks(nil, s) {
			if x&b != 0 {
				out += "|"
			}
			if i < len(s) {
				out += s[i : i+1]
			}
		}
		return out
	}
	for _, c := range []struct {
		b       Break
		s, want string
	}{
		{Grapheme, "ae\u0301👨‍👩‍👧🇩🇪x", "|a|e\u0301|👨‍👩‍👧|🇩🇪|x|"},
		{Grapheme, "क्षि", "|क्षि|"},
		{Word, "Don't stop, 3.14!", "|Don't| |stop|,| |3.14|!|"},
		{Line, "one two-three (four)", "one |two-|three |(four)|"},
		{Line, "日本語。", "日|本|語。|"},
		{Must, "a\r\nb\n", "a\r\n|b\n|"},
		{Line, "", "|"},
	} {
		if got := marks(c.s, c.b); got != c.want {
			t.Errorf("%q: got %q, want %q", c.s, got, c.want)
		}
	}
}

func TestAllocs(t *testing.T) {
	var g Segmenter
	s := "Text with ünïcode, 日本語 and 👨‍👩‍👧."
	dst := g.Breaks(nil, s)
	if n := testing.AllocsPerRun(100, func() { dst = g.Breaks(dst, s) }); n != 0 {
		t.Errorf("%v allocations", n)
	}
}

func FuzzBreaks(f *testing.F) {
	f.Add("a\u200d👩\r\n")
	f.Fuzz(func(t *testing.T, s string) {
		var g Segmenter
		b := g.Breaks(nil, s)
		for i := 0; i < len(s); {
			n := NextGrapheme(s[i:])
			if n <= 0 || b[i]&Grapheme == 0 {
				t.Fatalf("no grapheme at %d of %q", i, s)
			}
			i += n
		}
	})
}

func BenchmarkBreaks(b *testing.B) {
	for name, s := range map[string]string{
		"english": "The quick brown fox jumps over the lazy dog, and then it runs back through the woods.",
		"mixed":   "Grüße aus 日本語, שלום and 👨‍👩‍👧 for 3.50 €.",
	} {
		b.Run(name, func(b *testing.B) {
			var g Segmenter
			var dst []Break
			b.SetBytes(int64(len(s)))
			b.ReportAllocs()
			for b.Loop() {
				dst = g.Breaks(dst, s)
			}
		})
	}
}
