package shaping

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/testfonts"
)

// TestPairs compares kerning that remembers pairs with kerning that does not,
// for more pairs than are remembered, in several goroutines.
func TestPairs(t *testing.T) {
	const letters = "ABDFKLOPRTUVWXYZabcdefghijklmnopqrstuvwxyz.,-'\" ÄÖÜäöüéèfi"
	var text strings.Builder
	for _, a := range letters {
		for _, b := range letters {
			text.WriteRune(a)
			text.WriteRune(b)
			text.WriteString("\u0301"[:2*(int(b)&1)]) // a mark to skip, for some
		}
	}
	shape := func(f *font.Font) []Glyph {
		var s Shaper
		in := &Input{Text: text.String(), Font: f, Script: MakeTag("Latn"), Size: 12}
		return s.Shape(s.Shape(nil, in), in) // the second time from memory
	}
	parse := func() *font.Font {
		f, err := font.Parse(testfonts.Sans)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	slow, found := parse(), false
	shape(slow)
	pos := &layoutOf(slow).gpos
	for i := range pos.lookups {
		if l := pos.lookups[i].Load(); l != nil && l.pairs != nil {
			l.pairs, found = nil, true
		}
	}
	if !found {
		t.Fatal("no lookup remembers pairs")
	}
	want := shape(slow)
	fast := parse()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if got := shape(fast); !slices.Equal(got, want) {
				t.Error("another result with remembered pairs")
			}
		})
	}
	wg.Wait()
}
