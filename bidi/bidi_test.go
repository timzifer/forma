package bidi

import (
	"testing"
)

func visual(s string, dir Direction) string {
	var p Paragraph
	out := ""
	for _, r := range Runs(nil, p.Resolve(nil, s, dir)) {
		x := []rune(s[r.Start:r.End])
		if r.Level&1 != 0 {
			for i, j := 0, len(x)-1; i < j; i, j = i+1, j-1 {
				x[i], x[j] = x[j], x[i]
			}
		}
		out += string(x)
	}
	return out
}

func TestResolve(t *testing.T) {
	for _, c := range []struct {
		s    string
		dir  Direction
		want string
	}{
		{"abc אבג def", Auto, "abc גבא def"},
		{"אבג abc 123", Auto, "abc 123 גבא"},
		{"אבג 123 דה", Auto, "הד 123 גבא"},
		{"a (אב) c", LTR, "a (בא) c"},
		{"x", RTL, "x"},
		{"", RTL, ""},
	} {
		if got := visual(c.s, c.dir); got != c.want {
			t.Errorf("%q: got %q, want %q", c.s, got, c.want)
		}
	}
}

func TestAllocs(t *testing.T) {
	var p Paragraph
	s := "abc אבג (def) 12.5\u2067x\u2069"
	l := p.Resolve(nil, s, Auto)
	if n := testing.AllocsPerRun(100, func() { l = p.Resolve(l, s, Auto) }); n != 0 {
		t.Errorf("%v allocations", n)
	}
}

func FuzzResolve(f *testing.F) {
	f.Add("a\u2067(א[ב)]\u202e1\u2069\u202c", uint8(0))
	f.Fuzz(func(t *testing.T, s string, d uint8) {
		var p Paragraph
		l := p.Resolve(nil, s, Direction(d%3))
		n := 0
		for _, r := range Runs(nil, l) {
			n += r.End - r.Start
		}
		if n != len(s) {
			t.Fatal("runs do not cover the text")
		}
	})
}

func BenchmarkResolve(b *testing.B) {
	for name, s := range map[string]string{
		"latin":  "The quick brown fox jumps over the lazy dog, and then runs back.",
		"hebrew": "אבג דהו (abc) 123, זחט יכל מנס עפצ קרשת.",
	} {
		b.Run(name, func(b *testing.B) {
			var p Paragraph
			var l []Level
			b.SetBytes(int64(len(s)))
			for b.Loop() {
				l = p.Resolve(l, s, Auto)
			}
		})
	}
}

func TestStrong(t *testing.T) {
	for r, want := range map[rune]Direction{'a': LTR, 'ش': RTL, 'ש': RTL, '1': Auto, '٣': Auto, '(': Auto, -1: Auto, 'क': LTR} {
		if got := Strong(r); got != want {
			t.Errorf("%q: %d, want %d", r, got, want)
		}
	}
}
