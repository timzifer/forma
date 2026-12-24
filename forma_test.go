package forma

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/testfonts"
	"github.com/timzifer/forma/segment"
	"github.com/timzifer/forma/shaping"
)

func load(tb testing.TB, data []byte) *font.Font {
	tb.Helper()
	f, err := font.Parse(data)
	if err != nil {
		tb.Fatal(err)
	}
	return f
}

func style16(tb testing.TB) Style {
	return Style{Font: load(tb, testfonts.Sans), Fallback: []*font.Font{load(tb, testfonts.Arabic), load(tb, testfonts.Devanagari)}, Size: 16}
}

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 0.01 }

// check tests what is true of every layout.
func check(t *testing.T, l *Layout) {
	t.Helper()
	text := l.Text()
	at, bottom := 0, float32(math.Inf(-1))
	if len(l.lines) == 0 {
		t.Fatal("no lines")
	}
	for i, ln := range l.lines {
		if ln.Start != at || ln.End < ln.Start || ln.Next < ln.End {
			t.Fatalf("line %d has %d to %d, next %d, after %d", i, ln.Start, ln.End, ln.Next, at)
		}
		at = ln.Next
		top, end := ln.Top(), ln.Bottom()
		if l.writing == VerticalLR {
			top, end = -end, -top
		}
		if top < bottom-0.01 && l.styles[0].LineHeight == 0 {
			t.Fatalf("line %d starts at %g above %g", i, top, bottom)
		}
		bottom = end
		covered := make([]bool, ln.End-ln.Start)
		x := float32(math.Inf(-1))
		for _, b := range l.boxesOf(&ln) {
			if b.x < x-0.01 && b.width >= 0 {
				t.Fatalf("line %d: box at %g after %g", i, b.x, x)
			}
			x = b.x + b.width
			for k := b.start; k < b.end; k++ {
				if covered[int(k)-ln.Start] {
					t.Fatalf("byte %d is shown twice", k)
				}
				covered[int(k)-ln.Start] = true
			}
		}
		for k, c := range covered {
			if !c {
				t.Fatalf("byte %d of line %d %q is not shown", k, i, text[ln.Start:ln.End])
			}
		}
	}
	if at != len(text) && !l.truncated {
		t.Fatalf("the lines end at %d of %d", at, len(text))
	}
	for i := 0; i <= len(text); i++ {
		if l.breaks[i]&segment.Grapheme == 0 {
			continue
		}
		for _, up := range []bool{false, true} {
			p := Position{i, up}
			c := l.Caret(p)
			if c.X != c.X {
				t.Fatalf("caret of %v is %v", p, c)
			}
		}
	}
}

func lines(l *Layout) (out []string) {
	for _, ln := range l.Lines() {
		out = append(out, l.Text()[ln.Start:ln.End])
	}
	return out
}

func TestLines(t *testing.T) {
	var e Engine
	st := style16(t)
	wide := func(s string) float32 { return e.Layout(s, st, Paragraph{}).Metrics().Width }
	for _, c := range []struct {
		text string
		p    Paragraph
		want []string
	}{
		{"", Paragraph{}, []string{""}},
		{"\n", Paragraph{}, []string{"", ""}},
		{"a\r\nb\n\nc", Paragraph{}, []string{"a", "b", "", "c"}},
		{"one two three", Paragraph{Width: wide("one two")}, []string{"one two ", "three"}},
		{"one two three", Paragraph{Width: wide("one two") - 1}, []string{"one ", "two ", "three"}},
		{"one two   three", Paragraph{Width: wide("one two")}, []string{"one two   ", "three"}},
		{"incomprehensible", Paragraph{Width: wide("incomp") + 1}, []string{"incomp", "rehensi", "ble"}},
		{"incomprehensible a b", Paragraph{Width: wide("incomp"), Wrap: WholeWords}, []string{"incomprehensible ", "a b"}},
		{"an incomprehensible", Paragraph{Width: wide("an inco"), Wrap: Anywhere}, []string{"an inco", "mpreh", "ensible"}},
		{"one two three", Paragraph{Width: 10, Wrap: None}, []string{"one two three"}},
		{"one two three", Paragraph{Width: 1, MaxLines: 1}, []string{"o"}},
		{"in\u00ADcom\u00ADpre\u00ADhen\u00ADsi\u00ADble", Paragraph{Width: wide("incompre-")}, []string{"in\u00ADcom\u00ADpre\u00AD", "hen\u00ADsi\u00ADble"}},
		{"السلام عليكم ورحمة", Paragraph{Width: wide("السلام عليكم")}, []string{"السلام عليكم ", "ورحمة"}},
	} {
		l := e.Layout(c.text, st, c.p)
		check(t, l)
		if got := lines(l); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q at %g: %q, want %q", c.text, c.p.Width, got, c.want)
		}
	}
}

