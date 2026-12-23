package system

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/testfonts"
)

// machine writes the test fonts into directories.
func machine(t testing.TB) *Fonts {
	dir := t.TempDir()
	entries, err := os.ReadDir("../internal/testfonts/data")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755)
	for i, e := range entries {
		if strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		b, err := os.ReadFile("../internal/testfonts/data/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		sub := []string{"", "a", "a/b"}[i%3]
		if err := os.WriteFile(filepath.Join(dir, sub, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "broken.ttf"), []byte("\x00\x01\x00\x00\xff\xffno font"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "broken.ttc"), []byte("ttcf\x00\x01\x00\x00\xff\xff\xff\xff\x00\x00\x00\x01"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "empty.otf"), nil, 0o644)
	_ = os.Symlink(dir, filepath.Join(dir, "a", "round")) // not everywhere allowed
	return NewDirs(dir, dir)
}

func TestFind(t *testing.T) {
	s := machine(t)
	files := map[string]bool{}
	for _, f := range s.Faces() {
		t.Log(f.Family, f.Style, f.Weight, f.Stretch, f.Italic, f.Color, filepath.Base(f.File), f.Index)
		if key := f.File + string(rune(f.Index)); files[key] {
			t.Error("twice:", f.File)
		} else {
			files[key] = true
		}
		g, err := s.Open(f)
		if err != nil {
			t.Error(f.File, err)
			continue
		}
		if g.Family() != f.Family || g.HasColor() != f.Color {
			t.Errorf("%s: %q, want %q", f.File, f.Family, g.Family())
		}
		// Every name leads to the family, and what is known of the characters is right.
		if m, ok := s.Match(Query{Families: []string{"no such font", strings.ToUpper(f.Family)}}); !ok || m.Family != f.Family {
			t.Errorf("%q leads to %q", f.Family, m.Family)
		}
		if g.Symbolic() {
			continue
		}
		for r := range rune(0x20000) {
			if f.characters().has(r) != (g.Glyph(r) != 0) {
				t.Fatalf("%s: U+%04X", f.File, r)
			}
		}
	}
	if len(files) < 5 {
		t.Error("too few fonts")
	}
	if _, ok := s.Match(Query{Families: []string{"no such font"}}); ok {
		t.Error("found what is not there")
	}
	if _, err := s.Open(Face{File: "nowhere"}); err == nil {
		t.Error("no error")
	}
	if len(NewDirs("nowhere").Faces()) != 0 || new(Fonts).Fallback("a", Query{}) != nil {
		t.Error("fonts out of nowhere")
	}
}

// TestClosest follows the examples of CSS.
func TestClosest(t *testing.T) {
	face := func(weight, stretch float32, italic bool) Face {
		return Face{Family: "x", Weight: [2]float32{weight, weight}, Stretch: [2]float32{stretch, stretch}, Italic: italic}
	}
	for _, tt := range []struct {
		q    Query
		have []Face
		want int
	}{
		{Query{}, []Face{face(300, 100, false), face(500, 100, false), face(700, 100, false)}, 1},
		{Query{}, []Face{face(300, 100, false), face(600, 100, false)}, 0},
		{Query{Weight: 500}, []Face{face(400, 100, false), face(600, 100, false)}, 0},
		{Query{Weight: 600}, []Face{face(500, 100, false), face(900, 100, false)}, 1},
		{Query{Weight: 300}, []Face{face(100, 100, false), face(400, 100, false)}, 0},
		{Query{Italic: true}, []Face{face(400, 100, false), face(900, 100, true)}, 1},
		{Query{Italic: true}, []Face{face(400, 100, false), face(400, 75, true)}, 0},
		{Query{Stretch: 75}, []Face{face(400, 100, false), face(400, 50, false)}, 1},
		{Query{Stretch: 125}, []Face{face(400, 100, false), face(400, 200, false)}, 1},
		{Query{Weight: 650}, []Face{face(700, 100, false), {Weight: [2]float32{100, 900}, Stretch: [2]float32{100, 100}}}, 1},
	} {
		s := &Fonts{faces: tt.have}
		all := make([]int, len(tt.have))
		for i := range all {
			all[i] = i
		}
		if got := s.closest(all, tt.q); got != tt.want {
			t.Errorf("%+v: %d, want %d", tt.q, got, tt.want)
		}
	}
}

func TestVariable(t *testing.T) {
	s := machine(t)
	found := false
	for _, f := range s.Faces() {
		if f.Weight[0] == f.Weight[1] {
			continue
		}
		found = true
		q := Query{Families: []string{f.Family}, Weight: int(f.Weight[1])}
		a, ok := s.Font(q)
		b, _ := s.Font(q)
		if !ok || a != b || float32(a.Weight()) != f.Weight[1] {
			t.Errorf("%s: %v %v", f.Family, a, b)
		}
		if c, _ := s.Font(Query{Families: q.Families, Weight: int(f.Weight[0])}); c == a {
			t.Error("the same at another weight")
		}
	}
	if !found {
		t.Error("no variable font")
	}
}

func TestFallback(t *testing.T) {
	s := machine(t)
	base, err := font.Parse(testfonts.Sans)
	if err != nil {
		t.Fatal(err)
	}
	text := "Latin हिन्दी العربية \U0010FFFD"
	fonts := s.Fallback(text, Query{}, base)
	if len(fonts) != 2 {
		t.Fatalf("%d fonts", len(fonts))
	}
	// The engine shows with them all but what no font has.
	l := new(forma.Engine).Layout(text, forma.Style{Font: base, Fallback: fonts, Size: 16}, forma.Paragraph{})
	for _, r := range l.Runs() {
		for _, g := range r.Glyphs {
			if g.GID == 0 && text[g.Cluster] != 0xF4 {
				t.Errorf("nothing for %q", text[g.Cluster:])
			}
		}
	}
	if again := s.Fallback(text, Query{}, base); !slices.Equal(again, fonts) {
		t.Error("other fonts for the same text")
	}
	if got := s.Fallback(text, Query{}, append(fonts, base, nil)...); len(got) != 0 {
		t.Error("fonts for what is not missing")
	}
	if got := s.Fallback("Latin", Query{}); len(got) != 1 {
		t.Errorf("%d fonts for Latin", len(got))
	}
}

func TestLanguage(t *testing.T) {
	for _, tt := range [][3]string{
		{"", "漢字", "zh-Hans"}, {"", "漢字かな", "ja"}, {"", "漢字 한글", "ko"}, {"", "漢ㄅ", "zh-Hant"},
		{"de", "漢字かな", "ja"}, {"zh-TW", "かな", "zh-Hant"}, {"zh_Hant_HK", "", "zh-HK"}, {"ja-JP", "漢字", "ja"},
		{"yue", "", "zh-HK"}, {"zh-Hans-HK", "", "zh-Hans"},
	} {
		if got := language(tt[0], tt[1]); got != tt[2] {
			t.Errorf("%q: %s, want %s", tt, got, tt[2])
		}
	}
}

func TestGoroutines(t *testing.T) {
	s := machine(t)
	var wg sync.WaitGroup
	var fonts [8]*font.Font
	for i := range fonts {
		wg.Go(func() { fonts[i] = s.Fallback("العربية", Query{Weight: 100 * (i%2 + 4)})[0] })
	}
	wg.Wait()
	for i, f := range fonts {
		if f != fonts[i%2] {
			t.Error("another font for the same text")
		}
	}
}

// TestMachine looks at the fonts that are really there. Windows and macOS always
// have some.
func TestMachine(t *testing.T) {
	s, start := New(), time.Now()
	t.Log(len(s.Faces()), "fonts,", len(s.Families()), "families,", time.Since(start))
	sure := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	base, ok := s.Font(Query{})
	if !ok {
		if sure {
			t.Fatal("no font")
		}
		t.Skip("no fonts on this machine")
	}
	for _, name := range []string{SansSerif, Serif, Monospace, Emoji} {
		f, ok := s.Match(Query{Families: []string{name}})
		t.Log(name, f.Family, f.Style, f.File)
		if !ok && sure {
			t.Errorf("no %s", name)
		}
		if f.Monospaced != (name == Monospace) && sure && name != Emoji {
			t.Errorf("%s is %s", name, f.Family)
		}
	}
	for _, text := range []string{"العربية", "שלום", "हिन्दी", "ไทย", "日本語です", "汉字", "한국어", "👋🏽", "∑"} {
		start := time.Now()
		fonts := s.Fallback(text, Query{}, base)
		t.Log(text, time.Since(start))
		if !sure {
			for _, f := range fonts {
				t.Log(text, f.Family())
			}
			continue
		}
		for _, f := range append(fonts, base) {
			t.Log(text, f.Family(), f.Style())
		}
		l := new(forma.Engine).Layout(text, forma.Style{Font: base, Fallback: fonts, Size: 16}, forma.Paragraph{})
		for _, r := range l.Runs() {
			for _, g := range r.Glyphs {
				// The images of Windows for servers lack some languages.
				if g.GID == 0 && runtime.GOOS == "darwin" {
					t.Errorf("nothing for %q", text)
				}
			}
		}
	}
}

func FuzzFaces(f *testing.F) {
	f.Add(testfonts.Sans)
	f.Add([]byte("ttcf\x00\x01\x00\x00\x00\x00\x00\x02\x00\x00\x00\x14\x00\x00\x00\x14\x00\x01\x00\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "x.ttf")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		for _, f := range readFaces(path) {
			last := rune(-1)
			for _, p := range f.characters().pages {
				if rune(p) <= last {
					t.Fatal("not in order")
				}
				last = rune(p)
			}
		}
	})
}

