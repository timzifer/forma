# forma

[![CI](https://github.com/timzifer/forma/actions/workflows/ci.yml/badge.svg)](https://github.com/timzifer/forma/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/timzifer/forma.svg)](https://pkg.go.dev/github.com/timzifer/forma)
[![Release](https://img.shields.io/github/v/release/timzifer/forma?filter=v*)](https://github.com/timzifer/forma/releases)
[![Go version](https://img.shields.io/github/go-mod/go-version/timzifer/forma)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Text layout for Go**, in pure Go and without dependencies.

Forma turns Unicode text and styles into a reusable layout of positioned
glyphs. A UI can measure a label, draw it, and place a caret using the same
layout. Changing the text color or moving the label needs no further shaping.

```go
face, err := font.Parse(data)
if err != nil {
	return err
}

var engine forma.Engine
layout := engine.Layout("Hello, world 👋", forma.Style{
	Font:     face,
	Fallback: []*font.Font{arabic, emoji},
	Size:     16,
}, forma.Paragraph{Width: 400, Align: forma.Center})

size := layout.Metrics()
caret := layout.Caret(layout.HitTest(x, y))
selection := layout.Selection(0, 5)

var renderer raster.Renderer // github.com/timzifer/forma/raster, with stilus
renderer.Draw(canvas, layout, stilus.Translate(20, 40), paint)
```

Applications with a renderer of their own use the runs:

```go
for _, run := range layout.Runs() {
	for _, g := range run.Glyphs {
		// Glyph g.GID of run.Font at g.X, g.Y stands for the text at g.Cluster.
	}
}
```

> Until version 1 the API can change.

## What it does

- **Fonts.** TrueType, OpenType with CFF and CFF2, and collections; variable
  fonts; metrics, outlines, and colors from COLR (versions 0 and 1), CBDT and
  sbix.
- **Shaping.** Everything in GSUB, GPOS, GDEF, kern, morx, kerx and trak, and the
  rules for Arabic, Hebrew, Hangul, Thai, the Indic scripts, Khmer, Myanmar and
  the scripts of the Universal Shaping Engine.
- **Layout.** Styled paragraphs with bidirectional text, font fallback, line
  breaking, soft hyphens, alignment, justification, indents, tabs, spacing, line
  limits, ellipsis, and cells of one width for terminals.
- **Interaction.** Carets, hit testing, selections, and movement by character,
  word and line, in logical and visual order.
- **Drawing.** An optional module draws on a
  [stilus](https://github.com/timzifer/stilus) canvas and keeps glyphs.

- **Vertical text.** Lines from top to bottom, from right to left or from left to
  right, with characters upright or turned as in UAX #50, and short numbers side by
  side.
- **Chinese and Japanese punctuation.** Brackets and full stops lose their empty half
  next to each other, and brackets at the end of a line that is full.

Unicode 18 is supported throughout. The instructions in fonts are not executed; instead
`raster.Renderer.Fit` puts the heights of small Latin, Greek and Cyrillic letters on whole
pixels.

## Thai, Lao, Khmer and Burmese

These are written without spaces between words, so that it takes a dictionary to
find where a line can break. A program that needs them asks for them, as they are
1.2 MB:

```go
engine := forma.Engine{Dictionaries: words.All()}
```

or takes the ones it needs, such as `thai.Dictionary` from `forma/words/thai`.
Without, a line breaks at spaces, or anywhere if a word is too long for it.

Coming from golang.org/x/image or go-text? [docs/migrating.md](docs/migrating.md) shows the way.

## Vertical text

```go
l := engine.Layout("平成12年、東京", style, forma.Paragraph{Width: 400, Writing: forma.VerticalRL})
renderer.Draw(canvas, l, matrix, paint)
```

A vertical layout is a horizontal one that is turned to the right by a quarter when it
is drawn. So x goes along the line in either, everything about lines, carets and
selections means the same, and `Width` is how long lines are. `ToPage` and `FromPage`
convert positions; they do nothing to those of horizontal text:

```go
position := l.HitTest(l.FromPage(mouseX, mouseY))
```

Who draws the runs without `forma/raster` turns the layout, and the glyphs of runs with
`Upright` back. `Style.Orientation` has all characters upright or all turned, and a span
with `Style.Combine` puts a number into the place of one character.

## Fonts of the system

Package `system` finds what is installed on Windows, macOS, Linux and Android: by
family, weight, width and slope, and for the characters that a font lacks.

```go
fonts := system.New()
query := system.Query{Families: []string{"Inter", system.SansSerif}, Weight: 500}
face, ok := fonts.Font(query)
style := forma.Style{Font: face, Fallback: fonts.Fallback(text, query, face), Size: 16}
```

Nothing else in forma looks for fonts: a program that brings its own has the same
layout on every machine.

## In several goroutines

| | Shared by goroutines | Memory |
| --- | --- | --- |
| `font.Font` | yes, it never changes | once for the program |
| `system.Fonts` | yes | a list of the fonts, and those that were used |
| `forma.Layout` | yes, to read | its own: nothing in it belongs to the engine |
| `forma.Engine` | no, one for each goroutine at a time | a cache of up to `CacheBytes`, 4 MB if not set |
| `raster.Renderer` | no, one for each canvas at a time | caches of up to 4 MB each if not set |

What `Layout.Runs` and `Layout.Lines` return is the memory of the layout. It must
not be changed, and stays as it is however the engine is used later, with one
exception: `Engine.Into` lays out into a layout that is no longer needed, and
writes over it. `Into` is what does without allocations; `Engine.Layout` makes a
new layout each time.

A server keeps engines in a `sync.Pool`. The cache grows with the texts an engine
sees: one that has only laid out a label takes about 6 KB. `CacheBytes` limits it,
and less than zero turns it off.

```go
var engines = sync.Pool{New: func() any { return &forma.Engine{CacheBytes: 1 << 20} }}

func label(text string, st forma.Style) *forma.Layout {
	e := engines.Get().(*forma.Engine)
	defer engines.Put(e)
	return e.Layout(text, st, forma.Paragraph{})
}
```

## Long texts

Paragraphs do not depend on each other. An editor, or whatever else has a long text that
changes, keeps a layout for each paragraph and lays out only the one that did:

```go
engine.Into(&layouts[i], paragraphs[i], style, nil, paragraph)
```

Their lines are those of the whole text, if each paragraph is given without its line
feed and starts `Metrics().Height` and `Paragraph.Spacing` below the one before.
`MaxLines` then counts for each by itself, and so do the offsets, and spans have to be
split. Without a `Width`, each is aligned to its own longest line. A typed letter takes
0.04 ms this way in a text of 1 MB, and 200 ms if all of it is laid out.

The paragraphs can also be shared among goroutines, each with an engine of its own. With
four of them a new text of 100 KB or more is there in half of the time or less; at 10 KB
there is nothing to gain. `paragraphs_test.go` has both.

## Packages

| Package | Responsibility |
| --- | --- |
| `forma` | Engine, styles, reusable layouts, and text interaction |
| `forma/font` | Fonts, metrics, outlines, colors, and subsets; also bare CFF and Type 1 programs |
| `forma/shaping` | Text to glyphs |
| `forma/segment` | Boundaries of characters and words, and line breaks |
| `forma/words` | Dictionaries for Thai, Lao, Khmer and Burmese |
| `forma/bidi` | Bidirectional text |
| `forma/woff` | Fonts for the web, WOFF and WOFF2, unpacked for `forma/font` |
| `forma/system` | The fonts of the machine, and which of them has a character |
| `forma/raster` | Drawing with stilus, on the CPU or a GPU, a module of its own |
| `forma/ximage` | Drawing on any `draw.Image`, and a `font.Face` for golang.org/x/image, a module of its own |
| `forma/fonts`, `forma/fonts/cjk` | Font files to embed, two modules of their own |

## How it is tested

| What | Compared with |
| --- | --- |
| Boundaries, line breaks, bidirectional text | All test files of Unicode 18 |
| Words in Thai, Lao, Khmer and Burmese | ICU: 12,000 random texts, without a difference |
| Shaping | HarfBuzz 15 on its own tests, on real texts, and on random texts in every font at hand: the same glyphs, positions, clusters and flags |
| Bare CFF and Type 1 programs, subsets | FreeType: 658 programs with 228,000 glyphs, 551 subsets; and 3,100 programs out of PDF files |
| Fonts of the system | fontconfig: style and characters of 382 fonts |
| WOFF and WOFF2 | fontTools and Google's Brotli: 407 files |
| Layout | Chromium: the place of each character in 3000 random paragraphs, of which 19 differ |
| Chinese and Japanese punctuation | Chromium: the place of each character in 3000 random paragraphs, of which fewer than 10 differ |
| Vertical text | Chromium: the place of each character in 2000 random paragraphs, of which fewer than 10 differ, and pictures |
| Small text with `Fit` | the light hinting of FreeType: 3 to 5 percent of the ink are in other rows, without it 12 |
| Drawing | Chromium: 1071 glyphs, the worst with a mean difference of 0.73 of 255 |

Exceptions are listed with reasons in [docs/adr](docs/adr) and next to the
comparisons in `conformance/`. All parts are also fuzzed, with damaged fonts too.

## Performance

After warm-up, shaping, layout and drawing do not allocate. Shaping takes 0.8 to
1.4 times as long as HarfBuzz, and 12 to 44 percent of the time of
go-text/typesetting; `make speed` measures it, see [ADR 1](docs/adr/0001-own-shaper.md). On the same machine, a
short label takes 2 µs to lay out, or 1 µs if it was seen before.

Caches have budgets, and the work for a text is bounded by its length, whatever
the font says.

## Development

`make test` needs only Go. `make check` adds other targets and the comparisons, and
`make offline` insists on all of them.
See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). Parts follow HarfBuzz; see [NOTICE](NOTICE).