func TestEllipsis(t *testing.T) {
	var e Engine
	st := style16(t)
	for _, p := range []Paragraph{{Width: 100, Wrap: None}, {Width: 100, MaxLines: 1}, {Width: 60, MaxLines: 2}, {Width: 3, MaxLines: 1}} {
		p.Ellipsis = "…"
		l := e.Layout("many words that do not fit", st, p)
		check(t, l)
		m := l.Metrics()
		if !m.Truncated || m.Width > p.Width+0.01 && p.Width > 3 {
			t.Errorf("%+v: %+v", p, m)
		}
		last := l.lines[len(l.lines)-1]
		r := last.Runs[len(last.Runs)-1]
		if g := r.Glyphs[len(r.Glyphs)-1]; g.GID != st.Font.Glyph('…') || int(g.Cluster) != last.End {
			t.Errorf("%+v: the line ends with %+v", p, g)
		}
	}
	if l := e.Layout("room", st, Paragraph{Width: 100, MaxLines: 1, Ellipsis: "…"}); l.Metrics().Truncated || len(l.glyphs) != 4 {
		t.Error("the ellipsis is there without need")
	}
}

func TestAlign(t *testing.T) {
	var e Engine
	st := style16(t)
	for _, c := range []struct {
		text  string
		align Align
		left  bool
		right bool
	}{
		{"abc def", Start, true, false}, {"abc def", End, false, true}, {"abc def", Left, true, false}, {"abc def", Right, false, true},
		{"سلام", Start, false, true}, {"سلام", End, true, false}, {"سلام", Left, true, false}, {"سلام", Right, false, true},
	} {
		l := e.Layout(c.text, st, Paragraph{Width: 200, Align: c.align})
		ln := l.lines[0]
		if left, right := near(ln.X, 0), near(ln.X+ln.Width, 200); left != c.left || right != c.right {
			t.Errorf("%q %d: %g to %g", c.text, c.align, ln.X, ln.X+ln.Width)
		}
		first, last := ln.Runs[0], ln.Runs[len(ln.Runs)-1]
		if !near(first.X, ln.X) || !near(last.X+last.Width, ln.X+ln.Width) {
			t.Errorf("%q %d: runs from %g to %g, line from %g", c.text, c.align, first.X, last.X+last.Width, ln.X)
		}
	}
	for _, text := range []string{"some words that go to several lines of text", "كلمات كثيرة تذهب إلى عدة أسطر من النص"} {
		l := e.Layout(text, st, Paragraph{Width: 120, Align: Justify, Indent: 10})
		check(t, l)
		for i, ln := range l.lines {
			want := float32(120)
			if i == 0 {
				want = 110
			}
			if last := i == len(l.lines)-1; near(ln.Width, want) == last {
				t.Errorf("%q line %d is %g wide", text, i, ln.Width)
			}
		}
	}
}

func TestTabs(t *testing.T) {
	var e Engine
	l := e.Layout("a\tb\tc\td", style16(t), Paragraph{Tabs: []float32{50, 70}, TabWidth: 40})
	check(t, l)
	for i, x := range map[int]float32{2: 50, 4: 70, 6: 80} {
		if c := l.Caret(Position{Offset: i}); !near(c.X, x) {
			t.Errorf("%d is at %g, not at %g", i, c.X, x)
		}
	}
}

func TestCells(t *testing.T) {
	var e Engine
	l := e.Layout("a一b👍🏽e\u0301c", style16(t), Paragraph{Cell: 10})
	check(t, l)
	if w := l.Metrics().Width; !near(w, 80) {
		t.Errorf("the cells are %g wide", w)
	}
}

