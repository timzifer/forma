package system

import (
	"encoding/binary"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf16"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/be"
)

// Limits of what is read.
const (
	maxFiles = 1 << 14
	maxDirs  = 1 << 14
	maxDepth = 8
	maxFaces = 256
	maxTable = 1 << 22
	maxNames = 64 // of a font
)

// faceData is what a Face does not show.
type faceData struct {
	offset  int64    // of the directory of tables in the file
	aliases []string // names of the family in other languages

	once  sync.Once
	chars charset
}

func (s *Fonts) load() {
	s.once.Do(func() {
		paths := walk(s.dirs)
		found := make([][]Face, len(paths))
		each(len(paths), func(i int) { found[i] = readFaces(paths[i]) })
		s.faces = slices.Concat(found...)
		s.byFamily, s.byName = map[string][]int{}, map[string]int{}
		for i := range s.faces {
			f := &s.faces[i]
			// Of fonts with the same name the first stays.
			for _, name := range [...]string{f.PostScript, f.Full, f.Family + f.Style} {
				if k := fold(name); k != "" {
					if _, ok := s.byName[k]; !ok {
						s.byName[k] = i
					}
				}
			}
			var seen []string
			for _, name := range append([]string{f.Family}, f.data.aliases...) {
				if k := fold(name); k != "" && !slices.Contains(seen, k) {
					seen = append(seen, k)
					s.byFamily[k] = append(s.byFamily[k], i)
				}
			}
		}
	})
}

// each calls do for the numbers up to n. There are more goroutines than processors, as
// they wait for the disk if the files are not in memory yet.
func each(n int, do func(int)) {
	workers := min(max(4*runtime.GOMAXPROCS(0), 16), n, 64)
	var next atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				do(i)
			}
		})
	}
	wg.Wait()
}

// walk returns the font files in dirs and below, sorted within each directory. It
// follows links, and visits a directory once.
func walk(dirs []string) []string {
	var out []string
	seen := map[string]bool{}
	var visit func(dir string, depth int)
	visit = func(dir string, depth int) {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			real = filepath.Clean(dir)
		}
		if seen[real] || len(seen) >= maxDirs {
			return
		}
		seen[real] = true
		entries, _ := os.ReadDir(dir) // what cannot be read is not there
		for _, e := range entries {
			path, mode := filepath.Join(dir, e.Name()), e.Type()
			isFont := false
			switch strings.ToLower(filepath.Ext(path)) {
			case ".ttf", ".otf", ".ttc", ".otc":
				isFont = true
			}
			if mode&fs.ModeSymlink != 0 {
				info, err := os.Stat(path)
				if err != nil {
					continue
				}
				mode = info.Mode()
			}
			switch {
			case mode.IsDir() && depth < maxDepth:
				visit(path, depth+1)
			case mode.IsRegular() && isFont && len(out) < maxFiles:
				out = append(out, path)
			}
		}
	}
	for _, dir := range dirs {
		visit(dir, 0)
	}
	return out
}

// directory reads where the tables of a font are.
func directory(r io.ReaderAt, off int64) []record {
	var head [12]byte
	if _, err := r.ReadAt(head[:], off); err != nil {
		return nil
	}
	b := make([]byte, 16*int(binary.BigEndian.Uint16(head[4:])))
	if _, err := r.ReadAt(b, off+12); err != nil {
		return nil
	}
	out := make([]record, 0, len(b)/16)
	for ; len(b) > 0; b = b[16:] {
		out = append(out, record{string(b[:4]), binary.BigEndian.Uint32(b[8:]), binary.BigEndian.Uint32(b[12:])})
	}
	return out
}

type record struct {
	tag       string
	off, size uint32
}

// partly makes a font of some tables, with which package font can tell what they
// say. It returns nil if that is no font.
func partly(r io.ReaderAt, dir []record, tags ...string) *font.Font {
	type part struct {
		tag  string
		data []byte
	}
	var parts []part
	for _, e := range dir {
		if !slices.Contains(tags, e.tag) || e.size > maxTable {
			continue
		}
		if e.tag == "post" { // the names of the glyphs are long
			e.size = min(e.size, 32)
		}
		b := make([]byte, e.size)
		if n, err := r.ReadAt(b, int64(e.off)); err != nil {
			b = b[:n] // some fonts state a length beyond the end of the file
		}
		parts = append(parts, part{e.tag, b})
	}
	out := make([]byte, 12+16*len(parts))
	copy(out, "\x00\x01\x00\x00")
	binary.BigEndian.PutUint16(out[4:], uint16(len(parts)))
	for i, p := range parts {
		e := out[12+16*i:]
		copy(e, p.tag)
		binary.BigEndian.PutUint32(e[8:], uint32(len(out)))
		binary.BigEndian.PutUint32(e[12:], uint32(len(p.data)))
		out = append(out, p.data...)
	}
	f, err := font.Parse(out)
	if err != nil {
		return nil
	}
	return f
}

