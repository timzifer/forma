# 0010: vertical text

- Status: accepted
- Date: 2026-12-23

## Context

The shaper knew vertical text, the layout did not. Either every rectangle and position gets a second meaning, or the layout
stays as it is and is turned as a whole. Pango does the latter.

## Decision

- **A vertical layout is a horizontal one that is turned to the right by a quarter.** x goes along the line. Alignment, tabs,
  bidirectional text, carets, selections and movement are the same code. `Layout.ToPage` and `FromPage` convert. With
  `VerticalLR` the lines are on top of each other, the first at the bottom, as the turn is the same.
- **Glyphs of upright characters are turned back**, which `Run.Upright` says. `Glyph.X` and `Y` are the origin of the glyph as
  always, so that who draws needs nothing about vertical metrics.
- **Which characters are upright** follows UAX #50. What it calls Tr, such as brackets, is upright if the font has a
  vertical glyph for it (`vert`), and turned if not.
- **The baseline is in the middle** of the line if characters can be upright, and the usual one with `Sideways`, as in CSS.
- **Upright letters** go from top to bottom in any script and are not joined.
- **`Style.Combine`** puts a span into the place of one character. It takes the narrow glyphs of the font (`hwid`, `twid`,
  `qwid`) if it is too wide, and else squeezes it, which `Run.Squeeze` says.

## Consequences

- Places and line breaks are those of Chromium in all but a few of 2000 random paragraphs (`TestVertical`), which differ by the
  kerning next to a break. `TestVerticalPixels` compares pictures.
- Differences that are on purpose:
  - Quotation marks like “ stay with the letters around them if the font has no vertical ones. Chromium has them upright.
  - Combined characters are in the middle of the line. In Chromium they are some pixels to the right.
  - Justified lines are stretched only where a line could break, not next to every ideograph.
  - Small kana do not begin a line, as with `line-break: strict`; UAX #14 has it so.
- Spaces in brackets and punctuation that follow each other are not taken out (`text-spacing-trim` in CSS), in horizontal
  text neither.
- Horizontal layouts are as fast as before and the same as before.
