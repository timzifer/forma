package forma

import (
	"testing"
)

func TestVertical(t *testing.T) {
	st := style16(t)
	const text = "ab 漢字\nc"
	for _, w := range []Writing{VerticalRL, VerticalLR} {
		l := new(Engine).Layout(text, st, Paragraph{Writing: w, Width: 100})
		check(t, l)
		m := l.Metrics()
		flat := new(Engine).Layout(text, st, Paragraph{Width: 100}).Metrics()
		if !near(m.Height, flat.Height) || m.Lines != 2 {
			t.Errorf("writing %d: %+v, horizontal %+v", w, m, flat)
		}
		// The first line is on the right, or on the left.
		first, _ := l.ToPage(0, l.Lines()[0].Baseline)
		second, _ := l.ToPage(0, l.Lines()[1].Baseline)
		if first > second != (w == VerticalRL) {
			t.Errorf("writing %d: the lines are at %g and %g", w, first, second)
		}
		runs := l.Lines()[0].Runs
		if len(runs) != 2 || runs[0].Upright || !runs[1].Upright {
			t.Fatalf("writing %d: %d runs", w, len(runs))
		}
		if at := l.Lines()[0]; !near(runs[1].Baseline, at.Baseline) || !near(at.Ascent, at.Descent) || runs[0].Baseline <= at.Baseline {
			t.Errorf("baselines at %g and %g, that of the line at %g", runs[0].Baseline, runs[1].Baseline, at.Baseline)
		}
		// Every place is found again on the page.
		for _, at := range []int{0, 1, 3, 6, 10} {
			c := l.Caret(Position{Offset: at})
			px, py := l.ToPage(c.X, (c.Top+c.Bottom)/2)
			if px < 0 || px > m.Height || py < 0 || py > 100 {
				t.Errorf("%d is at %g, %g", at, px, py)
			}
			if got := l.HitTest(l.FromPage(px, py)); got.Offset != at {
				t.Errorf("writing %d: found %d in the place of %d", w, got.Offset, at)
			}
		}
		b := l.Bounds().ToPage(l)
		if b.X0 < 0 || b.Y0 < 0 || b.X1 > m.Height || b.Y1 > m.Width || b.X0 >= b.X1 {
			t.Errorf("drawn in %v", b)
		}
	}
}

func TestOrientation(t *testing.T) {
	st := style16(t)
	upright := func(text string, o Orientation) (out string) {
		s := st
		s.Orientation = o
		for _, r := range new(Engine).Layout(text, s, Paragraph{Writing: VerticalRL}).Runs() {
			c := "-"
			if r.Upright {
				c = "|"
			}
			out += c + text[r.Start:r.End]
		}
		return out
	}
	for _, c := range []struct {
		o          Orientation
		text, want string
	}{
		{Mixed, "a漢（、©", "-a|漢-（|、©"}, // the font has no vertical brackets
		{Upright, "a漢", "|a|漢"},
		{Sideways, "a漢", "-a-漢"},
		{Upright, "אב", "|אב"},
	} {
		if got := upright(c.text, c.o); got != c.want {
			t.Errorf("%q: %s, want %s", c.text, got, c.want)
		}
	}
	st.Orientation = Upright
	l := new(Engine).Layout("אב", st, Paragraph{Writing: VerticalRL})
	if l.Caret(Position{Offset: 0}).X != 0 || l.Caret(Position{Offset: 2}).X <= 0 {
		t.Error("upright letters go upwards")
	}
}

func TestCombine(t *testing.T) {
	st := style16(t)
	short := st
	short.Combine = true
	const text = "漢1漢2025漢"
	l := new(Engine).LayoutSpans(text, st, []Span{{3, 4, short}, {7, 11, short}}, Paragraph{Writing: VerticalRL})
	check(t, l)
	runs := l.Runs()
	if len(runs) != 5 {
		t.Fatalf("%d runs", len(runs))
	}
	for _, i := range []int{1, 3} {
		r := runs[i]
		if !r.Upright || !near(r.Width, 16) {
			t.Errorf("run %d is %g long", i, r.Width)
		}
		// In the middle of the line: y goes to the left on the page.
		first, last := r.Glyphs[0], r.Glyphs[len(r.Glyphs)-1]
		if mid := (first.Y + last.Y - last.Advance) / 2; !near(mid, r.Baseline) {
			t.Errorf("run %d is around %g, not %g", i, mid, r.Baseline)
		}
	}
	if runs[1].Squeeze != 0 || !(runs[3].Squeeze > 0.4) {
		t.Errorf("squeezed by %g and %g", runs[1].Squeeze, runs[3].Squeeze)
	}
	// It has no meaning in horizontal text.
	if l := new(Engine).Layout("12", short, Paragraph{}); l.Runs()[0].Upright || l.Metrics().Width < 17 {
		t.Error("combined in horizontal text")
	}
}
