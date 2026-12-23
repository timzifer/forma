package conformance

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/timzifer/forma/font"
)

const freeTypeVersion = "2.13.2"

// ftFont is a font as FreeType reads it.
type ftFont struct {
	upem   int
	codes  []int
	glyphs []*ftGlyph
}

type ftGlyph struct {
	advance  float64
	name     string
	contours [][][3]float64
}

func (f *ftFont) UnmarshalJSON(b []byte) error {
	return json.Unmarshal(b, &[]any{&f.upem, &f.codes, &f.glyphs})
}

func (g *ftGlyph) UnmarshalJSON(b []byte) error {
	return json.Unmarshal(b, &[]any{&g.advance, &g.name, &g.contours})
}

func freeType(t *testing.T, paths []string) []*ftFont {
	t.Helper()
	cmd := exec.Command("python3", append([]string{"oracle/outlines.py"}, paths...)...)
	var msg bytes.Buffer
	cmd.Stderr = &msg
	out, err := cmd.Output()
	if err != nil {
		lack(t, "no freetype-py: pip install freetype-py==2.5.1:", err, msg.String())
	}
	s := bufio.NewScanner(bytes.NewReader(out))
	s.Buffer(nil, len(out)+1)
	s.Scan()
	version(t, "FreeType", s.Text(), freeTypeVersion)
	var fonts []*ftFont
	for s.Scan() {
		var f *ftFont
		if err := json.Unmarshal(s.Bytes(), &f); err != nil {
			t.Fatal(err)
		}
		fonts = append(fonts, f)
	}
	if len(fonts) != len(paths) {
		t.Fatalf("%d fonts, want %d: %s", len(fonts), len(paths), &msg)
	}
	return fonts
}

type curve struct {
	op font.Op
	p  [3]font.Point
}

// curves returns the contours of an outline without steps that do not move.
func curves(o *font.Outline) [][]curve {
	var out [][]curve
	var at font.Point
	k := 0
	for _, op := range o.Ops {
		c := curve{op: op}
		n := [...]int{1, 1, 2, 3, 0}[op]
		copy(c.p[:], o.Points[k:k+n])
		k += n
		switch op {
		case font.MoveTo:
			out = append(out, []curve{c})
			at = c.p[0]
		case font.Close:
			// The line back is the same whether it is written or not.
			l := &out[len(out)-1]
			if z := (*l)[len(*l)-1]; z.op == font.LineTo && near(z.p[0], (*l)[0].p[0]) {
				*l = (*l)[:len(*l)-1]
			}
		default:
			end := c.p[n-1]
			if op != font.LineTo || !near(end, at) {
				out[len(out)-1] = append(out[len(out)-1], c)
				at = end
			}
		}
	}
	out = slices.DeleteFunc(out, func(c []curve) bool { return len(c) < 2 })
	// FreeType draws an accent before its letter.
	slices.SortStableFunc(out, func(a, b []curve) int {
		p, q := a[0].p[0], b[0].p[0]
		return cmp.Or(cmp.Compare(math.Round(float64(p.X)/8), math.Round(float64(q.X)/8)), cmp.Compare(math.Round(float64(p.Y)/8), math.Round(float64(q.Y)/8)))
	})
	return out
}

// near allows for FreeType giving whole units.
func near(a, b font.Point) bool {
	return math.Abs(float64(a.X-b.X)) <= 1.01 && math.Abs(float64(a.Y-b.Y)) <= 1.01
}

func (g *ftGlyph) outline(scale float64) *font.Outline {
	o := new(font.Outline)
	add := func(op font.Op, p ...[3]float64) {
		o.Ops = append(o.Ops, op)
		for _, p := range p {
			o.Points = append(o.Points, font.Point{X: float32(p[0] * scale), Y: float32(p[1] * scale)})
		}
	}
	for _, c := range g.contours {
		if len(c) == 0 {
			continue
		}
		add(font.MoveTo, c[0])
		for i := 1; i < len(c); {
			switch {
			case c[i][2] == 1:
				add(font.LineTo, c[i])
				i++
			case i+2 < len(c):
				add(font.CubicTo, c[i], c[i+1], c[i+2])
				i += 3
			default:
				add(font.CubicTo, c[i], c[min(i+1, len(c)-1)], c[0])
				i = len(c)
			}
		}
		add(font.Close)
	}
	return o
}

func sameCurves(a, b [][]curve) error {
	if len(a) != len(b) {
		return fmt.Errorf("%d contours, want %d", len(a), len(b))
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return fmt.Errorf("contour %d has %d parts, want %d", i, len(a[i]), len(b[i]))
		}
		for k := range a[i] {
			x, y := a[i][k], b[i][k]
			if x.op != y.op || !near(x.p[0], y.p[0]) || !near(x.p[1], y.p[1]) || !near(x.p[2], y.p[2]) {
				return fmt.Errorf("contour %d, part %d: %v, want %v", i, k, x, y)
			}
		}
	}
	return nil
}

