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

Time per glyph in nanoseconds, best round / median:

| font and text | HarfBuzz 15.0.0 | forma | go-text 0.3.5 |
|---|---|---|---|
| Roboto, prose | 51 / 74 | 69 / 85 | 571 / 679 |
| Roboto, words | 85 / 107 | 76 / 100 | 603 / 729 |
| Amiri, Persian | 588 / 724 | 486 / 615 | 1204 / 1403 |
| Noto Nastaliq Urdu, Persian | 603 / 751 | 583 / 759 | 2420 / 2904 |

Measured on 2026-12-24 with `make speed ROUNDS=60`, Go 1.27.5 on linux/amd64, on a shared machine with a Xeon at
2.1 GHz, so the best rounds say more than the medians. The three take turns, a round of all lines each. HarfBuzz
is that of uharfbuzz 0.57.0, called from Python once for each line. What such a call takes without a text is measured
in each round and taken off: 12 % for the words, and at most 2 % for the others. HarfBuzz has the text in its buffer
before the clock starts, while the time of forma includes reading it.

## Consequences

- After warm-up, shaping allocates nothing.
- Work is bounded by the length of the text, also for hostile fonts, by the limits of HarfBuzz.
- New versions of Unicode and HarfBuzz have to be followed by hand. `make generate` makes the tables again.
