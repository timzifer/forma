package forma

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
)

// document is the example of the README for long texts.
type document struct {
	style      Style
	paragraph  Paragraph
	paragraphs []string
	layouts    []Layout
}

// layout lays out the paragraphs, each engine a part of them.
func (d *document) layout(engines []Engine) {
	d.layouts = make([]Layout, len(d.paragraphs))
	var wg sync.WaitGroup
	for k := range engines {
		wg.Go(func() {
			from, to := k*len(d.layouts)/len(engines), (k+1)*len(d.layouts)/len(engines)
			for i := from; i < to; i++ {
				engines[k].Into(&d.layouts[i], d.paragraphs[i], d.style, nil, d.paragraph)
			}
		})
	}
	wg.Wait()
}

// edit lays out the one paragraph that changed.
func (d *document) edit(e *Engine, i int, text string) {
	d.paragraphs[i] = text
	e.Into(&d.layouts[i], text, d.style, nil, d.paragraph)
}

// compare checks that the layouts of the paragraphs below each other are the
// layout of the whole text.
func (d *document) compare(t *testing.T) {
	t.Helper()
	var e Engine
	whole := e.Layout(strings.Join(d.paragraphs, "\n"), d.style, d.paragraph)
	at, y, n := 0, float32(0), 0
	for i := range d.layouts {
		l := &d.layouts[i]
		for _, ln := range l.Lines() {
			if n >= len(whole.Lines()) {
				t.Fatal("more lines than in the whole text")
			}
			w := whole.Lines()[n]
			n++
			if w.Start != ln.Start+at || w.End != ln.End+at || !near(w.X, ln.X) || !near(w.Width, ln.Width) || w.RTL != ln.RTL ||
				!near(w.Baseline, ln.Baseline+y) || !near(w.Top(), ln.Top()+y) || len(w.Runs) != len(ln.Runs) {
				t.Fatalf("line %d is %+v, in the whole text %+v", n-1, ln, w)
			}
			for k := range ln.Runs {
				a, b := ln.Runs[k].Glyphs, w.Runs[k].Glyphs
				if len(a) != len(b) {
					t.Fatalf("line %d has %d glyphs in a run, in the whole text %d", n-1, len(a), len(b))
				}
				for g := range a {
					if a[g].GID != b[g].GID || int(a[g].Cluster)+at != int(b[g].Cluster) || !near(a[g].X, b[g].X) || !near(a[g].Y+y, b[g].Y) {
						t.Fatalf("line %d has the glyph %+v, in the whole text %+v", n-1, a[g], b[g])
					}
				}
			}
		}
		at += len(l.Text()) + 1
		y += l.Metrics().Height + d.paragraph.Spacing
	}
	if n != len(whole.Lines()) {
		t.Fatalf("%d lines, in the whole text %d", n, len(whole.Lines()))
	}
}

func TestParagraphs(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	words := append(strings.Fields(strings.Join(samples, " ")), "(", "\t", "日本語「文」。", "")
	text := func() string {
		var w []string
		for range r.IntN(40) {
			w = append(w, words[r.IntN(len(words))])
		}
		return strings.Join(w, " ")
	}
	engines := make([]Engine, 3)
	for range 300 {
		d := document{style: style16(t), paragraph: Paragraph{
			Width: 80 + 300*r.Float32(), Align: Align(r.IntN(int(Justify) + 1)), Direction: Direction(r.IntN(3)),
			Indent: float32(r.IntN(3)-1) * 20, Spacing: float32(r.IntN(2) * 7),
		}}
		for range 1 + r.IntN(8) {
			d.paragraphs = append(d.paragraphs, text())
		}
		d.layout(engines)
		d.compare(t)
		d.edit(&engines[0], r.IntN(len(d.paragraphs)), text())
		d.compare(t)
	}
}

// BenchmarkLongText compares a letter typed into a text that is laid out as one
// with one in a text laid out by paragraph, and engines side by side.
func BenchmarkLongText(b *testing.B) {
	for _, size := range []int{1e4, 1e5, 1e6} {
		d := document{style: style16(b), paragraph: Paragraph{Width: 400}}
		for i, n := 0, 0; n < size; i++ {
			s := fmt.Sprint(strings.Repeat(samples[0], 1+i%7), i)
			d.paragraphs = append(d.paragraphs, s)
			n += len(s) + 1
		}
		whole, first := strings.Join(d.paragraphs, "\n"), d.paragraphs[0]
		typed := func(i int, s string) string { return string(rune('a'+i%8)) + s }
		b.Run(fmt.Sprintf("%dKB/edit/whole", size/1000), func(b *testing.B) {
			var e Engine
			var l Layout
			for i := 0; b.Loop(); i++ {
				e.Into(&l, typed(i, whole), d.style, nil, d.paragraph)
			}
		})
		b.Run(fmt.Sprintf("%dKB/edit/paragraph", size/1000), func(b *testing.B) {
			d.layout(make([]Engine, 1))
			var e Engine
			for i := 0; b.Loop(); i++ {
				d.edit(&e, 0, typed(i, first))
				y := float32(0)
				for k := range d.layouts {
					y += d.layouts[k].Metrics().Height
				}
			}
		})
		for _, n := range []int{1, 2, 4} {
			b.Run(fmt.Sprintf("%dKB/engines/%d", size/1000, n), func(b *testing.B) {
				for b.Loop() {
					d.layout(make([]Engine, n))
				}
			})
		}
	}
}
