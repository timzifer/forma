package conformance

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/shaping"
)

var verbose = flag.Int("show", 20, "how many differences to print")

// A shapeCase is a question about a text that both sides answer.
type shapeCase struct {
	name      string
	font      string
	index     int
	vars      map[string]float32
	text      string
	start     int
	end       int
	direction string
	script    string
	language  string
	features  []shaping.Feature
}

type shapeAnswer struct {
	Script    string
	Direction string
	Glyphs    [][7]int
}

func (c *shapeCase) question() question {
	q := question{"kind": "shape", "font": c.font, "index": c.index, "text": c.text, "flags": 3,
		"direction": c.direction, "script": c.script, "language": c.language}
	if c.end != 0 {
		q["start"], q["length"] = c.start, c.end-c.start
	}
	if len(c.vars) > 0 {
		q["vars"] = c.vars
	}
	if c.language == "" {
		q["language"] = "en"
	}
	var fs [][]any
	for _, f := range c.features {
		fs = append(fs, []any{f.Tag.String(), f.Start, f.End, f.Value})
	}
	q["features"] = fs
	return q
}

var directions = map[string]shaping.Direction{"ltr": shaping.LTR, "rtl": shaping.RTL, "ttb": shaping.TTB, "btt": shaping.BTT}

var fontCache = map[string]*font.Font{}

func (c *shapeCase) load(t testing.TB) *font.Font {
	key := fmt.Sprint(c.font, c.index, c.vars)
	if f, ok := fontCache[key]; ok {
		return f
	}
	data, err := os.ReadFile(c.font)
	if err != nil {
		t.Fatal(err)
	}
	var f *font.Font
	fs, err := font.ParseCollection(data)
	if err == nil && c.index < len(fs) {
		f = fs[c.index]
	}
	if f != nil && len(c.vars) > 0 {
		vs := []font.Variation{}
		for k, v := range c.vars {
			vs = append(vs, font.Variation{Tag: k, Value: v})
		}
		f = f.Instance(vs...)
	}
	fontCache[key] = f
	return f
}

func show(gs [][7]int) string {
	var b strings.Builder
	for i, g := range gs {
		if i > 40 {
			b.WriteString(" ...")
			break
		}
		fmt.Fprintf(&b, " %d=%d+%d,%d", g[0], g[1], g[2], g[3])
		if g[4] != 0 || g[5] != 0 {
			fmt.Fprintf(&b, "@%d,%d", g[4], g[5])
		}
		if g[6] != 0 {
			b.WriteString("!")
		}
	}
	return b.String()
}

// Where we differ on purpose or do not follow.
var suiteExceptions = map[string]string{
	"cmap4.tests:1":    "glyphs beyond the number of glyphs",
	"cmap4.tests:3":    "glyphs beyond the number of glyphs",
	"cmap4.tests:4":    "glyphs beyond the number of glyphs",
	"cmap4.tests:6":    "glyphs beyond the number of glyphs",
	"harfbust.tests:4": "a font that shapes itself with WebAssembly",
}

// Fonts for which random texts have no answer.
var randomExceptions = map[string]string{
	"Twentyfour.ttf":         "the same",
	"TestMORXTwentyfour.ttf": "a machine that never ends; where it is stopped is up to the limits",
}

type tally struct {
	glyphs, places, flags, all int
	by                         map[string]int
}

// compare shapes the texts here and there.
func compare(t *testing.T, cases []shapeCase, n *tally) {
	o := theOracle(t)
	var s shaping.Shaper
	if n.by == nil {
		n.by = map[string]int{}
	}
	for len(cases) > 0 {
		part := cases[:min(200, len(cases))]
		cases = cases[len(part):]
		qs := make([]question, len(part))
		for i := range part {
			qs[i] = part[i].question()
		}
		var want []shapeAnswer
		o.ask(t, qs, &want)
		for i := range part {
			c, w := &part[i], &want[i]
			f := c.load(t)
			if f == nil || w.Direction == "" {
				continue
			}
			in := shaping.Input{Font: f, Text: c.text, Start: c.start, End: c.end, Direction: directions[w.Direction],
				Script: shaping.MakeTag(w.Script), Language: c.language, Features: c.features}
			if in.Language == "" {
				in.Language = "en"
			}
			var got [][7]int
			for _, g := range s.Shape(nil, &in) {
				got = append(got, [7]int{int(g.GID), int(g.Cluster), int(g.XAdvance), int(g.YAdvance), int(g.XOffset), int(g.YOffset), int(g.Flags & 1)})
			}
			n.all++
			what := ""
			// The circle that HarfBuzz puts between vowels takes no space if
			// the font does not say what is a mark. Ours does.
			circle := int(f.Glyph(0x25CC))
			if len(got) != len(w.Glyphs) {
				what = "glyphs"
			}
			flags := false
			for k := 0; what != "glyphs" && k < len(got); k++ {
				a, b := got[k], w.Glyphs[k]
				if a[0] != b[0] || a[1] != b[1] {
					what = "glyphs"
				} else if [4]int(a[2:6]) != [4]int(b[2:6]) && !(a[0] == circle && f.Table("GDEF") == nil) {
					what = "places"
				}
				// HarfBuzz forgets flags where a font makes more glyphs: it
				// compares places in the output with places in the input.
				more := f.Table("morx") != nil || len(got) > utf8.RuneCountInString(c.text)
				flags = flags || a[6] != b[6] && (b[6] != 0 || !more)
			}
			switch {
			case what == "glyphs":
				n.glyphs++
			case what == "places":
				n.places++
			case flags:
				what = "flags"
				n.flags++
			default:
				continue
			}
			n.by[what+" "+w.Script]++
			if n.glyphs+n.places+n.flags <= *verbose {
				t.Logf("%s: %s %s, %s %s %v %q %U\n got%s\nwant%s", c.name, filepath.Base(c.font), what, w.Script, w.Direction, c.features, c.text, []rune(c.text), show(got), show(w.Glyphs))
			}
		}
	}
}

