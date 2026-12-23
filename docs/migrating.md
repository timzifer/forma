# Coming from other libraries

## golang.org/x/image/font

Whoever has the bytes of a font gives them to `font.Parse`. An existing `font.Face` cannot be turned into a font
of forma: it has pictures of characters, but not the tables that shaping needs.

To go on with code that draws through a `font.Face`, take one from forma:

```go
f, err := font.Parse(data)
face := ximage.NewFace(f, 16, fallback) // 16 pixels per em; points are size*DPI/72
d := xfont.Drawer{Dst: img, Src: image.Black, Face: face, Dot: fixed.P(10, 30)}
d.DrawString("Hello")
```

It has WOFF (through `forma/woff`), variable fonts, CFF2, fallback fonts and the kerning of GPOS. But a
`font.Face` is asked for one character at a time, so there are no ligatures, no marks on their places, and no Arabic or
Indic text. Those need a layout, and `ximage` draws one without any other dependency:

```go
l := engine.Layout("Hello, नमस्ते", forma.Style{Font: f, Fallback: fallbacks, Size: 16}, forma.Paragraph{Width: 300})
var d ximage.Drawer
d.Draw(img, l, 10, 10, image.Black)
```

| x/image | forma |
| --- | --- |
| `opentype.Parse`, `ParseCollection` | `font.Parse`, `font.ParseCollection` |
| `Drawer.DrawString` | `ximage.Drawer.Draw`, or `raster.Renderer.Draw` with a cache, colours and transformations |
| `Drawer.MeasureString`, `font.MeasureString` | `Layout.Metrics().Width` |
| `Drawer.BoundString` | `Layout.Bounds` |
| `sfnt.Font.LoadGlyph` | `font.Font.Outline` |
| `Face.Metrics` | `font.Font.Metrics`, in units of the font |

Hinting is not available, so `opentype.FaceOptions.Hinting` has no counterpart.

## github.com/go-text/typesetting

| go-text | forma |
| --- | --- |
| `font.ParseTTF`, `font.Face` | `font.Parse`, `font.Font`; a size and variations are not part of a font: `Style.Size`, `font.Font.Instance` |
| `font.Face.GlyphData` | `font.Font.Outline`, `Paint`, `Bitmap` |
| `shaping.HarfbuzzShaper.Shape` | `shaping.Shaper.Shape`, in units of the font instead of fixed.Int26_6 |
| `shaping.Segmenter`, `shaping.LineWrapper`, `bidi` | `forma.Engine`, which does all of it |
| `shaping.Output` | `forma.Run` |
| `segmenter` | `segment.Segmenter` |
| `fontscan.FontMap` | `system.Fonts` |

`Glyph.ClusterIndex` of go-text counts runes; `Cluster` in forma, as all offsets, counts bytes. Glyphs of a `forma.Run` have
their place in the layout, with y downwards, so nothing needs to be added up to draw them.