// readFaces reads what the fonts of a file say of themselves.
func readFaces(path string) []Face {
	r, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer r.Close()
	var head [12]byte
	if _, err := r.ReadAt(head[:], 0); err != nil {
		return nil
	}
	offsets := []int64{0}
	if string(head[:4]) == "ttcf" {
		b := make([]byte, 4*min(binary.BigEndian.Uint32(head[8:]), maxFaces))
		if _, err := r.ReadAt(b, 12); err != nil {
			return nil
		}
		offsets = offsets[:0]
		for ; len(b) > 0; b = b[4:] {
			offsets = append(offsets, int64(binary.BigEndian.Uint32(b)))
		}
	}
	var out []Face
	for i, off := range offsets {
		dir := directory(r, off)
		f := partly(r, dir, "head", "maxp", "name", "OS/2", "post", "fvar")
		if f == nil {
			continue
		}
		has := func(tag string) bool { return slices.ContainsFunc(dir, func(e record) bool { return e.tag == tag }) }
		face := Face{
			File: path, Index: i,
			Family: clean(f.Family()), Style: clean(f.Style()), Full: clean(f.Name(4)), PostScript: clean(f.Name(6)),
			Weight: [2]float32{float32(f.Weight()), float32(f.Weight())}, Stretch: [2]float32{f.Stretch(), f.Stretch()},
			Italic: f.Italic(), Monospaced: f.Monospaced(),
			Color: has("COLR") && has("CPAL") || has("CBDT") && has("CBLC") || has("sbix"),
			data:  &faceData{offset: off, aliases: families(f)},
		}
		for _, a := range f.Axes() {
			switch a.Tag {
			case "wght":
				face.Weight = [2]float32{a.Min, a.Max}
			case "wdth":
				face.Stretch = [2]float32{a.Min, a.Max}
			}
		}
		if face.Family == "" {
			face.Family = face.PostScript
		}
		out = append(out, face)
	}
	return out
}

func clean(s string) string { return strings.TrimSpace(strings.Trim(s, "\x00")) }

// families returns the names of the family of a font in all languages, those of
// Windows that split a family into groups of four too.
func families(f *font.Font) []string {
	t := f.Table("name")
	text := t.At16(4)
	var out []string
	for i := range t.Count(2, 6, 12) {
		r := 6 + 12*i
		id, platform, encoding := t.U16(r+6), t.U16(r), t.U16(r+2)
		if id != 1 && id != 16 || platform != 0 && (platform != 3 || encoding > 10) || len(out) == maxNames {
			continue
		}
		b := text.Slice(t.U16(r+10), t.U16(r+8))
		if s := clean(wide(b)); s != "" && len(s) < 256 && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func wide(b be.Data) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b.U16(2 * i))
	}
	return string(utf16.Decode(u))
}

// A charset is a set of characters.
type charset struct {
	pages []uint16 // characters >> 8, sorted
	bits  [][8]uint32
	marks [2]uint32 // code pages of OS/2
}

func (c *charset) has(r rune) bool {
	i, ok := slices.BinarySearch(c.pages, uint16(uint32(r)>>8))
	return ok && c.bits[i][r>>5&7]&(1<<(r&31)) != 0
}

// characters returns what the font has characters for.
func (f *Face) characters() *charset {
	d := f.data
	d.once.Do(func() {
		r, err := os.Open(f.File)
		if err != nil {
			return
		}
		defer r.Close()
		g := partly(r, directory(r, d.offset), "head", "maxp", "cmap", "OS/2")
		if g == nil || g.Symbolic() {
			return // what a font of symbols has is not what the characters mean
		}
		c := &d.chars
		for r := range g.Characters() {
			page := uint16(r >> 8)
			if n := len(c.pages); n == 0 || c.pages[n-1] != page {
				c.pages, c.bits = append(c.pages, page), append(c.bits, [8]uint32{})
			}
			c.bits[len(c.bits)-1][r>>5&7] |= 1 << (r & 31)
		}
		c.pages, c.bits = slices.Clip(c.pages), slices.Clip(c.bits)
		if t := g.Table("OS/2"); t.U16(0) >= 1 {
			c.marks = [2]uint32{t.U32(78), t.U32(82)}
		}
	})
	return &d.chars
}
