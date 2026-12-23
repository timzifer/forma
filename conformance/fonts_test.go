package conformance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/fonts/arimo"
	"github.com/timzifer/forma/fonts/cjk/notosansjp"
	"github.com/timzifer/forma/fonts/cousine"
	"github.com/timzifer/forma/fonts/goregular"
	"github.com/timzifer/forma/fonts/tinos"
)

// TestFonts reads the fonts of the modules fonts and fonts/cjk.
func TestFonts(t *testing.T) {
	a, _ := filepath.Glob("../fonts/*/*.ttf")
	b, _ := filepath.Glob("../fonts/cjk/*/*.ttf")
	if len(a) != 20 || len(b) != 3 {
		t.Errorf("%d and %d fonts", len(a), len(b))
	}
	for _, name := range append(a, b...) {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := font.Parse(data)
		if err != nil || !f.HasCharacters() || !f.HasOutlines() || f.CFF() {
			t.Errorf("%s: %v", name, err)
		}
		dir := filepath.Dir(name)
		if _, err := os.Stat(filepath.Join(dir, "LICENSE.txt")); err != nil {
			t.Error(err)
		}
		code, err := os.ReadFile(filepath.Join(dir, filepath.Base(dir)+".go"))
		if err != nil || !strings.Contains(string(code), "//go:embed "+filepath.Base(name)+"\n") {
			t.Errorf("%s is not embedded: %v", name, err)
		}
	}
	for _, x := range []struct {
		data   []byte
		family string
		weight int
		italic bool
	}{
		{arimo.TTF, "Arimo", 400, false}, {arimo.Bold, "Arimo", 700, false},
		{arimo.Italic, "Arimo", 400, true}, {arimo.BoldItalic, "Arimo", 700, true},
		{tinos.BoldItalic, "Tinos", 700, true}, {cousine.Bold, "Cousine", 700, false},
		{goregular.Italic, "Go", 400, true}, {goregular.Bold, "Go", 600, false},
		{notosansjp.TTF, "Noto Sans JP Thin", 100, false},
	} {
		f, err := font.Parse(x.data)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(x.family, f.Family()) || f.Weight() != x.weight || f.Italic() != x.italic {
			t.Errorf("%s %d %v, want %+v", f.Family(), f.Weight(), f.Italic(), []any{x.family, x.weight, x.italic})
		}
	}
}