// programs returns bare font programs: files of Type 1 of the system, the CFF
// tables of its OpenType fonts, and what is in the directory FORMA_PROGRAMS, such
// as fonts taken out of PDF files.
func programs(t *testing.T) []string {
	var out []string
	for _, pattern := range []string{"/usr/share/fonts/X11/Type1/*.pfb", "/usr/share/fonts/type1/*/*.t1", "/usr/share/fonts/type1/*/*.pfb"} {
		m, _ := filepath.Glob(pattern)
		out = append(out, m...)
	}
	dir := t.TempDir()
	for i, path := range allFonts(t) {
		if s, err := os.Stat(path); err != nil || s.Size() > 1<<20 {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if f, err := font.Parse(data); err == nil {
			if d := f.Table("CFF "); d != nil {
				name := filepath.Join(dir, strconv.Itoa(i)+"-"+filepath.Base(path)+".cff")
				if err := os.WriteFile(name, d, 0o644); err != nil {
					t.Fatal(err)
				}
				out = append(out, name)
			}
		}
	}
	if own := os.Getenv("FORMA_PROGRAMS"); own != "" {
		for _, ext := range []string{"*.t1", "*.cff"} {
			m, _ := filepath.Glob(filepath.Join(own, ext))
			out = append(out, m...)
		}
	}
	return out
}

func parseProgram(path string, data []byte) (*font.Font, error) {
	if data[0] == 1 {
		return font.ParseCFF(data)
	}
	return font.ParseType1(data)
}

func compareProgram(t *testing.T, name string, f *font.Font, ref *ftFont, only []font.GID) int {
	n := 0
	bad := func(format string, args ...any) {
		if n++; n <= 3 {
			t.Errorf("%s: "+format, append([]any{name}, args...)...)
		}
	}
	if f.NumGlyphs() != len(ref.glyphs) && !f.CIDKeyed() {
		bad("%d glyphs, want %d", f.NumGlyphs(), len(ref.glyphs))
	}
	scale := 1.0
	if f.CIDKeyed() {
		scale = float64(f.UnitsPerEm()) / float64(ref.upem)
	} else if f.UnitsPerEm() != ref.upem {
		bad("%d units per em, want %d", f.UnitsPerEm(), ref.upem)
	}
	var o font.Outline
	count := 0
	for g, want := range ref.glyphs {
		if want == nil || only != nil && !f.CIDKeyed() && !slices.Contains(only, font.GID(g)) {
			continue
		}
		gid := font.GID(g)
		if f.CIDKeyed() { // FreeType goes by the identifiers
			var ok bool
			if gid, ok = f.GlyphByCID(g); !ok || only != nil && !slices.Contains(only, gid) {
				continue
			}
		} else if want.name != "" {
			var ok bool
			if gid, ok = f.GlyphByName(want.name); !ok {
				bad("no glyph %q", want.name)
				continue
			}
		}
		if a := float64(f.Advance(gid)); math.Abs(a-want.advance*scale) > 1.5 {
			bad("glyph %d %s is %v wide, want %v", g, want.name, a, want.advance*scale)
		}
		f.Outline(&o, gid)
		if err := sameCurves(curves(&o), curves(want.outline(scale))); err != nil {
			bad("glyph %d %s: %v", g, want.name, err)
		}
		count++
	}
	for code, want := range ref.codes {
		g, _ := f.GlyphByCode(byte(code))
		if want < len(ref.glyphs) && ref.glyphs[want] != nil && only == nil && f.GlyphName(g) != ref.glyphs[want].name {
			bad("code %d is %q, want %q", code, f.GlyphName(g), ref.glyphs[want].name)
		}
	}
	return count
}

// TestPrograms compares bare CFF and Type 1 fonts with FreeType, and then
// subsets of them.
func TestPrograms(t *testing.T) {
	paths := programs(t)
	for part := range 4 {
		t.Run(strconv.Itoa(part), func(t *testing.T) {
			t.Parallel()
			var some []string
			for i := part; i < len(paths); i += 4 {
				some = append(some, paths[i])
			}
			testPrograms(t, some)
		})
	}
}

func testPrograms(t *testing.T, paths []string) {
	refs := freeType(t, paths)
	dir := t.TempDir()
	type subset struct {
		path string
		name string
		f    *font.Font
		keep []font.GID
	}
	var subsets []subset
	fonts, glyphs := 0, 0
	for i, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(path)
		f, err := parseProgram(path, data)
		if (err == nil) != (refs[i] != nil) {
			t.Errorf("%s: %v, FreeType reads it: %v", name, err, refs[i] != nil)
		}
		if err != nil || refs[i] == nil {
			continue
		}
		fonts++
		glyphs += compareProgram(t, name, f, refs[i], nil)
		if data[0] != 1 {
			continue
		}
		var keep []font.GID
		for g := 1; g < f.NumGlyphs() && len(keep) < 40; g += 1 + f.NumGlyphs()/40 {
			keep = append(keep, font.GID(g))
		}
		sub, err := f.SubsetCFF(keep)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if f.NumGlyphs() > 200 && f.NumGlyphs() < 20000 && len(sub) > len(data)*3/4 {
			t.Errorf("%s: the subset has %d of %d bytes", name, len(sub), len(data))
		}
		s := subset{filepath.Join(dir, strconv.Itoa(i)+".cff"), name + " subset", nil, keep}
		if s.f, err = font.ParseCFF(sub); err != nil {
			t.Errorf("%s: %v", s.name, err)
			continue
		}
		if err := os.WriteFile(s.path, sub, 0o644); err != nil {
			t.Fatal(err)
		}
		subsets = append(subsets, s)
	}
	t.Log(fonts, "programs,", glyphs, "glyphs")
	if len(subsets) == 0 {
		return
	}
	paths = nil
	for _, s := range subsets {
		paths = append(paths, s.path)
	}
	glyphs = 0
	for i, ref := range freeType(t, paths) {
		if ref == nil {
			t.Errorf("%s: FreeType cannot read it", subsets[i].name)
			continue
		}
		glyphs += compareProgram(t, subsets[i].name, subsets[i].f, ref, subsets[i].keep)
	}
	t.Log(len(subsets), "subsets,", glyphs, "glyphs")
}
