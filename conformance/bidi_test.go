package conformance

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/timzifer/forma/bidi"
)

// checkLevels compares levels, where x is a character that rule X9 removes.
func checkLevels(p *bidi.Paragraph, runes []rune, dir bidi.Direction, want, order []string) (got []string, ok bool) {
	s := string(runes)
	levels := p.Resolve(nil, s, dir)
	ok = true
	at := 0
	var kept []bidi.Run
	for i, r := range runes {
		got = append(got, strconv.Itoa(int(levels[at])))
		if want[i] != "x" {
			ok = ok && got[i] == want[i]
			kept = append(kept, bidi.Run{Start: i, Level: levels[at]})
		}
		at += len(string(r))
	}
	bidi.Reorder(kept, func(r bidi.Run) bidi.Level { return r.Level })
	if ok && order != nil {
		var o []string
		for _, r := range kept {
			o = append(o, strconv.Itoa(r.Start))
		}
		ok = slices.Equal(o, order)
		got = append(got, "order")
		got = append(got, o...)
	}
	return got, ok
}

func TestBidiCharacters(t *testing.T) {
	var p bidi.Paragraph
	n, bad := 0, 0
	for line := range strings.Lines(unicodeFile(t, "BidiCharacterTest.txt")) {
		if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, ";")
		var runes []rune
		for _, h := range strings.Fields(f[0]) {
			r, _ := strconv.ParseUint(h, 16, 32)
			runes = append(runes, rune(r))
		}
		dir := map[string]bidi.Direction{"0": bidi.LTR, "1": bidi.RTL, "2": bidi.Auto}[f[1]]
		got, ok := checkLevels(&p, runes, dir, strings.Fields(f[3]), strings.Fields(f[4]))
		if base := strconv.Itoa(int(p.Base())); !ok || base != f[2] {
			if bad++; bad < 10 {
				t.Errorf("%s: got %s %v", line, base, got)
			}
		}
		n++
	}
	t.Logf("%d cases, %d wrong", n, bad)
	if n < 90000 {
		t.Error("too few cases")
	}
}

func TestBidiClasses(t *testing.T) {
	sample := map[string]rune{
		"L": 'a', "R": 0x5D0, "AL": 0x627, "EN": '1', "ES": '+', "ET": '$', "AN": 0x661, "CS": ',', "NSM": 0x300, "BN": 0xAD,
		"B": 0x2029, "S": '\t', "WS": ' ', "ON": '!', "LRE": 0x202A, "RLE": 0x202B, "PDF": 0x202C, "LRO": 0x202D, "RLO": 0x202E,
		"LRI": 0x2066, "RLI": 0x2067, "FSI": 0x2068, "PDI": 0x2069,
	}
	var p bidi.Paragraph
	var levels, order []string
	n, bad := 0, 0
	for line := range strings.Lines(unicodeFile(t, "BidiTest.txt")) {
		line = strings.TrimSpace(line)
		if s, ok := strings.CutPrefix(line, "@Levels:"); ok {
			levels = strings.Fields(s)
			continue
		}
		if s, ok := strings.CutPrefix(line, "@Reorder:"); ok {
			order = strings.Fields(s)
			continue
		}
		if line == "" || line[0] == '#' || line[0] == '@' {
			continue
		}
		in, set, _ := strings.Cut(line, ";")
		var runes []rune
		for _, c := range strings.Fields(in) {
			runes = append(runes, sample[c])
		}
		bits, _ := strconv.Atoi(strings.TrimSpace(set))
		for i, dir := range []bidi.Direction{bidi.Auto, bidi.LTR, bidi.RTL} {
			if bits>>i&1 == 0 {
				continue
			}
			n++
			if got, ok := checkLevels(&p, runes, dir, levels, order); !ok {
				if bad++; bad < 10 {
					t.Errorf("%s in %v: got %v, want %v %v", in, dir, got, levels, order)
				}
			}
		}
	}
	t.Logf("%d cases, %d wrong", n, bad)
	if n < 700000 {
		t.Error("too few cases")
	}
}
