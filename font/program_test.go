package font

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/timzifer/forma/internal/testfonts"
)

// Real fonts are compared with FreeType in conformance.

func encrypt(b []byte, key uint16) []byte {
	out := make([]byte, 4+len(b))
	for i, c := range append(make([]byte, 4), b...) {
		out[i] = c ^ byte(key>>8)
		key = (uint16(out[i])+key)*52845 + 22719
	}
	return out
}

// t1 encodes the program of a glyph.
func t1(program string) []byte {
	ops := map[string][]byte{"hstem": {1}, "vmoveto": {4}, "rlineto": {5}, "hlineto": {6}, "vlineto": {7}, "rrcurveto": {8}, "closepath": {9},
		"callsubr": {10}, "return": {11}, "hsbw": {13}, "endchar": {14}, "rmoveto": {21}, "hmoveto": {22}, "seac": {12, 6}, "sbw": {12, 7},
		"div": {12, 12}, "callothersubr": {12, 16}, "pop": {12, 17}, "setcurrentpoint": {12, 33}}
	var out []byte
	for w := range strings.FieldsSeq(program) {
		if op := ops[w]; op != nil {
			out = append(out, op...)
			continue
		}
		var v int32
		if _, err := fmt.Sscan(w, &v); err != nil {
			panic(w)
		}
		out = append(out, 255, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
	}
	return encrypt(out, 4330)
}

func type1Font(open string) (clear, secret []byte) {
	var b bytes.Buffer
	fmt.Fprint(&b, "dup /Private 8 dict dup begin /RD {string currentfile exch readstring pop} def /lenIV 4 def\n/Subrs 4 array\n")
	for i, s := range []string{"3 0 callothersubr pop pop setcurrentpoint return", "0 1 callothersubr return", "0 2 callothersubr return", "200 700 rlineto return"} {
		p := t1(s)
		fmt.Fprintf(&b, "dup %d %d RD %s NP\n", i, len(p), p)
	}
	fmt.Fprint(&b, "ND 2 index /CharStrings 5 dict dup begin\n")
	for _, g := range [][2]string{
		{"A", "50 600 hsbw 0 vmoveto 3 callsubr 200 -700 rlineto closepath endchar"},
		{".notdef", "0 250 hsbw endchar"},
		{"acute", "100 300 hsbw 700 vmoveto 50 100 50 0 -50 -100 rrcurveto closepath endchar"},
		{"Aacute", "50 1200 2 div hsbw 100 200 20 65 194 seac"},
		{"flex", "0 500 hsbw 10 vmoveto 1 callsubr 50 0 rmoveto 2 callsubr -40 0 rmoveto 2 callsubr 20 5 rmoveto 2 callsubr 20 0 rmoveto 2 callsubr" +
			" 20 0 rmoveto 2 callsubr 20 -5 rmoveto 2 callsubr 10 0 rmoveto 2 callsubr 50 100 10 0 callsubr 100 vlineto closepath endchar"},
	} {
		p := t1(g[1])
		fmt.Fprintf(&b, "/%s %d RD %s ND\n", g[0], len(p), p)
	}
	fmt.Fprint(&b, "end end readonly put mark currentfile closefile\n")
	return []byte("%!PS-AdobeFont-1.0: Test\n" + open + "\ncurrentfile eexec\n"), encrypt(b.Bytes(), 55665)
}

func segments(clear, secret []byte) []byte {
	var out []byte
	for i, s := range [][]byte{clear, secret} {
		n := len(s)
		out = append(append(out, 0x80, byte(i+1), byte(n), byte(n>>8), byte(n>>16), byte(n>>24)), s...)
	}
	return append(out, 0x80, 3)
}

func checkLetters(t *testing.T, f *Font) {
	t.Helper()
	var o Outline
	byName := func(name string) GID {
		g, ok := f.GlyphByName(name)
		if !ok || f.GlyphName(g) != name {
			t.Fatalf("no glyph %s", name)
		}
		return g
	}
	if g := byName("A"); f.Advance(g) != 600 || !f.Outline(&o, g) || !slices.Equal(o.Points, []Point{{50, 0}, {250, 700}, {450, 0}}) {
		t.Errorf("A: %d %v", f.Advance(g), o.Points)
	}
	if g := byName("Aacute"); f.Advance(g) != 600 || !f.Outline(&o, g) ||
		!slices.Equal(o.Points, []Point{{50, 0}, {250, 700}, {450, 0}, {250, 720}, {300, 820}, {350, 820}, {300, 720}}) {
		t.Errorf("Aacute: %d %v", f.Advance(g), o.Points)
	}
	if g, ok := f.GlyphByCode(194); !ok || f.GlyphName(g) != "acute" || f.Advance(g) != 300 {
		t.Errorf("code 194 is %d", g)
	}
	if _, ok := f.GlyphByName("B"); ok || f.HasCharacters() || !f.HasOutlines() || f.UnitsPerEm() != 1000 || f.GlyphName(0) != ".notdef" || !f.CFF() {
		t.Error("the font is not what it is")
	}
	if _, ok := f.GlyphByCode(200); ok {
		t.Error("code 200 has a glyph")
	}
}

func TestType1(t *testing.T) {
	const matrix = "/FontMatrix [0.001 0 0 0.001 0 0] readonly def "
	clear, secret := type1Font(matrix + "/Encoding StandardEncoding def")
	for name, data := range map[string][]byte{
		"binary":      slices.Concat(clear, secret),
		"segments":    segments(clear, secret),
		"hexadecimal": slices.Concat(clear, []byte(hex.EncodeToString(secret)), []byte("\n0000000000\ncleartomark")),
	} {
		t.Run(name, func(t *testing.T) {
			f, err := ParseType1(data)
			if err != nil {
				t.Fatal(err)
			}
			checkLetters(t, f)
			var o Outline
			g, _ := f.GlyphByName("flex")
			f.Outline(&o, g)
			if want := []Op{MoveTo, CubicTo, CubicTo, LineTo, Close}; !slices.Equal(o.Ops, want) || o.Points[6] != (Point{100, 10}) || o.Points[7] != (Point{100, 110}) {
				t.Errorf("flex: %v %v", o.Ops, o.Points)
			}
		})
	}
	clear, secret = type1Font("/FontMatrix [0.0005 0 0.0001 0.0005 0 0] def /Encoding StandardEncoding def /Encoding 256 array 0 1 255 {1 index exch /.notdef put} for dup 8#101/acute put dup 66 /A put readonly def")
	f, err := ParseType1(slices.Concat(clear, secret))
	if err != nil {
		t.Fatal(err)
	}
	var o Outline
	g, _ := f.GlyphByCode(66)
	if f.Outline(&o, g); f.UnitsPerEm() != 2000 || !slices.Equal(o.Points, []Point{{50, 0}, {390, 700}, {450, 0}}) {
		t.Errorf("a slanted font: %d %v", f.UnitsPerEm(), o.Points)
	}
	if g, _ := f.GlyphByCode(65); f.GlyphName(g) != "acute" {
		t.Error("a code in octal digits is not read")
	}
	for _, s := range []string{"", "eexec", "%!PS eexec 00000000", "\x80\x01\xff\xff\xff\xff"} {
		if _, err := ParseType1([]byte(s)); err == nil {
			t.Errorf("no error for %q", s)
		}
	}
}

func TestCFFProgram(t *testing.T) {
	f, err := ParseCFF(testfonts.CFF)
	if err != nil {
		t.Fatal(err)
	}
	checkLetters(t, f)
	g, _ := f.GlyphByName("Aacute")
	data, err := f.SubsetCFF([]GID{g})
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseCFF(data)
	if err != nil {
		t.Fatal(err)
	}
	checkLetters(t, s) // the parts of the letter are kept
	var o Outline
	if g, _ := s.GlyphByName("box"); s.NumGlyphs() != f.NumGlyphs() || !s.Outline(&o, g) || len(o.Points) != 0 {
		t.Error("a glyph that is not asked for has a shape")
	}
	if len(data) > len(testfonts.CFF)+10 { // long offsets, but no box
		t.Errorf("the subset has %d of %d bytes", len(data), len(testfonts.CFF))
	}
	if _, err := ParseCFF([]byte{1, 0, 4, 1, 0, 0}); err == nil {
		t.Error("no error for an empty program")
	}
}

func TestSubsetTrueType(t *testing.T) {
	f, err := Parse(testfonts.Variable)
	if err != nil {
		t.Fatal(err)
	}
	f = f.Instance(Variation{"wght", 900})
	g := f.Glyph('b')
	data, to, err := f.SubsetTrueType([]GID{g})
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse(data)
	if err != nil || s.NumGlyphs() != 2 || to[g] != 1 || len(s.Axes()) != 0 {
		t.Fatal(err, to)
	}
	var a, b Outline
	f.Outline(&a, g)
	s.Outline(&b, 1)
	if s.Advance(1) != f.Advance(g) || !slices.Equal(a.Ops, b.Ops) || len(b.Points) == 0 {
		t.Error("the glyph differs")
	}
	if name := f.GlyphName(g); name != "b" && name != "" {
		t.Errorf("b has the name %q", name)
	}
	if _, err := f.SubsetCFF(nil); err == nil {
		t.Error("a CFF subset of a TrueType font")
	}
}

// use does all that can be done with a font.
func use(f *Font) {
	var o Outline
	var some []GID
	for g := range min(f.NumGlyphs(), 50) {
		f.Outline(&o, GID(g))
		f.Advance(GID(g))
		if g%3 == 0 {
			some = append(some, GID(g))
		}
		f.GlyphByName(f.GlyphName(GID(g)))
	}
	f.GlyphByCode(65)
	f.GlyphByCID(1)
	if data, err := f.SubsetCFF(some); err == nil {
		_, _ = ParseCFF(data)
	}
	if data, _, err := f.SubsetTrueType(some); err == nil {
		if _, err := Parse(data); err != nil {
			panic(err)
		}
	}
}

func FuzzCFF(f *testing.F) {
	f.Add(testfonts.CFF)
	f.Fuzz(func(t *testing.T, data []byte) {
		if f, err := ParseCFF(data); err == nil {
			use(f)
		}
	})
}

// FuzzType1 has the secret part without its encryption, so that damage gets to
// where it is read.
func FuzzType1(f *testing.F) {
	clear, secret := type1Font("/FontMatrix [0.001 0 0 0.001 0 0] def /Encoding 256 array dup 65 /A put def /WeightVector [0.5 0.5] def")
	secret = decrypt(secret, 55665, 4)
	f.Add(clear, bytes.Replace(secret, []byte("/lenIV 4"), []byte("/lenIV 4"), 1))
	f.Add([]byte("/Encoding [/A /B] def"), secret[:len(secret)/2])
	f.Fuzz(func(t *testing.T, clear, secret []byte) {
		if f, err := ParseType1(slices.Concat(clear, []byte("eexec\n"), encrypt(secret, 55665))); err == nil {
			use(f)
		}
	})
}

func FuzzSubset(f *testing.F) {
	f.Add(testfonts.Variable, 500)
	f.Add(testfonts.Sans, 0)
	f.Fuzz(func(t *testing.T, data []byte, weight int) {
		if f, err := Parse(data); err == nil {
			use(f)
			use(f.Instance(Variation{"wght", float32(weight)}))
		}
	})
}

// TestOldTables reads the character map for Mac OS and the names of glyphs of
// format 2.5, which only old fonts have.
func TestOldTables(t *testing.T) {
	f, err := Parse(testfonts.Sans)
	if err != nil {
		t.Fatal(err)
	}
	n := f.NumGlyphs()
	cmap := []byte{0, 0, 0, 1, 0, 1, 0, 0, 0, 0, 0, 12, 0, 6, 0, 16, 0, 0, 0, 0x8D, 0, 3, 0, 40, 0, 41, 0xFF, 0xFF}
	post := make([]byte, 34+n)
	post[1], post[2] = 2, 0x50
	post[32], post[33] = byte(n>>8), byte(n)
	post[34+10] = 26    // A is number 36
	post[34+60] = 0xE9  // 60-23 is 37, B
	post[34+300] = 0x80 // 300-128 is 172
	f, err = Parse(testfonts.WithTables(testfonts.Sans, map[string][]byte{"cmap": cmap, "post": post}))
	if err != nil {
		t.Fatal(err)
	}
	if g := f.Glyph('é'); g != 41 { // 0x8E in Mac OS Roman
		t.Errorf("é is glyph %d", g)
	}
	for code, want := range map[byte]GID{0x8D: 40, 0x8E: 41, 0x8F: 0, 0xE9: 0} {
		if g, ok := f.GlyphByCode(code); g != want || ok != (want != 0) {
			t.Errorf("code %#x is glyph %d", code, g)
		}
	}
	for g, want := range map[GID]string{10: "A", 60: "B", 300: macNames()[172], 299: ""} {
		if got := f.GlyphName(g); got != want {
			t.Errorf("glyph %d is %q, want %q", g, got, want)
		}
	}
}
