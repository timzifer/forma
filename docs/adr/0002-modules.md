# 0002: Drawing and conformance tests are modules of their own

- Status: accepted
- Date: 2026-12-23

## Context

Programs with a renderer of their own should not get stilus as a dependency, and nobody should get what the tests
compare with.

## Decision

- The module `forma` has no dependencies. It has the packages `font`, `shaping`, `segment`, `bidi` and the layout.
- `forma/raster` draws with stilus. The proposal called it `forma/stilus`; a package with the name of the one it is used
  together with would have to be renamed in every import.
- `forma/conformance` is never imported. It compares with the test files of Unicode, with HarfBuzz, and with Chromium
  for layouts and pixels, and it measures go-text.

## Consequences

`raster` names a version of `forma`, which has to be raised with changes that both need. Within the repository a
`replace` takes the one beside it.
