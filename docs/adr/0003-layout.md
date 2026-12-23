# 0003: Layouts are made of whole characters and compared with Chromium

- Status: accepted
- Date: 2026-12-23

## Context

A layout has to answer where a character is, for carets and selections, and must break lines without tearing glyphs
apart. Shaping a paragraph once for every candidate of a line would be slow; cutting shaped text anywhere is wrong.

## Decision

- The least unit of a layout is a grapheme, or several that share a ligature. Lines break only between graphemes.
- A paragraph is shaped once. Where a line ends at a place that the shaper marked as unsafe, only the text around it is
  shaped again. If the line then does not fit, the cut is taken back.
- Shaped text is kept in a cache of two generations with a budget (`Engine.CacheBytes`).
- Positions are the sum of whole units of the font, scaled once, so that errors do not add up.
- `conformance/layout_test.go` compares the place of every character in 3000 random paragraphs with Chromium.

## Differences from Chromium that are meant

- Conjuncts of Indic scripts are one character (rule GB9c of Unicode 15.1 and later), also for letter spacing.
- Scripts whose letters are joined ignore letter spacing.
- A caret can stand within a ligature of lam and alef.
- Slashes in addresses follow UAX #14; Chromium has a table of its own.
- Kerning next to quotation marks after another script: Chromium gives the mark that script.

## Consequences

19 of the 3000 paragraphs still differ, by kerning at quotation marks and in lines of a part of a word and a space. The
test fails above 30.

Nothing is laid out again in parts yet: after a change, a paragraph is laid out as a whole. With a warm cache that
takes about 70 ns for each character.