func TestCarets(t *testing.T) {
	var e Engine
	st := style16(t)
	l := e.Layout("abc سلام def", st, Paragraph{})
	check(t, l)
	// From left to right, each step goes further, and the way back is the same.
	p, x, n := Position{}, float32(-1), 0
	var seen []Position
	for {
		c := l.Caret(p)
		if c.X <= x {
			break
		}
		seen = append(seen, p)
		x = c.X
		if n++; n > 100 {
			t.Fatal("no end")
		}
		p = l.Right(p)
	}
	if n != 13 {
		t.Errorf("%d steps: %v", n, seen)
	}
	for i := len(seen) - 2; i >= 0; i-- {
		p = l.Left(p)
		if a, b := l.Caret(p), l.Caret(seen[i]); !near(a.X, b.X) {
			t.Fatalf("back at %v, not %v", p, seen[i])
		}
	}
	for _, p := range seen {
		c := l.Caret(p)
		if q := l.HitTest(c.X, c.Top+1); !near(l.Caret(q).X, c.X) {
			t.Errorf("%v at %g hits %v", p, c.X, q)
		}
	}
	// The selection of part of both directions is in two pieces.
	if r := l.Selection(2, 8); len(r) != 2 {
		t.Errorf("selection %v", r)
	}
	if r := l.Selection(0, len(l.text)); len(r) != 1 || !near(r[0].X1-r[0].X0, l.width) {
		t.Errorf("selection %v", r)
	}
	// Words.
	if a, b := l.Word(1); a != 0 || b != 3 {
		t.Errorf("word %d to %d", a, b)
	}
	if at := l.NextWord(3); at != 12 {
		t.Errorf("next word ends at %d", at)
	}
	if at := l.PreviousWord(len(l.text)); at != 13 {
		t.Errorf("previous word starts at %d", at)
	}
	// Lines.
	l = e.Layout("first\nsecond line", st, Paragraph{})
	q := l.Vertical(Position{Offset: 2}, l.Caret(Position{Offset: 2}).X, 1)
	if l.Caret(q).Line != 1 || l.LineStart(q).Offset != 6 || l.LineEnd(q).Offset != 17 {
		t.Errorf("down is %v", q)
	}
	if q := l.Right(Position{Offset: 5}); q.Offset != 6 {
		t.Errorf("after the line comes %v", q)
	}
	if q := l.Left(Position{Offset: 6}); q.Offset != 5 {
		t.Errorf("before the line comes %v", q)
	}
}

func TestFallback(t *testing.T) {
	var e Engine
	st := style16(t)
	l := e.LayoutSpans("ab नमस्ते cd سلام", st, []Span{{1, 2, Style{Font: st.Font, Size: 32}}}, Paragraph{})
	check(t, l)
	for _, r := range l.Runs() {
		for _, g := range r.Glyphs {
			if g.GID == 0 {
				t.Errorf("no glyph in %q", l.Text()[r.Start:r.End])
			}
		}
	}
	if r := l.Runs()[1]; r.Span != 0 || r.Size != 32 || r.Start != 1 || r.End != 2 {
		t.Errorf("the span is %+v", r)
	}
}

// TestReshape compares lines with those that are laid out alone.
func TestReshape(t *testing.T) {
	var e Engine
	st := style16(t)
	for _, text := range []string{"Voltaire's AVATAR offices flow fluently", "وعليكم السلام ورحمة الله وبركاته", "नमस्ते दुनिया कैसे हैं आप"} {
		for w := float32(20); w < 200; w += 7 {
			l := e.Layout(text, st, Paragraph{Width: w})
			check(t, l)
			for _, ln := range l.lines {
				s := strings.TrimRight(text[ln.Start:ln.End], " ")
				if ln.Start > 0 && text[ln.Start-1] != ' ' || ln.End < len(text) && text[ln.End-1] != ' ' {
					continue // within a word its neighbours count
				}
				if ln.Width > w+0.01 {
					t.Fatalf("%q is %g wide of %g", s, ln.Width, w)
				}
				if alone := e.Layout(s, st, Paragraph{}); !near(alone.width, ln.Width) {
					t.Fatalf("%q is %g wide, alone %g", s, ln.Width, alone.width)
				}
			}
		}
	}
}

var samples = []string{
	"The quick brown fox jumps over the lazy dog. ",
	"السلام عليكم ورحمة الله (abc) 123 ",
	"नमस्ते दुनिया ",
	"e\u0301\u0302 👨\u200D👩\u200D👧 \U0001F1E9\U0001F1EA 一二三。",
}

func TestAllocs(t *testing.T) {
	var e Engine
	var l Layout
	st := style16(t)
	text := strings.Repeat(strings.Join(samples, "\n"), 3)
	p := Paragraph{Width: 150, Align: Justify, MaxLines: 40, Ellipsis: "…"}
	var rects []Rect
	run := func() {
		p.Writing = (p.Writing + 1) % 3
		e.Into(&l, text, st, nil, p)
		rects = l.AppendSelection(rects[:0], 5, 200)
		l.HitTest(30, 50)
		l.Bounds()
	}
	for range 6 {
		run()
	}
	if n := testing.AllocsPerRun(30, run); n != 0 {
		t.Errorf("%g allocations", n)
	}
}

