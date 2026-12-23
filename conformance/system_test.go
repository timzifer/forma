package conformance

import (
	"math"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/system"
)

// openTypeWeight is a weight of fontconfig in the numbers of OpenType.
func openTypeWeight(w float64) float64 {
	table := [][2]float64{{0, 100}, {40, 200}, {50, 300}, {55, 350}, {75, 380}, {80, 400}, {100, 500}, {180, 600}, {200, 700}, {205, 800}, {210, 900}, {215, 1000}}
	for i := 1; i < len(table); i++ {
		if a, b := table[i-1], table[i]; w <= b[0] {
			return a[1] + (w-a[0])*(b[1]-a[1])/(b[0]-a[0])
		}
	}
	return 1000
}

// TestSystem compares what is known of the fonts of the machine with fontconfig.
func TestSystem(t *testing.T) {
	t.Parallel()
	const format = `%{file}|%{index}|%{family[0]}|%{weight}|%{width}|%{slant}|%{color}|%{variable}|%{charset}\n`
	out, err := exec.Command("fc-list", "-f", format).Output()
	if err != nil {
		lack(t, "no fontconfig:", err)
	}
	faces := map[string]*system.Face{}
	s := system.New()
	for i, f := range s.Faces() {
		faces[f.File+"|"+strconv.Itoa(f.Index)] = &s.Faces()[i]
	}
	seen := map[string]bool{}
	n, chars := 0, 0
	for line := range strings.Lines(string(out)) {
		v := strings.Split(strings.TrimSpace(line), "|")
		if len(v) != 9 {
			t.Fatal(line)
		}
		switch strings.ToLower(filepath.Ext(v[0])) {
		case ".ttf", ".otf", ".ttc", ".otc":
		default:
			continue // Type 1 and pictures
		}
		index, _ := strconv.Atoi(v[1])
		key := v[0] + "|" + strconv.Itoa(index&0xffff)
		f := faces[key]
		if f == nil {
			t.Errorf("%s: not found", key)
			continue
		}
		if v[7] == "True" || index>>16 != 0 || seen[key] {
			continue // the fonts within a variable one
		}
		seen[key] = true
		n++
		weight, _ := strconv.ParseFloat(v[3], 64)
		width, _ := strconv.ParseFloat(v[4], 64)
		if want := openTypeWeight(weight); math.Abs(want-float64(f.Weight[0])) > 1 && f.Weight[0] == f.Weight[1] {
			t.Errorf("%s: weight %v, want %v", key, f.Weight[0], want)
		}
		if math.Abs(width-float64(f.Stretch[0])) > 1 && f.Stretch[0] == f.Stretch[1] {
			t.Errorf("%s: width %v, want %v", key, f.Stretch[0], width)
		}
		if f.Italic != (v[5] != "0") || f.Color != (v[6] == "True") {
			t.Errorf("%s: italic %v, colour %v, want %s, %s", key, f.Italic, f.Color, v[5], v[6])
		}
		if f.Family != v[2] {
			if m, ok := s.Match(system.Query{Families: []string{v[2]}}); !ok || m.Family != f.Family {
				t.Errorf("%s: %q is %q in fontconfig, which leads to %q", key, f.Family, v[2], m.Family)
			}
		}
		g, err := s.Open(*f)
		if err != nil {
			t.Error(key, err)
			continue
		}
		if g.Symbolic() || strings.HasSuffix(v[0], "unifont_upper_sample.otf") {
			// The sample of Unifont 16.0.04 has a damaged subtable of format 0, which
			// comes first in the order of HarfBuzz; fontconfig takes another.
			continue
		}
		var want []rune
		for r := range strings.FieldsSeq(v[8]) {
			a, b, _ := strings.Cut(r, "-")
			lo, _ := strconv.ParseInt(a, 16, 32)
			hi, err := strconv.ParseInt(b, 16, 32)
			if err != nil {
				hi = lo
			}
			for ; lo <= hi; lo++ {
				want = append(want, rune(lo))
			}
		}
		chars += len(want)
		// fontconfig leaves out control characters without a shape.
		control := func(r rune) bool { return r < 0x20 }
		want = slices.DeleteFunc(want, control)
		if got := slices.DeleteFunc(slices.Collect(g.Characters()), control); !slices.Equal(got, want) {
			t.Errorf("%s: %d characters, want %d%s", key, len(got), len(want), firstDifference(g, got, want))
		}
	}
	t.Log(n, "fonts,", chars, "characters")
}

func firstDifference(f *font.Font, a, b []rune) string {
	var s strings.Builder
	n := 0
	for _, r := range a {
		if _, ok := slices.BinarySearch(b, r); !ok && n < 6 {
			n++
			s.WriteString(" +" + strconv.FormatInt(int64(r), 16) + "=" + strconv.Itoa(int(f.Glyph(r))))
		}
	}
	for _, r := range b {
		if _, ok := slices.BinarySearch(a, r); !ok && n < 12 {
			n++
			s.WriteString(" -" + strconv.FormatInt(int64(r), 16))
		}
	}
	return s.String()
}
