package forma

import (
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/timzifer/forma/internal/testfonts"
)

// TestGoroutines uses fonts and layouts in several goroutines, each with an
// engine out of a pool, as the README says. The race detector looks on.
func TestGoroutines(t *testing.T) {
	st := Style{Font: load(t, testfonts.Sans), Size: 16}
	pool := sync.Pool{New: func() any { return &Engine{CacheBytes: 1 << 16} }}
	text := "The quick brown fox jumps over the lazy dog."
	shared := new(Engine).Layout(text, st, Paragraph{Width: 100})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range 20 {
				e := pool.Get().(*Engine)
				got := e.Layout(text, st, Paragraph{Width: 100})
				pool.Put(e)
				if !reflect.DeepEqual(got.Runs(), shared.Runs()) {
					t.Error("another layout")
				}
				shared.HitTest(float32(i), 20)
				shared.Selection(0, i)
			}
		})
	}
	wg.Wait()
}

// TestLayoutKeeps looks whether a layout stays as it is while its engine goes on.
func TestLayoutKeeps(t *testing.T) {
	st := Style{Font: load(t, testfonts.Sans), Size: 16}
	for _, budget := range []int{0, 1 << 12, -1} {
		e := Engine{CacheBytes: budget}
		l := e.Layout("Hamburgefonts in two lines", st, Paragraph{Width: 100})
		runs, lines := slices.Clone(l.Runs()), slices.Clone(l.Lines())
		for i := range runs {
			runs[i].Glyphs = slices.Clone(runs[i].Glyphs)
		}
		var other Layout
		for i := range 50 {
			e.Into(&other, strings.Repeat("Other text ", i), st, nil, Paragraph{Width: 80})
		}
		if !reflect.DeepEqual(l.Runs(), runs) || !reflect.DeepEqual(l.Lines(), lines) {
			t.Errorf("cache of %d: the layout has changed", budget)
		}
	}
}
