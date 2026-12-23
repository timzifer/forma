package conformance

import (
	"bytes"
	"encoding/binary"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/timzifer/forma/font"
	own "github.com/timzifer/forma/internal/brotli"
	"github.com/timzifer/forma/woff"
)

const dejaVuMono = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"

const woffVersion = "4.69.1 1.2.1" // fontTools and brotli

// TestBrotli unpacks what another library packed, at every level.
func TestBrotli(t *testing.T) {
	var texts [][]byte
	files, _ := filepath.Glob("*.go")
	more, _ := filepath.Glob(filepath.Join(moduleDir("github.com/andybalholm/brotli"), "testdata", "*"))
	fonts := allFonts(t)
	for _, f := range append(append(files, more...), fonts[0], fonts[len(fonts)/2], fonts[len(fonts)-1]) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, b[:min(len(b), 1<<20)])
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		b := make([]byte, r.IntN(5000))
		n := 1 + r.IntN(256)
		for i := range b {
			if b[i] = byte(r.IntN(n)); i > 20 && r.IntN(4) != 0 {
				b[i] = b[i-1-r.IntN(20)]
			}
		}
		texts = append(texts, b)
	}
	// Words of the dictionary, in all kinds of writing.
	texts = append(texts, []byte(strings.Repeat("The time of the world, and International Government; Время и Общество. ", 3)))
	// In parts, to use all processors.
	for part := range 8 {
		t.Run(strconv.Itoa(part), func(t *testing.T) {
			t.Parallel()
			for i := part; i < len(texts); i += 8 {
				unpack(t, i, texts[i])
			}
		})
	}
}

func unpack(t *testing.T, i int, text []byte) {
	for level := range 12 {
		if len(text) > 200_000 && level > 9 {
			continue // slow
		}
		for _, window := range []int{0, 10, 16, 24} {
			var packed bytes.Buffer
			w := brotli.NewWriterOptions(&packed, brotli.WriterOptions{Quality: level, LGWin: window})
			_, _ = w.Write(text[:len(text)/2])
			if window == 16 {
				_ = w.Flush()
			}
			_, _ = w.Write(text[len(text)/2:])
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := own.Decode(packed.Bytes(), len(text))
			if err != nil || !bytes.Equal(got, text) {
				t.Fatalf("text %d of %d bytes, level %d, window %d: %d bytes, %v", i, len(text), level, window, len(got), err)
			}
			if len(text) > 0 {
				if _, err := own.Decode(packed.Bytes(), len(text)-1); err == nil {
					t.Fatalf("text %d: more than allowed", i)
				}
			}
			if len(text) > 200_000 {
				break
			}
		}
	}
}

func fontTables(b []byte) map[string][]byte {
	u32 := func(i int) int { return int(binary.BigEndian.Uint32(b[i:])) }
	m := map[string][]byte{}
	for i := range int(b[4])<<8 | int(b[5]) {
		e := 12 + 16*i
		m[string(b[e:e+4])] = b[u32(e+8) : u32(e+8)+u32(e+12)]
	}
	return m
}

// glyphData returns the bounds of a glyph and its instructions, or for a
// composite glyph all of it. The rest can be written in several ways.
func glyphData(tables map[string][]byte, g int) []byte {
	loca, glyf := tables["loca"], tables["glyf"]
	var from, to int
	if tables["head"][51] == 0 {
		from, to = 2*int(binary.BigEndian.Uint16(loca[2*g:])), 2*int(binary.BigEndian.Uint16(loca[2*g+2:]))
	} else {
		from, to = int(binary.BigEndian.Uint32(loca[4*g:])), int(binary.BigEndian.Uint32(loca[4*g+4:]))
	}
	b := glyf[from:to]
	if len(b) == 0 {
		return nil
	}
	if n := int(int16(binary.BigEndian.Uint16(b))); n >= 0 {
		n = 10 + 2*n
		return b[:n+2+int(binary.BigEndian.Uint16(b[n:]))]
	}
	return bytes.TrimRight(b, "\x00")
}

// metricsFit reports whether the table hmtx has the size that hhea and maxp say.
func metricsFit(tables map[string][]byte) bool {
	hhea, maxp := tables["hhea"], tables["maxp"]
	if len(hhea) < 36 || len(maxp) < 6 {
		return tables["hmtx"] == nil
	}
	full, n := int(binary.BigEndian.Uint16(hhea[34:])), int(binary.BigEndian.Uint16(maxp[4:]))
	return len(tables["hmtx"]) >= 2*n+2*full
}

