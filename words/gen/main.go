// Command gen makes the dictionaries out of those of ICU.
//
//	go run ./gen -icu icu/source/data/brkitr/dictionaries -ucd ../conformance/testdata/unicode/18.0.0
//
// The files here are made from ICU 79.1, as in the source package of Debian,
// https://deb.debian.org/debian/pool/main/i/icu/icu_79.1.orig.tar.gz. The
// test TestWords in conformance finds no difference to ICU 78.3.
package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A script says which characters words are made of, begin and end with, as the
// break engines of ICU do.
type script struct {
	name, file, property string
	base                 rune
	begin, notEnd        [][2]rune
}

var scripts = []script{
	{"thai", "thaidict.txt", "Thai", 0x0E00, [][2]rune{{0x0E01, 0x0E2E}, {0x0E40, 0x0E44}}, [][2]rune{{0x0E31, 0x0E31}, {0x0E40, 0x0E44}}},
	{"lao", "laodict.txt", "Lao", 0x0E80, [][2]rune{{0x0E81, 0x0EAE}, {0x0EDC, 0x0EDD}, {0x0EC0, 0x0EC4}}, [][2]rune{{0x0EC0, 0x0EC4}}},
	{"khmer", "khmerdict.txt", "Khmer", 0x1780, [][2]rune{{0x1780, 0x17B3}}, [][2]rune{{0x17D2, 0x17D2}}},
	{"burmese", "burmesedict.txt", "Myanmar", 0x1000, [][2]rune{{0x1000, 0x102A}}, nil},
}

func main() {
	log.SetFlags(0)
	icu := flag.String("icu", "", "directory with the dictionaries of ICU")
	ucd := flag.String("ucd", "", "directory with LineBreak.txt, Scripts.txt and UnicodeData.txt")
	flag.Parse()
	line, scr := properties(filepath.Join(*ucd, "LineBreak.txt")), properties(filepath.Join(*ucd, "Scripts.txt"))
	marks := map[rune]bool{}
	for l := range strings.Lines(read(filepath.Join(*ucd, "UnicodeData.txt"))) {
		f := strings.Split(l, ";")
		if r, err := strconv.ParseInt(f[0], 16, 32); err == nil && f[2][0] == 'M' {
			marks[rune(r)] = true
		}
	}
	for _, s := range scripts {
		// What of the script is of the class SA within 256 characters.
		in := func(r rune) bool { return line[r] == "SA" && scr[r] == s.property }
		var words []string
		skipped := 0
		for l := range strings.Lines(read(filepath.Join(*icu, s.file))) {
			w, _, _ := strings.Cut(strings.TrimPrefix(l, "\ufeff"), "#")
			if w = strings.TrimSpace(w); w == "" {
				continue
			}
			b := make([]byte, 0, 40)
			for _, r := range w {
				if !in(r) || r < s.base || r > s.base+255 {
					b = nil
					break
				}
				b = append(b, byte(r-s.base))
			}
			if b == nil {
				skipped++ // with a joiner, which ends the text a dictionary is asked for
				continue
			}
			words = append(words, string(b))
		}
		slices.Sort(words)
		words = slices.Compact(words)

		out := []byte("fwd1")
		out = binary.LittleEndian.AppendUint32(out, uint32(s.base))
		within := func(list [][2]rune, r rune) bool {
			return slices.ContainsFunc(list, func(x [2]rune) bool { return x[0] <= r && r <= x[1] })
		}
		for _, set := range []func(rune) bool{
			in,
			func(r rune) bool { return within(s.begin, r) },
			func(r rune) bool { return in(r) && !within(s.notEnd, r) },
			func(r rune) bool { return in(r) && marks[r] },
		} {
			var b [32]byte
			for i := range 256 {
				if set(s.base + rune(i)) {
					b[i/8] |= 1 << (i % 8)
				}
			}
			out = append(out, b[:]...)
		}
		arcs := automaton(words)
		for _, a := range arcs {
			out = binary.LittleEndian.AppendUint32(out, a)
		}
		if err := os.WriteFile(filepath.Join(s.name, "words.bin"), out, 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%s: %d words, %d left out, %d arcs, %d bytes\n", s.name, len(words), skipped, len(arcs), len(out))
	}
}

type node struct {
	final bool
	arcs  []arc
}

type arc struct {
	c  byte
	to int
}

// automaton returns the smallest automaton for sorted words, as segment.Dictionary
// reads it.
func automaton(words []string) []uint32 {
	var nodes []node
	known := map[string]int{}
	var build func(words []string, depth int) int
	build = func(words []string, depth int) int {
		var n node
		if len(words[0]) == depth {
			n.final = true
			words = words[1:]
		}
		for len(words) > 0 {
			c := words[0][depth]
			end := slices.IndexFunc(words, func(w string) bool { return w[depth] != c })
			if end < 0 {
				end = len(words)
			}
			n.arcs = append(n.arcs, arc{c, build(words[:end], depth+1)})
			words = words[end:]
		}
		key := fmt.Sprint(n)
		if k, ok := known[key]; ok {
			return k
		}
		nodes = append(nodes, n)
		known[key] = len(nodes) - 1
		return len(nodes) - 1
	}
	root := build(words, 0)
	// The arcs of the root come first; 0 is a node without arcs.
	at := make([]int, len(nodes))
	size := len(nodes[root].arcs)
	for i, n := range nodes {
		if i != root && len(n.arcs) > 0 {
			at[i] = size
			size += len(n.arcs)
		}
	}
	if size >= 1<<22 {
		log.Fatal("too many arcs")
	}
	out := make([]uint32, size)
	for i, n := range nodes {
		for k, a := range n.arcs {
			v := uint32(a.c) | uint32(at[a.to])<<10
			if nodes[a.to].final {
				v |= 1 << 8
			}
			if k == len(n.arcs)-1 {
				v |= 1 << 9
			}
			out[at[i]+k] = v
		}
	}
	return out
}

func read(name string) string {
	b, err := os.ReadFile(name)
	if err != nil {
		log.Fatal(err)
	}
	return string(b)
}

func properties(name string) map[rune]string {
	out := map[rune]string{}
	in := bufio.NewScanner(bytes.NewReader([]byte(read(name))))
	for in.Scan() {
		l, _, _ := strings.Cut(in.Text(), "#")
		chars, value, ok := strings.Cut(l, ";")
		if !ok {
			continue
		}
		a, b, more := strings.Cut(strings.TrimSpace(chars), "..")
		lo, err := strconv.ParseInt(a, 16, 32)
		if err != nil {
			log.Fatal(l)
		}
		hi := lo
		if more {
			if hi, err = strconv.ParseInt(b, 16, 32); err != nil {
				log.Fatal(l)
			}
		}
		for r := lo; r <= hi; r++ {
			out[rune(r)] = strings.TrimSpace(value)
		}
	}
	return out
}
