package conformance

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/timzifer/forma/font"
)

// An oracle is a HarfBuzz in another process. It takes a list of questions and
// answers them all.
type oracle struct {
	in  io.Writer
	out *bufio.Reader
	mu  sync.Mutex
}

const oracleImage = "forma-oracle:0.57.0"

// startOracle runs oracle.py with the Python of the machine if that has
// uharfbuzz, and else in the container made by make oracle.
var startOracle = sync.OnceValue(func() *oracle {
	var cmd *exec.Cmd
	if exec.Command("python3", "-c", "import uharfbuzz").Run() == nil {
		cmd = exec.Command("python3", "-u", "oracle/oracle.py")
	} else if exec.Command("docker", "image", "inspect", oracleImage).Run() == nil {
		args := []string{"run", "--rm", "-i", "--network=none"}
		for _, dir := range fontDirs() {
			args = append(args, "-v", dir+":"+dir+":ro")
		}
		cmd = exec.Command("docker", append(args, oracleImage)...)
	} else {
		return nil
	}
	cmd.Stderr = os.Stderr
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if cmd.Start() != nil {
		return nil
	}
	return &oracle{in: in, out: bufio.NewReaderSize(out, 1<<20)}
})

func theOracle(t testing.TB) *oracle {
	o := startOracle()
	if o == nil {
		if os.Getenv("FORMA_ORACLE") != "" {
			t.Fatal("no uharfbuzz and no image", oracleImage)
		}
		t.Skip("no oracle: pip install uharfbuzz, or make oracle")
	}
	return o
}

type question map[string]any

// ask sends the questions and reads the answers into out, a pointer to a slice.
func (o *oracle) ask(t testing.TB, q []question, out any) {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	b, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.in.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
	line, err := o.out.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(line, out); err != nil {
		t.Fatalf("%v: %.300s", err, line)
	}
}

// moduleDir returns where the go command keeps a module that this one needs.
func moduleDir(path string) string {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", path).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

var fontDirs = sync.OnceValue(func() []string {
	var dirs []string
	for _, d := range []string{
		filepath.Join(moduleDir("github.com/go-text/typesetting-utils"), "harfbuzz"),
		filepath.Join(moduleDir("github.com/go-text/typesetting-utils"), "opentype"),
		"/usr/share/fonts",
	} {
		if _, err := os.Stat(d); err == nil {
			dirs = append(dirs, d)
		}
	}
	return dirs
})

// allFonts returns the font files of the machine and of the test suites.
func allFonts(t testing.TB) []string {
	var out []string
	for _, dir := range fontDirs() {
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				switch strings.ToLower(filepath.Ext(path)) {
				case ".ttf", ".otf", ".ttc", ".otc":
					out = append(out, path)
				}
			}
			return nil
		})
	}
	if len(out) == 0 {
		t.Skip("no fonts")
	}
	return out
}

func load(t testing.TB, path string) *font.Font {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := font.Parse(data)
	if err != nil {
		t.Skip(path, err)
	}
	return f
}
