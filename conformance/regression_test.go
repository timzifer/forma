package conformance

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestVerticalOrigin is issue 1: the glyphs of adwaita.ttf are drawn in
// colours, and the box they are centred by is that of what is drawn.
func TestVerticalOrigin(t *testing.T) {
	file := filepath.Join(filepath.Dir(reference()), "fonts", "adwaita.ttf")
	var n tally
	compare(t, []shapeCase{{name: "issue 1", font: file, text: "AAA", script: "Latn", language: "en", direction: "ttb"}}, &n)
	n.report(t)
}

// TestRandomCases is issue 2: the texts for a font must not depend on where it
// is.
func TestRandomCases(t *testing.T) {
	file := filepath.Join(filepath.Dir(reference()), "fonts", "adwaita.ttf")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	in := func(dir string) (cases []shapeCase) {
		p := filepath.Join(t.TempDir(), dir, filepath.Base(file))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		cases = randomCases(t, p)
		for i := range cases {
			cases[i].font = ""
		}
		return cases
	}
	a, b := in("a"), in("a/longer/way")
	if len(a) == 0 || !reflect.DeepEqual(a, b) {
		t.Error("the cases depend on the path of the font")
	}
	defer func(s uint64) { *seed = s }(*seed)
	*seed++
	if reflect.DeepEqual(a, in("a")) {
		t.Error("another seed gives the same texts")
	}
}
