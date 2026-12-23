package conformance

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// What the library is compared with. Results hold for these versions; others
// are reported, and not accepted in a strict run.
const (
	unicodeVersion  = "18.0.0"
	harfbuzzVersion = "15.0.0"        // in uharfbuzz 0.57.0
	browserVersion  = "153.0.8010.12" // Chromium of Playwright 1.63.0, see oracle/package-lock.json
)

// strict is set by make offline: whatever is missing or of another version is
// a failure, and nothing is fetched.
var strict = os.Getenv("FORMA_STRICT") != ""

// lack skips a test for want of what it compares with, or fails it if strict.
func lack(t testing.TB, args ...any) {
	t.Helper()
	if strict {
		t.Fatal(append([]any{"strict run:"}, args...)...)
	}
	t.Skip(args...)
}

// version reports the version of a reference.
func version(t testing.TB, what, got, want string) {
	t.Helper()
	if got == want {
		t.Logf("%s %s", what, got)
	} else if strict {
		t.Fatalf("strict run: %s %s, want %s", what, got, want)
	} else {
		t.Logf("%s %s, but the results are known for %s", what, got, want)
	}
}

// unicodeFiles are the test files of the Unicode Character Database.
var unicodeFiles = []string{
	"auxiliary/GraphemeBreakTest.txt", "auxiliary/WordBreakTest.txt", "auxiliary/LineBreakTest.txt",
	"BidiTest.txt", "BidiCharacterTest.txt",
}

var headVersion = regexp.MustCompile(`(?m)\A# \S+-(\d+\.\d+\.\d+)\.txt`)

// checkUnicode reports an error unless a file is of the version wanted.
func checkUnicode(data string) error {
	m := headVersion.FindStringSubmatch(data)
	if m == nil {
		return fmt.Errorf("does not say of which version of Unicode it is")
	}
	if m[1] != unicodeVersion {
		return fmt.Errorf("is of Unicode %s, want %s", m[1], unicodeVersion)
	}
	return nil
}

// unicodeFile returns a test file of the Unicode Character Database, from
// testdata/unicode/<version> if it was fetched before.
func unicodeFile(t testing.TB, name string) string {
	t.Helper()
	file := filepath.Join("testdata", "unicode", unicodeVersion, path.Base(name))
	b, err := os.ReadFile(file)
	if err == nil {
		if err := checkUnicode(string(b)); err != nil {
			t.Fatal(file, err)
		}
		return string(b)
	}
	if strict {
		lack(t, "no test data of Unicode", unicodeVersion+":", err)
	}
	resp, err := http.Get("https://www.unicode.org/Public/" + unicodeVersion + "/ucd/" + name)
	if err != nil {
		lack(t, "no test data of Unicode", unicodeVersion+":", err)
	}
	defer resp.Body.Close()
	b, err = io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		lack(t, "no test data of Unicode", unicodeVersion+":", name, resp.Status, err)
	}
	if err := checkUnicode(string(b)); err != nil {
		t.Fatal(name, err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// chromium runs a script of oracle with node. The script prints the version of
// the browser.
func chromium(t testing.TB, script string, args ...string) {
	t.Helper()
	cmd := exec.Command("node", append([]string{filepath.Join("oracle", script)}, args...)...)
	var msg strings.Builder
	cmd.Stderr = &msg
	out, err := cmd.Output()
	if err != nil {
		lack(t, "no browser:", err, msg.String())
	}
	version(t, "Chromium", strings.TrimSpace(string(out)), browserVersion)
}

// TestFixtures says what there is to compare with. Without strict it fetches
// the files of Unicode.
func TestFixtures(t *testing.T) {
	t.Run("unicode", func(t *testing.T) {
		for _, name := range unicodeFiles {
			unicodeFile(t, name)
		}
	})
	t.Run("harfbuzz", func(t *testing.T) { theOracle(t) })
	t.Run("chromium", func(t *testing.T) { chromium(t, "version.js") })
	t.Run("fonts", func(t *testing.T) {
		if dirs := fontDirs(); len(dirs) < 3 {
			lack(t, "fonts only in", dirs)
		}
		for _, n := range notoFonts {
			if _, err := os.Stat(notoDir + n + "-Regular.ttf"); err != nil {
				lack(t, err)
			}
		}
		t.Log(len(allFonts(t)), "fonts")
	})
}

func TestUnicodeVersion(t *testing.T) {
	if err := checkUnicode("# LineBreakTest-18.0.0.txt\n# Date: 2026\n"); err != nil {
		t.Error(err)
	}
	for _, s := range []string{"# LineBreakTest-17.0.0.txt\n", "", "\n# LineBreakTest-18.0.0.txt\n"} {
		if checkUnicode(s) == nil {
			t.Errorf("%q passes for %s", s, unicodeVersion)
		}
	}
}