func FuzzLayout(f *testing.F) {
	for i, s := range samples {
		f.Add(s+"\n"+s+"\t\u00AD\u202Ex", uint16(i*40), uint8(i), uint8(i), uint8(0), int8(5))
	}
	st := style16(f)
	var e Engine
	f.Fuzz(func(t *testing.T, text string, width uint16, wrap, align, more uint8, x int8) {
		if len(text) > 400 {
			return
		}
		p := Paragraph{Width: float32(width) / 16, Wrap: Wrap(wrap % 4), Align: Align(align % 6), Direction: Direction(more % 3), Indent: float32(x), MaxLines: int(more >> 5)}
		if more&4 != 0 {
			p.Ellipsis = "…"
		}
		if more&8 != 0 {
			p.Cell = 8
		}
		p.Writing = Writing(align / 6 % 3)
		s := st
		s.Orientation = Orientation(wrap / 4 % 3)
		if more&16 != 0 {
			s.LetterSpacing, s.WordSpacing = float32(x)/16, float32(x)/8
		}
		var l Layout
		mid := len(text) / 2
		s2 := s
		s2.Size, s2.Features = 20, []shaping.Feature{{Tag: liga}}
		s2.Combine = wrap/12%2 != 0
		e.Into(&l, text, s, []Span{{mid, mid + 7, s2}}, p)
		if s.LetterSpacing >= 0 && p.Indent >= 0 {
			check(t, &l)
		}
		p0 := l.HitTest(float32(x), float32(x))
		for range 5 {
			l.Selection(l.Left(p0).Offset, l.Right(p0).Offset)
			p0 = l.Vertical(l.Right(p0), 10, 1)
			if p0.Offset < 0 || p0.Offset > len(text) || utf8.ValidString(text) && p0.Offset < len(text) && !utf8.RuneStart(text[p0.Offset]) {
				t.Fatalf("at %d", p0.Offset)
			}
		}
		walk(t, &l, p0, true)
		walk(t, &l, p0, false)
		l.Word(p0.Offset)
		l.NextWord(p0.Offset)
		l.PreviousWord(p0.Offset)
		l.Bounds()
	})
}

func BenchmarkLayout(b *testing.B) {
	st := style16(b)
	for _, c := range []struct {
		name, text string
		p          Paragraph
		cache      int
	}{
		{"label/warm", "Save changes", Paragraph{}, 0},
		{"label/cold", "Save changes", Paragraph{}, -1},
		{"latin/warm", strings.Repeat(samples[0], 20), Paragraph{Width: 300}, 0},
		{"latin/cold", strings.Repeat(samples[0], 20), Paragraph{Width: 300}, -1},
		{"arabic/warm", strings.Repeat(samples[1], 20), Paragraph{Width: 300}, 0},
		{"arabic/cold", strings.Repeat(samples[1], 20), Paragraph{Width: 300}, -1},
	} {
		b.Run(c.name, func(b *testing.B) {
			e := Engine{CacheBytes: c.cache}
			var l Layout
			e.Into(&l, c.text, st, nil, c.p)
			b.ReportAllocs()
			b.SetBytes(int64(len(c.text)))
			for b.Loop() {
				e.Into(&l, c.text, st, nil, c.p)
			}
		})
	}
}

// TestInvalid checks that a byte that is not UTF-8 is in the same font as
// U+FFFD, not in one that has the character with the number of the byte.
func TestInvalid(t *testing.T) {
	first := load(t, testfonts.Sans) // with é, without U+FFFD
	second := load(t, testfonts.WithTables(testfonts.Sans, map[string][]byte{"cmap": {
		0, 0, 0, 1, 0, 3, 0, 10, 0, 0, 0, 12,
		0, 12, 0, 0, 0, 0, 0, 28, 0, 0, 0, 0, 0, 0, 0, 1, // format 12, one group
		0, 0, 0xFF, 0xFD, 0, 0, 0xFF, 0xFD, 0, 0, 0, 5,
	}}))
	if first.Glyph(0xE9) == 0 || first.Glyph(0xFFFD) != 0 || second.Glyph(0xFFFD) != 5 {
		t.Fatal("the fonts do not have the characters that the test needs")
	}
	var e Engine
	for _, s := range []string{"\xe9", "\uFFFD"} {
		if Covers(first, s) || !Covers(second, s) {
			t.Errorf("%q is covered by the wrong font", s)
		}
		r := e.Layout(s, Style{Font: first, Fallback: []*font.Font{second}, Size: 16}, Paragraph{}).Runs()
		if len(r) != 1 || r[0].Font != second || len(r[0].Glyphs) != 1 || r[0].Glyphs[0].GID != 5 {
			t.Errorf("%q has the runs %+v", s, r)
		}
	}
	if !Covers(first, "e") || !Covers(first, "\u00e9") {
		t.Error("a letter is not covered")
	}
}
