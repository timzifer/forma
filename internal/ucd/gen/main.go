// Command gen writes the tables of package ucd from the Unicode Character
// Database. Run it with go generate in internal/ucd; it keeps the files it
// fetches in the directory given by -cache.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/format"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const version = "18.0.0"

const maxRune = 0x10FFFF

var cache = flag.String("cache", filepath.Join(os.TempDir(), "forma-ucd"), "directory of the downloaded files, by version")

func fetch(name string) string {
	file := filepath.Join(*cache, version, path.Base(name))
	if b, err := os.ReadFile(file); err == nil {
		return string(b)
	}
	resp, err := http.Get("https://www.unicode.org/Public/" + version + "/ucd/" + name)
	check(err)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Fatalf("%s: %s", name, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	check(err)
	check(os.MkdirAll(filepath.Dir(file), 0o755))
	check(os.WriteFile(file, b, 0o644))
	return string(b)
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// each calls f with the fields of every line of a file. The first field is the
// range of characters.
func each(name string, f func(lo, hi rune, fields []string)) {
	for line := range strings.Lines(fetch(name)) {
		if !strings.HasPrefix(line, "# @missing") {
			line, _, _ = strings.Cut(line, "#")
		} else {
			continue
		}
		if strings.TrimSpace(line) == "" || line[0] == '@' {
			continue
		}
		fields := strings.Split(line, ";")
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		a, b, ok := strings.Cut(fields[0], "..")
		if !ok {
			b = a
		}
		f(hex(a), hex(b), fields[1:])
	}
}

func hex(s string) rune {
	n, err := strconv.ParseUint(s, 16, 32)
	check(err)
	return rune(n)
}

// property reads a file with one value for each character.
func property(name, def string) []string {
	out := slices.Repeat([]string{def}, maxRune+1)
	each(name, func(lo, hi rune, f []string) {
		for r := lo; r <= hi; r++ {
			out[r] = f[0]
		}
	})
	return out
}

// set reads the characters that have a binary property.
func set(name string, want ...string) []bool {
	out := make([]bool, maxRune+1)
	each(name, func(lo, hi rune, f []string) {
		if slices.Equal(f, want) {
			for r := lo; r <= hi; r++ {
				out[r] = true
			}
		}
	})
	return out
}

type enum struct {
	typ    string
	names  []string
	values map[string]int
}

// newEnum numbers the values that occur, with first in front.
func newEnum(typ string, first []string, all []string) *enum {
	e := &enum{typ: typ, values: map[string]int{}}
	add := func(s string) {
		if _, ok := e.values[s]; !ok {
			e.values[s] = len(e.names)
			e.names = append(e.names, s)
		}
	}
	for _, s := range first {
		add(s)
	}
	seen := map[string]bool{}
	for _, s := range all {
		seen[s] = true
	}
	rest := []string{}
	for s := range seen {
		rest = append(rest, s)
	}
	sort.Strings(rest)
	for _, s := range rest {
		add(s)
	}
	if len(e.names) > 256 {
		log.Fatal(typ, ": too many values")
	}
	return e
}

func (e *enum) write(w io.Writer, prefix string) {
	fmt.Fprintf(w, "const (\n")
	for i, n := range e.names {
		fmt.Fprintf(w, "%s%s %s = %d\n", prefix, strings.ReplaceAll(n, "_", ""), e.typ, i)
	}
	fmt.Fprintf(w, ")\n\n")
}

type record struct {
	gc, ccc, script, bidi, gcb, wb, lb, join, flags int
}

func main() {
	flag.Parse()

	gc := slices.Repeat([]string{"Cn"}, maxRune+1)
	ccc := make([]int, maxRune+1)
	decomp := map[rune][2]rune{}
	first := rune(0)
	for line := range strings.Lines(fetch("UnicodeData.txt")) {
		f := strings.Split(line, ";")
		r := hex(f[0])
		lo := r
		if strings.HasSuffix(f[1], "First>") {
			first = r
			continue
		}
		if strings.HasSuffix(f[1], "Last>") {
			lo = first
		}
		c, _ := strconv.Atoi(f[3])
		for x := lo; x <= r; x++ {
			gc[x], ccc[x] = f[2], c
		}
		if f[5] != "" && f[5][0] != '<' {
			var d [2]rune
			for i, h := range strings.Fields(f[5]) {
				d[i] = hex(h)
			}
			decomp[r] = d
		}
	}

	script := property("Scripts.txt", "Unknown")
	bidi := slices.Repeat([]string{"L"}, maxRune+1)
	// The defaults for characters that are not assigned are in comments.
	long := map[string]string{"Left_To_Right": "L", "Right_To_Left": "R", "Arabic_Letter": "AL", "European_Terminator": "ET", "Boundary_Neutral": "BN"}
	for line := range strings.Lines(fetch("extracted/DerivedBidiClass.txt")) {
		if s, ok := strings.CutPrefix(line, "# @missing:"); ok {
			rng, val, _ := strings.Cut(s, ";")
			a, b, _ := strings.Cut(strings.TrimSpace(rng), "..")
			v := long[strings.TrimSpace(val)]
			if v == "" {
				log.Fatal("bidi default ", val)
			}
			for r := hex(a); r <= hex(b); r++ {
				bidi[r] = v
			}
		}
	}
	each("extracted/DerivedBidiClass.txt", func(lo, hi rune, f []string) {
		for r := lo; r <= hi; r++ {
			bidi[r] = f[0]
		}
	})
	gcb := property("auxiliary/GraphemeBreakProperty.txt", "Other")
	wb := property("auxiliary/WordBreakProperty.txt", "Other")
	lb := slices.Repeat([]string{"XX"}, maxRune+1)
	each("LineBreak.txt", func(lo, hi rune, f []string) {
		for r := lo; r <= hi; r++ {
			lb[r] = f[0]
		}
	})
	ea := property("EastAsianWidth.txt", "N")
	join := slices.Repeat([]string{"U"}, maxRune+1)
	for r := range join {
		if gc[r] == "Mn" || gc[r] == "Me" || gc[r] == "Cf" {
			join[r] = "T"
		}
	}
	each("ArabicShaping.txt", func(lo, hi rune, f []string) {
		v := f[1]
		// Two groups of Syriac have forms of their own.
		switch f[2] {
		case "ALAPH":
			v = "ALAPH"
		case "DALATH RISH":
			v = "DALATHRISH"
		}
		join[lo] = v
	})
	pict := set("emoji/emoji-data.txt", "Extended_Pictographic")
	emoji := set("emoji/emoji-data.txt", "Emoji_Presentation")
	ignorable := set("DerivedCoreProperties.txt", "Default_Ignorable_Code_Point")
	vs := set("PropList.txt", "Variation_Selector")
	linker := set("DerivedCoreProperties.txt", "InCB", "Linker")
	consonant := set("DerivedCoreProperties.txt", "InCB", "Consonant")
	incbExtend := set("DerivedCoreProperties.txt", "InCB", "Extend")
	vo := property("VerticalOrientation.txt", "R")

	excluded := set("DerivedNormalizationProps.txt", "Full_Composition_Exclusion")
	type pair struct{ a, b, c rune }
	var comp []pair
	second := map[rune]bool{}
	for c, d := range decomp {
		if d[1] != 0 && !excluded[c] {
			comp = append(comp, pair{d[0], d[1], c})
			second[d[1]] = true
		}
	}
	slices.SortFunc(comp, func(x, y pair) int {
		if x.a != y.a {
			return int(x.a - y.a)
		}
		return int(x.b - y.b)
	})

	// LB1, and the classes that the rules split up.
	for r := range lb {
		switch v := lb[r]; {
		case v == "AI" || v == "SG" || v == "XX":
			lb[r] = "AL"
		case v == "SA" && (gc[r] == "Mn" || gc[r] == "Mc"):
			lb[r] = "CM"
		case v == "SA":
			lb[r] = "AL"
		case v == "CJ":
			lb[r] = "NS"
		case v == "QU" && gc[r] == "Pi":
			lb[r] = "QUPi"
		case v == "QU" && gc[r] == "Pf":
			lb[r] = "QUPf"
		}
	}

	flags := []struct {
		name, doc string
		has       func(r int) bool
	}{
		{"EastAsian", "East_Asian_Width is Fullwidth, Wide or Halfwidth", func(r int) bool { return ea[r] == "F" || ea[r] == "W" || ea[r] == "H" }},
		{"Wide", "East_Asian_Width is Fullwidth or Wide", func(r int) bool { return ea[r] == "F" || ea[r] == "W" }},
		{"Pictographic", "Extended_Pictographic", func(r int) bool { return pict[r] }},
		{"EmojiPresentation", "Emoji_Presentation", func(r int) bool { return emoji[r] }},
		{"Ignorable", "Default_Ignorable_Code_Point", func(r int) bool { return ignorable[r] }},
		{"VariationSelector", "Variation_Selector", func(r int) bool { return vs[r] }},
		{"Linker", "Indic_Conjunct_Break is Linker", func(r int) bool { return linker[r] }},
		{"Consonant", "Indic_Conjunct_Break is Consonant", func(r int) bool { return consonant[r] }},
		{"ConjunctExtend", "Indic_Conjunct_Break is Extend", func(r int) bool { return incbExtend[r] }},
		{"Upright", "Vertical_Orientation is U or Tu", func(r int) bool { return vo[r] == "U" || vo[r] == "Tu" }},
		{"Turns", "Vertical_Orientation is Tr", func(r int) bool { return vo[r] == "Tr" }},
		{"Decomposes", "has a canonical decomposition", func(r int) bool { _, ok := decomp[rune(r)]; return ok || r >= 0xAC00 && r <= 0xD7A3 }},
		{"ComposesBack", "is the second character of a composition", func(r int) bool { return second[rune(r)] || r >= 0x1161 && r <= 0x1175 || r >= 0x11A8 && r <= 0x11C2 }},
	}

	// Scripts keep their ISO 15924 tags.
	tags := map[string]string{}
	for line := range strings.Lines(fetch("PropertyValueAliases.txt")) {
		f := strings.Split(line, ";")
		if strings.TrimSpace(f[0]) == "sc" {
			tags[strings.TrimSpace(f[2])] = strings.TrimSpace(f[1])
		}
	}

	eGC := newEnum("Category", nil, gc)
	eScript := newEnum("Script", []string{"Unknown", "Common", "Inherited"}, script)
	eBidi := newEnum("Bidi", []string{"L", "R", "AL", "EN", "ES", "ET", "AN", "CS", "NSM", "BN", "B", "S", "WS", "ON"}, bidi)
	eGCB := newEnum("Grapheme", []string{"Other"}, gcb)
	eWB := newEnum("Word", []string{"Other"}, wb)
	eLB := newEnum("Line", []string{"AL", "SP", "NU"}, lb)
	eJoin := newEnum("Joining", []string{"U", "L", "R", "D", "ALAPH", "DALATHRISH", "T", "C"}, join)

	records := map[record]int{}
	var list []record
	index := make([]int, maxRune+1)
	for r := range index {
		rec := record{eGC.values[gc[r]], ccc[r], eScript.values[script[r]], eBidi.values[bidi[r]], eGCB.values[gcb[r]], eWB.values[wb[r]], eLB.values[lb[r]], eJoin.values[join[r]], 0}
		for i, f := range flags {
			if f.has(r) {
				rec.flags |= 1 << i
			}
		}
		n, ok := records[rec]
		if !ok {
			n = len(list)
			records[rec] = n
			list = append(list, rec)
		}
		index[r] = n
	}

	var w bytes.Buffer
	fmt.Fprintf(&w, "// Code generated by gen; DO NOT EDIT.\n\npackage ucd\n\n// Version is the version of Unicode of the tables.\nconst Version = %q\n\n", version)
	eGC.write(&w, "")
	eScript.write(&w, "")
	eBidi.write(&w, "Bidi")
	eGCB.write(&w, "GB")
	eWB.write(&w, "WB")
	eLB.write(&w, "LB")
	eJoin.write(&w, "Join")
	fmt.Fprintf(&w, "// Flags of a character.\nconst (\n")
	for i, f := range flags {
		fmt.Fprintf(&w, "%s Flags = 1 << %d // %s\n", f.name, i, f.doc)
	}
	fmt.Fprintf(&w, ")\n\nvar scriptTags = [...]string{\n")
	for _, n := range eScript.names {
		fmt.Fprintf(&w, "%q,", tags[n])
	}
	fmt.Fprintf(&w, "\n}\n\n")

	fmt.Fprintf(&w, "var records = [%d]Props{\n", len(list))
	for _, r := range list {
		fmt.Fprintf(&w, "{%d,%d,%d,%d,%d,%d,%d,%d,%d},\n", r.gc, r.ccc, r.script, r.bidi, r.gcb, r.wb, r.lb, r.join, r.flags)
	}
	fmt.Fprintf(&w, "}\n\n")
	trie(&w, "props", index)

	// Decompositions.
	var from []rune
	for r := range decomp {
		from = append(from, r)
	}
	slices.Sort(from)
	fmt.Fprintf(&w, "var decompositions = [...][3]rune{\n")
	for _, r := range from {
		fmt.Fprintf(&w, "{0x%X,0x%X,0x%X},\n", r, decomp[r][0], decomp[r][1])
	}
	fmt.Fprintf(&w, "}\n\nvar compositions = [...][3]rune{\n")
	for _, p := range comp {
		fmt.Fprintf(&w, "{0x%X,0x%X,0x%X},\n", p.a, p.b, p.c)
	}
	fmt.Fprintf(&w, "}\n\n")

	fmt.Fprintf(&w, "var mirrors = [...][2]rune{\n")
	each("BidiMirroring.txt", func(lo, _ rune, f []string) { fmt.Fprintf(&w, "{0x%X,0x%s},\n", lo, f[0]) })
	fmt.Fprintf(&w, "}\n\n// brackets holds the other bracket of a pair, negative if this one closes.\nvar brackets = [...][2]rune{\n")
	each("BidiBrackets.txt", func(lo, _ rune, f []string) {
		sign := ""
		if f[1] == "c" {
			sign = "-"
		}
		if f[1] != "n" {
			fmt.Fprintf(&w, "{0x%X,%s0x%s},\n", lo, sign, f[0])
		}
	})
	fmt.Fprintf(&w, "}\n\n")

	// Script extensions: ranges of characters and the scripts that use them.
	short := map[string]int{}
	for i, n := range eScript.names {
		short[tags[n]] = i
	}
	type ext struct {
		lo, hi rune
		list   string
	}
	var exts []ext
	each("ScriptExtensions.txt", func(lo, hi rune, f []string) {
		b := []byte{}
		for _, s := range strings.Fields(f[0]) {
			b = append(b, byte(short[s]))
		}
		exts = append(exts, ext{lo, hi, string(b)})
	})
	slices.SortFunc(exts, func(a, b ext) int { return int(a.lo - b.lo) })
	fmt.Fprintf(&w, "var extensions = [...]extension{\n")
	for _, e := range exts {
		fmt.Fprintf(&w, "{0x%X,0x%X,%q},\n", e.lo, e.hi, e.list)
	}
	fmt.Fprintf(&w, "}\n")

	src, err := format.Source(w.Bytes())
	check(err)
	check(os.WriteFile("tables.go", src, 0o644))
	log.Printf("%d records, %d bytes", len(list), len(src))
}

// trie writes index in blocks of 128, each block once.
func trie(w io.Writer, name string, index []int) {
	const size = 128
	seen := map[string]int{}
	var first []int
	var blocks []int
	for i := 0; i < len(index); i += size {
		b := index[i : i+size]
		k := fmt.Sprint(b)
		n, ok := seen[k]
		if !ok {
			n = len(blocks) / size
			seen[k] = n
			blocks = append(blocks, b...)
		}
		first = append(first, n)
	}
	numbers(w, name+"Index", "uint16", first)
	numbers(w, name+"Blocks", "uint16", blocks)
}

func numbers(w io.Writer, name, typ string, v []int) {
	fmt.Fprintf(w, "var %s = [%d]%s{", name, len(v), typ)
	for i, n := range v {
		if i%32 == 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintf(w, "%d,", n)
	}
	fmt.Fprintf(w, "\n}\n\n")
}
