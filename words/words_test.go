package words

import (
	"slices"
	"strings"
	"testing"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/testfonts"
	"github.com/timzifer/forma/segment"
)

func split(s string, b segment.Break, dicts []*segment.Dictionary) []string {
	g := segment.Segmenter{Dictionaries: dicts}
	var out []string
	start := 0
	for i, x := range g.Breaks(nil, s) {
		if x&b != 0 && i > start {
			out = append(out, s[start:i])
			start = i
		}
	}
	return out
}

func TestWords(t *testing.T) {
	for _, tt := range []struct{ s, words, lines string }{
		{"ภาษาไทยเป็นภาษาที่สวยงาม", "ภาษา|ไทย|เป็น|ภาษา|ที่|สวยงาม", ""},
		{"เด็กๆ ไปกรุงเทพฯแล้ว", "เด็กๆ| |ไป|กรุงเทพฯ|แล้ว", "เด็กๆ |ไป|กรุงเทพฯ|แล้ว"},
		{"ພາສາລາວເປັນພາສາ", "ພາສາ|ລາວ|ເປັນ|ພາສາ", ""},
		{"ភាសាខ្មែរជាភាសាផ្លូវការ", "ភាសាខ្មែរ|ជា|ភាសាផ្លូវការ", ""},
		{"မြန်မာဘာသာစကားသည်", "မြန်မာဘာသာ|စကား|သည်", ""},
		{"go ไทย go", "go| |ไทย| |go", "go |ไทย |go"},
		{"", "", ""},
	} {
		if got := strings.Join(split(tt.s, segment.Word, All()), "|"); got != tt.words {
			t.Errorf("words %s, want %s", got, tt.words)
		}
		if tt.lines == "" {
			tt.lines = tt.words
		}
		if got := strings.Join(split(tt.s, segment.Line, All()), "|"); got != tt.lines {
			t.Errorf("lines %s, want %s", got, tt.lines)
		}
	}
	if got := split("ภาษาไทยเป็น", segment.Line, nil); len(got) != 1 {
		t.Errorf("a break without a dictionary: %q", got)
	}
}

func TestLayout(t *testing.T) {
	f, err := font.Parse(testfonts.Sans)
	if err != nil {
		t.Fatal(err)
	}
	const s = "ภาษาไทยเป็นภาษาที่สวยงาม"
	st := forma.Style{Font: f, Size: 16}
	e := forma.Engine{Dictionaries: All()}
	l := e.Layout(s, st, forma.Paragraph{Width: 1, Wrap: forma.WholeWords})
	if n := len(l.Lines()); n != 6 {
		t.Errorf("%d lines, want one for each of 6 words", n)
	}
	if at := l.NextWord(0); at != len("ภาษา") {
		t.Errorf("the next word is at %d", at)
	}
}

func TestDictionary(t *testing.T) {
	for i, d := range All() {
		n := 0
		for w := range d.Words() {
			n++
			if strings.ContainsFunc(w, func(r rune) bool { return !d.Knows(r) }) {
				t.Fatalf("%q has other characters", w)
			}
		}
		if want := []int{26383, 30550, 80999, 41009}[i]; n != want {
			t.Errorf("%d words, want %d", n, want)
		}
	}
	for _, s := range []string{"", "fwd1", strings.Repeat("x", 200)} {
		if _, err := segment.NewDictionary(s); err == nil {
			t.Error("no error")
		}
	}
}

const thaiText = "มนุษย์ทั้งหลายเกิดมามีอิสระและเสมอภาคกันในเกียรติศักดิ์และสิทธิ ต่างมีเหตุผลและมโนธรรม และควรปฏิบัติต่อกันด้วยเจตนารมณ์แห่งภราดรภาพ "

func TestAllocs(t *testing.T) {
	g := segment.Segmenter{Dictionaries: All()}
	dst := g.Breaks(nil, thaiText)
	if n := testing.AllocsPerRun(100, func() { dst = g.Breaks(dst, thaiText) }); n != 0 {
		t.Errorf("%v allocations", n)
	}
}

func FuzzWords(f *testing.F) {
	f.Add(thaiText)
	f.Add("ๆฯ\u200cภ ูา၊ក្")
	f.Fuzz(func(t *testing.T, s string) {
		g := segment.Segmenter{Dictionaries: All()}
		with := g.Breaks(nil, s)
		plain := new(segment.Segmenter).Breaks(nil, s)
		for i := range with {
			// A dictionary adds places for lines, and nothing within a character.
			if plain[i]&^with[i]&^segment.Word != 0 || with[i]&segment.Word != 0 && with[i]&segment.Grapheme == 0 && plain[i]&segment.Word == 0 {
				t.Fatalf("%q at %d: %b, without dictionaries %b", s, i, with[i], plain[i])
			}
		}
		if again := g.Breaks(nil, s); !slices.Equal(again, with) {
			t.Fatal("not the same again")
		}
	})
}

// FuzzDictionary reads damaged dictionaries.
func FuzzDictionary(f *testing.F) {
	d := append([]byte("fwd1\x00\x0e\x00\x00"), []byte(strings.Repeat("\xff", 128)+"\x20\x03\x00\x00\x20\x03\x00\x00")...)
	f.Add(string(d), thaiText)
	f.Fuzz(func(t *testing.T, data, s string) {
		d, err := segment.NewDictionary(data)
		if err == nil {
			g := segment.Segmenter{Dictionaries: []*segment.Dictionary{d}}
			g.Breaks(nil, s)
			n := 0
			for range d.Words() {
				if n++; n == 1000 {
					break
				}
			}
		}
	})
}

func BenchmarkBreaks(b *testing.B) {
	text := strings.Repeat(thaiText, 10)
	for _, c := range []struct {
		name  string
		dicts []*segment.Dictionary
	}{{"rules", nil}, {"words", All()}} {
		b.Run(c.name, func(b *testing.B) {
			g := segment.Segmenter{Dictionaries: c.dicts}
			dst := g.Breaks(nil, text)
			b.SetBytes(int64(len(text)))
			b.ReportAllocs()
			for b.Loop() {
				dst = g.Breaks(dst, text)
			}
		})
	}
}
