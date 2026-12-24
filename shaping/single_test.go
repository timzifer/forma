package shaping

import (
	"testing"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/testfonts"
	"github.com/timzifer/forma/internal/ucd"
)

func TestSubstitute(t *testing.T) {
	gsub := []byte{
		0, 1, 0, 0, 0, 10, 0, 30, 0, 44,
		0, 1, 'k', 'a', 'n', 'a', 0, 8, // scripts, at 10: no default one
		0, 4, 0, 0, // script, at 18
		0, 0, 0xff, 0xff, 0, 1, 0, 0, // language, at 22
		0, 1, 'v', 'e', 'r', 't', 0, 8, // features, at 30
		0, 0, 0, 1, 0, 0, // feature, at 38
		0, 1, 0, 4, // lookups, at 44
		0, 1, 0, 0, 0, 1, 0, 8, // lookup, at 48
		0, 1, 0, 6, 0, 2, // glyph + 2, at 56
		0, 1, 0, 1, 0, 5, // of glyph 5, at 62
	}
	f, err := font.Parse(testfonts.WithTables(testfonts.Sans, map[string][]byte{"GSUB": gsub}))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		g    font.GID
		name string
		want font.GID
	}{{5, "vert", 7}, {6, "vert", 6}, {5, "liga", 5}, {5, "", 5}} {
		if got := Substitute(f, c.g, c.name); got != c.want {
			t.Errorf("%s of %d is %d, want %d", c.name, c.g, got, c.want)
		}
	}
}

// TestScripts compares the short way for ASCII with the table.
func TestScripts(t *testing.T) {
	for r := range rune(0x3100) {
		want := Tag(0)
		if s := ucd.Lookup(r).Script; s != ucd.Common && s != ucd.Inherited && s != ucd.Unknown {
			want = MakeTag(s.Tag())
		}
		if got := ScriptOf("1 " + string(r)); got != want {
			t.Errorf("%U: %v, not %v", r, got, want)
		}
	}
	if MakeTag("ab") != MakeTag("ab  ") || MakeTag("") != MakeTag("    ") || MakeTag("abcde") != MakeTag("abcd") {
		t.Error("tags are not filled up to four letters")
	}
}
