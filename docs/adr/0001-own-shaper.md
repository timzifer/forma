# 0001: Forma reads and shapes fonts itself

- Status: accepted
- Date: 2026-12-23

## Context

The first proposal wanted to begin with go-text/typesetting behind the API of forma. pinax uses it, and cera uses
go-opentype. go-text panics on some damaged fonts and trusts sizes in them, allocates for every text, and is slower
than HarfBuzz by a factor of 3 to 12. go-opentype was slower still when pinax measured both.

## Decision

`font`, `shaping`, `segment` and `bidi` are our own and have no dependencies. The rules for scripts follow HarfBuzz,
which is also the reference: a difference in glyphs, places, clusters or flags is a bug, or stands with its reason in
`conformance/shape_test.go`.

Time per glyph, in nanoseconds, with Go 1.27 on one core of the same machine:

| font and text | HarfBuzz 15 | forma | go-text 0.3.5 |
|---|---|---|---|
| Roboto, prose | 67 | 122 | 807 |
| Roboto, words | 128 | 153 | 934 |
| Amiri, Arabic | 576 | 645 | 1740 |
| Noto Nastaliq Urdu | 576 | 815 | 4086 |

HarfBuzz is called from Python, once for each line of text.

## Consequences

- After warm-up, shaping allocates nothing.
- Work is bounded by the length of the text, also for hostile fonts, by the limits of HarfBuzz.
- New versions of Unicode and HarfBuzz have to be followed by hand. `make generate` makes the tables again.
