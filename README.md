# forma

**Text layout for Go** · Design proposal

Forma turns Unicode text and styles into a reusable layout of positioned
glyphs. A UI can measure a label, draw it, and place a caret using the same
layout. Changing the text color or moving the label leaves the glyph
positions intact and requires no further shaping.

The goal is a shared foundation for [Lux](https://github.com/timzifer/lux)
widgets, [Pinax](https://github.com/timzifer/pinax) terminal cells,
[Cera](https://github.com/timzifer/cera) documents, and other Go applications.

## Design principles

- **Pure Go.** Support native platforms and WebAssembly without cgo or
  system libraries.
- **Renderer independence.** Expose glyph runs, metrics, and source text
  mappings so each application can choose how to draw or export text.
- **Typographic correctness.** Follow Unicode and OpenType rules. Check
  specialized paths for simple text against the general shaping path.
- **Deterministic layout.** Given the same fonts, text, and settings,
  produce the same layout across platforms. System font discovery is optional.
- **Predictable resource use.** Reuse working buffers and give callers
  control over cache budgets.

## How it works

```mermaid
flowchart TD
    A["Unicode text and style spans"] --> B["Resolve fonts, scripts, and direction"]
    B --> C["Shape glyph runs"]
    C --> D["Break lines and position runs"]
    D --> E["Reusable layout"]
    E --> F["Metrics, hit testing, and selection"]
    E --> G["Positioned glyph runs"]
    G --> H["Stilus rasterizer"]
    G --> I["GPU atlas"]
    G --> J["PDF or vector output"]
```

A glyph run groups positioned glyphs that share a font instance and writing
direction. Each run preserves the mapping between glyph clusters and the
source text. A ligature can represent several characters, and one character
can produce several glyphs. Editors need that mapping for selection, and PDF
writers need it to preserve searchable text.

## Scope

**Fonts.** Load TrueType, OpenType, and font collections. Support variable
fonts, family and style matching, synthetic styles, configurable fallback
chains, and access to font metrics, outlines, and bitmaps.

**Shaping.** Apply OpenType substitution and positioning (GSUB and GPOS),
including kerning, ligatures, and mark placement. Handle complex scripts,
bidirectional text, grapheme clusters, and language-specific features.
Use [go-text/typesetting](https://github.com/go-text/typesetting) initially,
keeping its types behind Forma's public API.

**Layout.** Support single lines, styled paragraphs, Unicode line breaking,
alignment, justification, indentation, tabs, and spacing. Allow line limits,
ellipsis, and fixed cell grids for terminals and editors. Recompute affected
lines when text changes and reuse the rest once line breaks stabilize.

**Interaction.** Map text offsets to caret positions and points back to text
offsets. Expose selection rectangles and navigation by grapheme or word,
accounting for logical and visual order in bidirectional text.

**Rendering.** Offer optional support for alpha masks, subpixel positioning,
color glyphs (COLR v0/v1, CBDT, and sbix), and GPU glyph atlases. Applications
retain control of GPU submission, PDF embedding and serialization, document
models, and widgets.

## API sketch

The following examples illustrate the proposed API. Implementation is pending.

```go
face, err := font.Parse(data)
if err != nil {
    return err
}

var engine forma.Engine
layout := engine.Layout("Hello, world 👋", forma.Style{
    Font:     face,
    Size:     16,
    MaxWidth: 400,
    Align:    forma.Center,
})

metrics := layout.Metrics()
bounds := layout.Bounds()
cursor := layout.HitTest(x, y)
selection := layout.Selection(0, 5)

renderer.Draw(canvas, layout, 20, 40, paint)
```

Applications with their own rendering pipeline can consume the runs directly.

```go
for _, run := range layout.Runs() {
    for _, glyph := range run.Glyphs {
        // Draw or export the positioned glyph using the run's font.
    }
}
```

## Proposed packages

| Package | Responsibility |
| --- | --- |
| `forma` | Engine, styles, reusable layouts, and text interaction |
| `forma/font` | Fonts, families, metrics, and fallback |
| `forma/shaping` | Shaping and glyph runs |
| `forma/stilus` | Optional CPU rendering with [Stilus](https://github.com/timzifer/stilus) |
| `forma/atlas` | Optional bitmap and multi-channel signed distance field (MSDF) atlases |
| `forma/system` | Optional system font discovery |

Keep backend-specific dependencies in separate Go modules so applications
can use the layout engine without pulling in a renderer.

## Performance targets

- Draw a prepared layout without reshaping or allocating once caches are warm.
- Reuse unscaled outlines across sizes for the same font instance.
- Keep layout, outline, and rasterized glyph caches independently bounded.
- Aim for linear paragraph layout by reusing shaped advances across candidate
  line breaks. Reshape at boundaries when the script or font requires it.
- Benchmark cold and warm caches separately for terminal cells, short UI
  labels, and long multilingual paragraphs. Track time and allocations.

## Roadmap

| Milestone | Deliverable |
| --- | --- |
| M1 | Font loading, shaping, and single-line layout |
| M2 | Stilus backend, caching, and performance benchmarks |
| M3 | Font fallback, color emoji, fixed cell grids, and Pinax integration |
| M4 | Paragraph layout, rich text, and bidirectional text |
| M5 | Text interaction, glyph atlases, and Lux integration |
| M6 | Cera integration and incremental layout |