func (n *tally) report(t *testing.T) {
	t.Logf("%d texts: %d with other glyphs, %d with other places, %d with other flags", n.all, n.glyphs, n.places, n.flags)
	var ks []string
	for k := range n.by {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return n.by[ks[i]] > n.by[ks[j]] })
	for _, k := range ks[:min(len(ks), 20)] {
		t.Logf("%6d %s", n.by[k], k)
	}
	if n.glyphs+n.places+n.flags > 0 {
		t.Fail()
	}
}

func reference() string {
	return filepath.Join(moduleDir("github.com/go-text/typesetting-utils"), "harfbuzz", "harfbuzz_reference")
}

func parseUnicodes(s string) string {
	var b strings.Builder
	for _, u := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		u = strings.TrimPrefix(strings.TrimPrefix(strings.ToUpper(u), "U+"), "0X")
		n, err := strconv.ParseUint(u, 16, 32)
		if err != nil || !utf8.ValidRune(rune(n)) {
			return ""
		}
		b.WriteRune(rune(n))
	}
	return b.String()
}

func parseFeatures(s string) (out []shaping.Feature) {
	for _, f := range strings.Split(s, ",") {
		x := shaping.Feature{Value: 1}
		if strings.HasPrefix(f, "-") {
			x.Value = 0
		}
		f = strings.Trim(f, "+-\"' ")
		if k, v, ok := strings.Cut(f, "="); ok {
			n, _ := strconv.Atoi(v)
			x.Value, f = uint32(n), k
		}
		if k, v, ok := strings.Cut(f, "["); ok {
			f = k
			a, b, ok := strings.Cut(strings.TrimSuffix(v, "]"), ":")
			x.Start, _ = strconv.Atoi(a)
			x.End, _ = strconv.Atoi(b)
			if !ok {
				x.End = x.Start + 1
			} else if b == "" {
				x.End = 1 << 30
			}
			if x.End == 0 {
				continue
			}
		}
		x.Tag = shaping.MakeTag(f)
		out = append(out, x)
	}
	return out
}

// TestSuite shapes the texts of the tests of HarfBuzz.
func TestSuite(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(reference(), "*", "tests", "*.tests"))
	if len(files) == 0 {
		lack(t, "no tests of HarfBuzz")
	}
	var n tally
	for _, file := range files {
		r, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		var cases []shapeCase
		line := 0
	lines:
		for s := bufio.NewScanner(r); s.Scan(); {
			line++
			p := strings.Split(s.Text(), ";")
			if len(p) < 4 || p[0] == "" || strings.HasPrefix(p[0], "#") || strings.HasPrefix(p[0], "@") {
				continue
			}
			path, _, _ := strings.Cut(p[0], "@")
			c := shapeCase{name: fmt.Sprintf("%s:%d", filepath.Base(file), line), font: filepath.Join(filepath.Dir(file), path), text: parseUnicodes(p[2])}
			if _, err := os.Stat(c.font); err != nil || c.text == "" {
				continue
			}
			before, after := "", ""
			for _, o := range strings.Fields(p[1]) {
				k, v, _ := strings.Cut(o, "=")
				v = strings.Trim(v, "\"'")
				switch k {
				case "--features":
					c.features = append(c.features, parseFeatures(v)...)
				case "--direction":
					c.direction = map[byte]string{'l': "ltr", 'r': "rtl", 't': "ttb", 'b': "btt"}[v[0]]
				case "--script":
					c.script = v
				case "--language":
					c.language = v
				case "--face-index":
					c.index, _ = strconv.Atoi(v)
				case "--unicodes-before":
					before = parseUnicodes(v)
				case "--unicodes-after":
					after = parseUnicodes(v)
				case "--variations":
					c.vars = map[string]float32{}
					for _, x := range strings.Split(v, ",") {
						k, v, _ := strings.Cut(x, "=")
						f, _ := strconv.ParseFloat(v, 32)
						c.vars[k] = float32(f)
					}
				case "--named-instance", "--font-bold", "--font-slant", "--font-ptem":
					continue lines
				case "--shaper", "--shapers":
					if v != "ot" {
						continue lines
					}
				}
			}
			if before != "" || after != "" {
				c.start = len(before)
				c.end = c.start + len(c.text)
				c.text = before + c.text + after
			}
			if suiteExceptions[c.name] == "" {
				cases = append(cases, c)
			}
		}
		r.Close()
		compare(t, cases, &n)
	}
	n.report(t)
}
