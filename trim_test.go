package forma

import (
	"math/rand/v2"
	"os"
	"testing"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/shaping"
)

func japanese(t testing.TB) Style {
	data, err := os.ReadFile("fonts/cjk/notosansjp/notosansjp.ttf")
	if err != nil {
		t.Skip(err) // it belongs to another module
	}
	f, err := font.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return Style{Font: f, Size: 20}
}

func TestTrim(t *testing.T) {
	st := japanese(t)
	large := st
	large.Size = 40
	own := st
	own.Features = []shaping.Feature{{Tag: halt, Value: 1}}
	for name, c := range map[string]struct {
		text  string
		style Style
		spans []Span
		p     Paragraph
		width float32
		lines int
	}{
		"alone":         {"字「字」字", st, nil, Paragraph{}, 100, 1},
		"closing":       {"字」。字", st, nil, Paragraph{}, 70, 1},
		"opening":       {"「（字", st, nil, Paragraph{}, 50, 1},
		"between":       {"」「", st, nil, Paragraph{}, 30, 1},
		"dot":           {"」・「", st, nil, Paragraph{}, 40, 1},
		"question":      {"」？「", st, nil, Paragraph{}, 60, 1},
		"vertical":      {"字」。「字", st, nil, Paragraph{Writing: VerticalRL}, 80, 1},
		"full":          {"字」。字", st, nil, Paragraph{FullWidth: true}, 80, 1},
		"cells":         {"」。", st, nil, Paragraph{Cell: 10}, 40, 1},
		"own feature":   {"字」字", own, nil, Paragraph{}, 50, 1},
		"styles":        {"字」「字", st, []Span{{6, 12, large}}, Paragraph{}, 100, 1},
		"end":           {"字字」字", st, nil, Paragraph{Width: 50}, 50, 2},
		"end with room": {"字字」字", st, nil, Paragraph{Width: 60}, 60, 2},
		"begin":         {"字字」「字字", st, nil, Paragraph{Width: 60}, 60, 2},
		"right":         {"」。", st, nil, Paragraph{Direction: RTL}, 40, 1},
	} {
		l := new(Engine).LayoutSpans(c.text, c.style, c.spans, c.p)
		check(t, l)
		if m := l.Metrics(); !near(m.Width, c.width) || m.Lines != c.lines {
			t.Errorf("%s: %g wide in %d lines, want %g in %d", name, m.Width, m.Lines, c.width, c.lines)
		}
	}
	// The empty half of an opening bracket is in front of it, so that its glyph moves.
	l := new(Engine).Layout("「「", st, Paragraph{})
	if gs := l.Runs()[0].Glyphs; !near(gs[1].X, 10) {
		t.Errorf("the glyph is at %g", gs[1].X)
	}
	if c := l.Caret(Position{Offset: 3}); !near(c.X, 20) {
		t.Errorf("the caret is at %g", c.X)
	}

	// Lines hold what they should, and nothing is left behind from line to line.
	r := rand.New(rand.NewPCG(1, 2))
	var e Engine
	set := []rune("字字か」。（「、・　a (")
	for range 3000 {
		text := make([]rune, 1+r.IntN(30))
		for i := range text {
			text[i] = set[r.IntN(len(set))]
		}
		p := Paragraph{Width: float32(20 + r.IntN(120)), Wrap: Wrap(r.IntN(3)), Align: Align(r.IntN(6)), Writing: Writing(r.IntN(3))}
		l := e.Layout(string(text), st, p)
		check(t, l)
		for _, ln := range l.Lines() {
			if ln.Width > p.Width+.1 && p.Wrap != WholeWords && ln.End-ln.Start > 4 {
				t.Fatalf("%q: %q is %g wide in %+v", string(text), string(text), ln.Width, p)
			}
		}
	}
	p := Paragraph{Width: 90}
	e.Into(l, "日本」。「字か」（字）、「字", st, nil, p)
	if n := testing.AllocsPerRun(20, func() { e.Into(l, "日本」。「字か」（字）、「字", st, nil, p) }); n != 0 {
		t.Errorf("%g allocations", n)
	}
}

func BenchmarkTrim(b *testing.B) {
	st := japanese(b)
	for name, full := range map[string]bool{"trim": false, "full": true} {
		b.Run(name, func(b *testing.B) {
			var e Engine
			var l Layout
			for b.Loop() {
				e.Into(&l, "日本語の「文章」、縦書き。（注）を東京・大阪「今後」。です；と何！", st, nil, Paragraph{Width: 300, FullWidth: full})
			}
		})
	}
}
