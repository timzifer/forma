package forma

import (
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/timzifer/forma/internal/testfonts"
	"github.com/timzifer/forma/shaping"
)

// walk goes to the left or right as far as it goes. It is an error if a caret
// comes back to where it was.
func walk(t testing.TB, l *Layout, p Position, left bool) Position {
	t.Helper()
	step := l.Right
	if left {
		step = l.Left
	}
	seen := map[Position]bool{}
	for {
		q := step(p)
		if q == p {
			return p
		}
		if seen[q] {
			t.Fatalf("%q: left %v comes to %v again", l.text, left, q)
		}
		seen[q], p = true, q
	}
}

func TestWalk(t *testing.T) {
	var e Engine
	st := style16(t)
	for _, c := range []struct {
		text string
		dir  Direction
	}{{"ab سل", Auto}, {"hello", RTL}, {"سل ab", Auto}, {"hello", LTR}, {"سل", LTR}, {"", Auto}, {"a\n", Auto}} {
		l := e.Layout(c.text, st, Paragraph{Direction: c.dir})
		for _, left := range []bool{false, true} {
			p := walk(t, l, Position{}, left)
			want := l.lines[l.Caret(p).Line].X
			if !left {
				want += l.lines[l.Caret(p).Line].Width
			}
			if x := l.Caret(p).X; !near(x, want) {
				t.Errorf("%q: left %v ends at %g, want %g", c.text, left, x, want)
			}
		}
	}
	words := []string{"ab", "سل", "12", " ", "(", ")", "\n", "c", "ب", "नि", "\u202E", "é"}
	r := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		text := ""
		for range r.IntN(12) {
			text += words[r.IntN(len(words))]
		}
		l := e.Layout(text, st, Paragraph{Width: float32(r.IntN(3) * 40), Direction: Direction(r.IntN(3))})
		p := l.HitTest(float32(r.IntN(80)), float32(r.IntN(80)))
		a, b := walk(t, l, p, false), walk(t, l, p, true)
		if first, last := l.Caret(walk(t, l, a, true)).Line, l.Caret(walk(t, l, b, false)).Line; first != l.Caret(b).Line || last != l.Caret(a).Line {
			t.Fatalf("%q: the ends are in lines %d and %d", text, first, last)
		}
	}
}

func TestZeroLayout(t *testing.T) {
	var l Layout
	p := Position{Offset: 3}
	for _, q := range []Position{l.HitTest(5, 5), l.Left(p), l.Right(p), l.Vertical(p, 3, 1), l.LineStart(p), l.LineEnd(p)} {
		if q.Offset != 0 && q != p {
			t.Errorf("at %v", q)
		}
	}
	l.Word(1)
	l.NextWord(1)
	l.PreviousWord(1)
	if c := l.Caret(p); c != (Caret{}) || len(l.Selection(0, 5)) != 0 || l.Bounds() != (Rect{}) || l.Next(0) != 0 || l.Previous(2) != 0 {
		t.Errorf("caret %v", c)
	}
}

// TestQueries compares the searches for lines with going through all of them.
func TestQueries(t *testing.T) {
	var e Engine
	st := style16(t)
	for _, spacing := range []float32{0, -40} {
		l := e.Layout(strings.Repeat("some words\n\nسلام b\n", 20), st, Paragraph{Width: 50, Spacing: spacing})
		if l.sorted != (spacing == 0) {
			t.Error("sorted is", l.sorted)
		}
		for y := float32(-10); y < 1400; y += 7 {
			want := len(l.lines) - 1
			for i := range l.lines {
				if y < l.lines[i].Bottom() {
					want = i
					break
				}
			}
			if got := l.lineAt(y); got != want {
				t.Fatalf("line %d at %g, want %d", got, y, want)
			}
		}
		for at := 0; at < len(l.text); at += 5 {
			var parts []Rect
			end := min(at+37, len(l.text))
			for i := range l.lines {
				a, b := max(l.lines[i].Start, at), min(l.lines[i].End, end)
				if a < b {
					parts = l.AppendSelection(parts, a, b)
				}
			}
			if got := l.Selection(at, end); !slices.Equal(got, parts) {
				t.Fatalf("selection from %d: %v, want %v", at, got, parts)
			}
		}
	}
}