// TestWOFF unpacks fonts that fontTools packed.
func TestWOFF(t *testing.T) {
	t.Parallel()
	var paths []string
	for i, p := range allFonts(t) {
		if s, err := os.Stat(p); err == nil && s.Size() < 400_000 && i%5 == 0 && !strings.HasSuffix(p, "c") {
			paths = append(paths, p)
		}
	}
	// fontTools 4.69.1 makes the table hmtx of this font too short if it was
	// transformed: the font has to be second of three.
	if _, err := os.Stat(dejaVuMono); err == nil {
		paths = slices.DeleteFunc(paths, func(p string) bool { return p == dejaVuMono })
		paths = slices.Insert(paths, 1, dejaVuMono)
	}
	dir := t.TempDir()
	cmd := exec.Command("python3", append([]string{"oracle/woff.py", dir}, paths...)...)
	out, err := cmd.Output()
	if err != nil {
		lack(t, "no fontTools with brotli: pip install fonttools==4.69.1 brotli==1.2.1:", err)
	}
	version(t, "fontTools and brotli", strings.TrimSpace(string(out)), woffVersion)
	fonts, glyphs := 0, 0
	for i, path := range paths {
		for _, ext := range []string{".woff", ".woff2"} {
			name := filepath.Join(dir, strconv.Itoa(i)+ext)
			ref, err := os.ReadFile(name + ".ttf")
			if err != nil {
				continue
			}
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			got, err := woff.Decode(data)
			if err != nil {
				t.Errorf("%s%s: %v", path, ext, err)
				continue
			}
			fonts++
			a, b := fontTables(got), fontTables(ref)
			if !metricsFit(b) {
				// The reference contradicts itself. Packing loses nothing, so the
				// font itself says what is right, if it is sound.
				source, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if s := fontTables(source); metricsFit(s) {
					t.Logf("%s%s: fontTools and brotli %s make a table hmtx of %d bytes, which does not fit hhea and maxp; compared with the font itself",
						path, ext, woffVersion, len(b["hmtx"]))
					ref, b["hmtx"] = source, s["hmtx"] // ref only gives the outlines from here on
				}
			}
			if len(a) != len(b) {
				t.Errorf("%s%s: %d tables, want %d", path, ext, len(a), len(b))
			}
			for tag, want := range b {
				have := a[tag]
				switch tag {
				case "head": // but for the checksum
					have, want = append(have[:8:8], have[12:]...), append(want[:8:8], want[12:]...)
				case "glyf", "loca":
					if ext == ".woff2" {
						continue
					}
				}
				if !bytes.Equal(have, want) {
					t.Errorf("%s%s: table %s differs", path, ext, tag)
				}
			}
			if ext == ".woff" || b["glyf"] == nil {
				continue
			}
			fa, err1 := font.Parse(got)
			fb, err2 := font.Parse(ref)
			if err1 != nil || err2 != nil {
				if (err1 == nil) != (err2 == nil) {
					t.Errorf("%s: %v, want %v", path, err1, err2)
				}
				continue
			}
			var oa, ob font.Outline
			for g := range fb.NumGlyphs() {
				if !bytes.Equal(glyphData(a, g), glyphData(b, g)) {
					t.Errorf("%s: the data of glyph %d differs", path, g)
					break
				}
				oa, ob = font.Outline{}, font.Outline{}
				fa.Outline(&oa, font.GID(g))
				fb.Outline(&ob, font.GID(g))
				if !slices.Equal(oa.Ops, ob.Ops) || !slices.Equal(oa.Points, ob.Points) {
					t.Errorf("%s: the outline of glyph %d differs", path, g)
					break
				}
				glyphs++
			}
		}
	}
	t.Log(fonts, "files,", glyphs, "glyphs")
}

func BenchmarkBrotli(b *testing.B) {
	text, err := os.ReadFile(notoDir + "NotoSans-Regular.ttf")
	if err != nil {
		b.Skip(err)
	}
	var packed bytes.Buffer
	w := brotli.NewWriterLevel(&packed, 11)
	_, _ = w.Write(text)
	_ = w.Close()
	b.Run("forma", func(b *testing.B) {
		b.SetBytes(int64(len(text)))
		for b.Loop() {
			if _, err := own.Decode(packed.Bytes(), len(text)); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("andybalholm", func(b *testing.B) {
		b.SetBytes(int64(len(text)))
		for b.Loop() {
			if _, err := io.Copy(io.Discard, brotli.NewReader(bytes.NewReader(packed.Bytes()))); err != nil {
				b.Fatal(err)
			}
		}
	})
}
