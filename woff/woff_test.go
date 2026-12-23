package woff

import (
	"bytes"
	"encoding/binary"
	"os"
	"slices"
	"testing"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/sfnt"
)

// The results themselves are compared with fontTools in conformance.

func read(t testing.TB, name string) []byte {
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func parse(t *testing.T, b []byte) *font.Font {
	t.Helper()
	f, err := font.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func same(t *testing.T, a, b *font.Font) {
	t.Helper()
	if a.NumGlyphs() != b.NumGlyphs() || a.NumGlyphs() == 0 {
		t.Fatalf("%d glyphs, want %d", a.NumGlyphs(), b.NumGlyphs())
	}
	for g := range a.NumGlyphs() {
		g := font.GID(g)
		var x, y font.Outline
		a.Outline(&x, g)
		b.Outline(&y, g)
		if a.Advance(g) != b.Advance(g) || !slices.Equal(x.Ops, y.Ops) || !slices.Equal(x.Points, y.Points) {
			t.Fatalf("glyph %d differs", g)
		}
	}
}

func TestDecode(t *testing.T) {
	for _, name := range []string{"SourceSerifVariable", "NotoSansDevanagari"} {
		plain := read(t, "../internal/testfonts/data/"+name+".ttf")
		want := parse(t, plain)
		if got, err := Decode(plain); err != nil || &got[0] != &plain[0] || Is(plain) {
			t.Error("a font that is not packed is not left as it is")
		}
		for _, ext := range []string{".woff", ".woff2"} {
			packed := read(t, "testdata/"+name+ext)
			got, err := Decode(packed)
			if err != nil || !Is(packed) {
				t.Fatal(name, ext, err)
			}
			if s := sfnt.Checksum(got); s != 0xB1B0AFBA {
				t.Errorf("%s%s: checksum %x", name, ext, s)
			}
			same(t, parse(t, got), want)
			// Cut off anywhere it is an error.
			for n := range 200 {
				if _, err := Decode(packed[:len(packed)*n/200]); err == nil && n > 1 {
					t.Errorf("%s%s: no error for %d of 200 parts", name, ext, n)
				}
			}
		}
	}
}

// TestMetricsAlone unpacks a font in which only the table hmtx is transformed,
// made with fontTools 4.69.1: WOFF2FlavorData(transformedTables=["hmtx"]).
func TestMetricsAlone(t *testing.T) {
	want := read(t, "../internal/testfonts/data/NotoSansDevanagari.ttf")
	packed := read(t, "testdata/NotoSansDevanagari-hmtx.woff2")
	got, err := Decode(packed)
	if err != nil {
		t.Fatal(err)
	}
	same(t, parse(t, got), parse(t, want))
	hmtx := func(b []byte) []byte {
		for e := b[12:]; ; e = e[16:] {
			if string(e[:4]) == "hmtx" {
				off, size := binary.BigEndian.Uint32(e[8:]), binary.BigEndian.Uint32(e[12:])
				return b[off : off+size]
			}
		}
	}
	if !bytes.Equal(hmtx(got), hmtx(want)) {
		t.Error("the table hmtx differs")
	}
}

// stored is data in the format of Brotli that is not compressed.
func stored(b []byte) []byte {
	out := []byte{}
	bits, n := uint64(0), 0
	put := func(v, size int) {
		bits |= uint64(v) << n
		for n += size; n >= 8; n -= 8 {
			out = append(out, byte(bits))
			bits >>= 8
		}
	}
	put(0, 1) // the window
	for len(b) > 0 {
		part := b[:min(len(b), 1<<16)]
		b = b[len(part):]
		put(0, 1)
		put(0, 2)
		put(len(part)-1, 16)
		put(1, 1)
		if n > 0 {
			put(0, 8-n)
		}
		out = append(out, part...)
	}
	return append(out, 3)
}

// collection packs fonts as a collection, in which all share what is equal.
func collection(fonts ...[]byte) []byte {
	var dir, faces, data []byte
	count := 0
	seen := map[string]int{}
	for _, f := range fonts {
		n := int(binary.BigEndian.Uint16(f[4:]))
		faces = append(append(faces, byte(n)), f[:4]...)
		for i := range n {
			e := f[12+16*i:]
			off, size := binary.BigEndian.Uint32(e[8:]), binary.BigEndian.Uint32(e[12:])
			table := f[off : off+size]
			key := string(e[:4]) + string(table)
			k, ok := seen[key]
			if !ok {
				k = count
				seen[key] = k
				count++
				flags := byte(63)
				if s := string(e[:4]); s == "glyf" || s == "loca" {
					flags |= 3 << 6 // as it is
				}
				dir = append(append(dir, flags), e[:4]...)
				for shift := 28; shift > 0; shift -= 7 {
					if size>>shift != 0 {
						dir = append(dir, byte(size>>shift)|128)
					}
				}
				dir = append(dir, byte(size&127))
				data = append(data, table...)
			}
			faces = append(faces, byte(k))
		}
	}
	packed := stored(data)
	head := make([]byte, 48)
	copy(head, "wOF2ttcf")
	binary.BigEndian.PutUint16(head[12:], uint16(count))
	binary.BigEndian.PutUint32(head[20:], uint32(len(packed)))
	out := append(head, dir...)
	out = append(out, 0, 1, 0, 0, byte(len(fonts)))
	return append(append(out, faces...), packed...)
}

func TestCollection(t *testing.T) {
	a := read(t, "../internal/testfonts/data/SourceSerifVariable.ttf")
	b := read(t, "../internal/testfonts/data/NotoSansDevanagari.ttf")
	got, err := Decode(collection(a, b, a))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > len(a)+len(b)+2000 {
		t.Errorf("%d bytes: the tables are not shared", len(got))
	}
	fonts, err := font.ParseCollection(got)
	if err != nil || len(fonts) != 3 {
		t.Fatal(len(fonts), err)
	}
	same(t, fonts[0], parse(t, a))
	same(t, fonts[1], parse(t, b))
	same(t, fonts[2], parse(t, a))
}

func FuzzDecode(f *testing.F) {
	f.Add(read(f, "testdata/NotoSansDevanagari-hmtx.woff2"))
	for _, name := range []string{"SourceSerifVariable", "NotoSansDevanagari"} {
		for _, ext := range []string{".woff", ".woff2"} {
			f.Add(read(f, "testdata/"+name+ext))
		}
	}
	f.Add(collection(read(f, "../internal/testfonts/data/SourceSerifVariable.ttf")))
	f.Fuzz(func(t *testing.T, data []byte) {
		out, err := Decode(data)
		if err != nil {
			return
		}
		if len(out) > max(MaxSize, len(data)) {
			t.Fatal(len(out))
		}
		if Is(data) {
			if again, err := Decode(slices.Clone(data)); err != nil || !bytes.Equal(out, again) {
				t.Fatal("another result")
			}
		}
	})
}

// FuzzTransform damages the tables before they are packed, which FuzzDecode
// seldom gets to.
func FuzzTransform(f *testing.F) {
	f.Add([]byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 2, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0, 0, 0, 0, 0, 4, 0, 0, 0, 0, 0, 1, 1, 0x80, 5, 0, 0, 0, 0, 0}, []byte{1, 0, 5}, 1)
	f.Fuzz(func(t *testing.T, glyf, hmtx []byte, full int) {
		const limit = 1 << 20
		g, l, left, ok := glyphs(glyf, limit)
		if ok && len(g)+len(l) > limit {
			t.Fatal(len(g), len(l))
		}
		if ok {
			metrics(hmtx, full, left)
		}
	})
}

func BenchmarkDecode(b *testing.B) {
	for _, ext := range []string{".woff", ".woff2"} {
		packed := read(b, "testdata/NotoSansDevanagari"+ext)
		b.Run(ext, func(b *testing.B) {
			for b.Loop() {
				if _, err := Decode(packed); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func FuzzLeftEdges(f *testing.F) {
	f.Add([]byte{0, 1, 0, 5, 0, 0, 0, 0, 0, 0, 0, 0}, []byte{0, 0, 0, 6}, 1, false)
	f.Fuzz(func(t *testing.T, glyf, loca []byte, n int, long bool) {
		n &= 0xffff
		if left := leftEdges(glyf, loca, n, long); left != nil && len(left) != n {
			t.Fatal(len(left), n)
		}
	})
}
