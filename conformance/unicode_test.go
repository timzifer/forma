package conformance

import (
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/timzifer/forma/segment"
)

const unicodeVersion = "17.0.0"

// unicodeFile returns a test file of the Unicode Character Database, from
// testdata/unicode if it was fetched before.
func unicodeFile(t testing.TB, name string) string {
	file := filepath.Join("testdata", "unicode", path.Base(name))
	if b, err := os.ReadFile(file); err == nil {
		return string(b)
	}
	resp, err := http.Get("https://www.unicode.org/Public/" + unicodeVersion + "/ucd/" + name)
	if err != nil {
		t.Skip(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Skip(name, resp.Status, err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSegmentation(t *testing.T) {
	for _, c := range []struct {
		file string
		kind segment.Break
	}{
		{"auxiliary/GraphemeBreakTest.txt", segment.Grapheme},
		{"auxiliary/WordBreakTest.txt", segment.Word},
		{"auxiliary/LineBreakTest.txt", segment.Line},
	} {
		t.Run(path.Base(c.file), func(t *testing.T) {
			var g segment.Segmenter
			var got []segment.Break
			n, bad := 0, 0
			for line := range strings.Lines(unicodeFile(t, c.file)) {
				data, comment, _ := strings.Cut(line, "#")
				var s strings.Builder
				want := map[int]bool{}
				for _, f := range strings.Fields(data) {
					switch f {
					case "÷":
						want[s.Len()] = true
					case "×":
					default:
						r, err := strconv.ParseUint(f, 16, 32)
						if err != nil {
							t.Fatal(err)
						}
						s.WriteRune(rune(r))
					}
				}
				if s.Len() == 0 {
					continue
				}
				n++
				got = g.Breaks(got, s.String())
				for i, b := range got {
					if (b&c.kind != 0) != want[i] {
						if bad++; bad < 10 {
							t.Errorf("%+q at %d: want %v\n%s", s.String(), i, want[i], comment)
						}
						break
					}
				}
			}
			t.Logf("%d cases, %d wrong", n, bad)
			if n < 500 {
				t.Error("too few cases")
			}
		})
	}
}