func TestCovers(t *testing.T) {
	sans := load(t, testfonts.Sans)
	for _, c := range []struct {
		s    string
		want bool
	}{{"a", true}, {"é", true}, {"e\u0301", true}, {"a\uFE0F", true}, {"a\u200D", true}, {"س", false}, {"a\u200Dس", false}} {
		if got := Covers(sans, c.s); got != c.want {
			t.Errorf("%+q: %v", c.s, got)
		}
	}
	// A font that has the letter with its accent, but not the accent.
	be := binary.BigEndian
	cmap := be.AppendUint32([]byte{0, 0, 0, 1, 0, 3, 0, 10}, 12)
	letters := []rune{'e', 'x', 'é'}
	cmap = append(cmap, 0, 12, 0, 0)
	for _, v := range []int{16 + 12*len(letters), 0, len(letters)} {
		cmap = be.AppendUint32(cmap, uint32(v))
	}
	for _, r := range letters {
		cmap = be.AppendUint32(be.AppendUint32(be.AppendUint32(cmap, uint32(r)), uint32(r)), uint32(sans.Glyph(r)))
	}
	f := load(t, testfonts.WithTables(testfonts.Sans, map[string][]byte{"cmap": cmap}))
	if f.Glyph(0x301) != 0 || !Covers(f, "e\u0301") || Covers(f, "x\u0301") {
		t.Error("an accent that is only there with its letter")
	}
}

// difference says how lines and glyphs differ.
func difference(a, b *Layout) string {
	if len(a.lines) != len(b.lines) {
		return fmt.Sprintf("%d and %d lines", len(a.lines), len(b.lines))
	}
	for i := range a.lines {
		x, y := &a.lines[i], &b.lines[i]
		if x.Start != y.Start || x.End != y.End || !near(x.Width, y.Width) {
			return fmt.Sprintf("line %d is %d–%d, %g wide, and %d–%d, %g wide", i, x.Start, x.End, x.Width, y.Start, y.End, y.Width)
		}
	}
	if len(a.glyphs) != len(b.glyphs) {
		return fmt.Sprintf("%d and %d glyphs", len(a.glyphs), len(b.glyphs))
	}
	for i := range a.glyphs {
		if x, y := a.glyphs[i], b.glyphs[i]; x.GID != y.GID || x.Cluster != y.Cluster || !near(x.X, y.X) || !near(x.Y, y.Y) {
			return fmt.Sprintf("glyph %d is %+v and %+v", i, x, y)
		}
	}
	return ""
}

// TestWindow compares long words that are shaped again near each break with
// ones that are shaped as a whole.
func TestWindow(t *testing.T) {
	defer func(n int) { window = n }(window)
	st := style16(t)
	st.LetterSpacing = 0
	r := rand.New(rand.NewPCG(3, 4))
	for k, letters := range []string{"بسلامحمدونيكتاٱلله\u064E\u0651", "नमस्तेक्षत्रिािर्कदय", "AVToffilWa'e\u0301"} {
		rs := []rune(letters)
		for n := range 40 {
			var word []rune
			for range 60 + r.IntN(400) {
				word = append(word, rs[r.IntN(len(rs))])
			}
			s := st
			if n%3 == 1 {
				s.Features = []shaping.Feature{{Tag: liga}}
			}
			p := Paragraph{Width: float32(5 + r.IntN(400)), Wrap: Wrap(n % 2 * 2)}
			var l [2]*Layout
			for i, size := range []int{16, 1 << 30} {
				window = size
				l[i] = new(Engine).Layout(string(word), s, p)
				check(t, l[i])
			}
			if d := difference(l[0], l[1]); d != "" {
				t.Fatalf("script %d, %q, width %g: %s", k, string(word), p.Width, d)
			}
		}
	}
}

// TestLongWord fails if breaking a word takes more than in proportion to it.
func TestLongWord(t *testing.T) {
	st := style16(t)
	for _, width := range []float32{5, 40, 300} {
		took := func(n int) time.Duration {
			text, best := strings.Repeat("ب", n), time.Hour
			for range 3 {
				e := Engine{CacheBytes: -1}
				start := time.Now()
				e.Layout(text, st, Paragraph{Width: width})
				best = min(best, time.Since(start))
			}
			return best
		}
		a, b := took(1000), took(16000)
		t.Logf("width %g: %v and %v", width, a, b)
		if b > 60*a+20*time.Millisecond {
			t.Errorf("width %g: 1000 letters take %v, 16000 take %v", width, a, b)
		}
	}
}
