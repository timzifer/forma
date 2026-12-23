# 0011: a module for golang.org/x/image

- Status: accepted
- Date: 2026-12-23

## Context

Programs and libraries that take a `font.Face` could not try forma without a rewrite, and to draw at all took stilus.

## Decision

- `forma/ximage` is a module of its own, as `forma` has no dependencies. It needs `golang.org/x/image` only.
- **`Face`** is a `font.Face` made of a font of forma. The other way round is impossible, as a `Face` has no tables.
- **`Drawer`** draws a layout on a `draw.Image` with the rasterizer of x/image. It is the simple way, without a cache and without
  glyphs in colour, and does not compete with `forma/raster`.
- **No adapter for go-text.** Its types carry its own font, so that an adapter would need both libraries, and glyphs of one
  would be looked up in the other. `docs/migrating.md` has a table instead.

## Consequences

- Advances, boxes and metrics are those of `opentype.Face` to a 64th or two of a pixel. Curves are divided more finely than
  x/image does: small characters are within 8 of 255 of what the shape covers.
- It is released with a tag `ximage/v…`, as the other modules.