func BenchmarkScan(b *testing.B) {
	for b.Loop() {
		b.ReportMetric(float64(len(New().Faces())), "faces")
	}
}

func BenchmarkFallback(b *testing.B) {
	base, _ := font.Parse(testfonts.Sans)
	b.Run("again", func(b *testing.B) {
		s := New()
		for b.Loop() {
			s.Fallback("Hello, العربية", Query{}, base)
		}
	})
	b.Run("all", func(b *testing.B) { // with every font of the machine read for its characters
		for b.Loop() {
			b.StopTimer()
			s := New()
			s.load()
			b.StartTimer()
			s.Fallback("\U0010FFFD", Query{}, base)
		}
	})
}

// A large file is not read as other ones on some systems.
func TestLarge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.ttf")
	data := append(slices.Clone(testfonts.Sans), make([]byte, 5<<20)...)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := readFile(path); err != nil || !slices.Equal(got, data) {
		t.Errorf("%d bytes, %v", len(got), err)
	}
	if _, err := readFile(path + "x"); !os.IsNotExist(err) {
		t.Error(err)
	}
	s := NewDirs(filepath.Dir(path))
	if faces := s.Faces(); len(faces) != 1 {
		t.Errorf("%d fonts", len(faces))
	} else if f, err := s.Open(faces[0]); err != nil || f.Glyph('a') == 0 {
		t.Error("cannot be opened:", err)
	}
}
