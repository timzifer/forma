# Contributing to forma

Bug reports, texts and fonts that look wrong, and pull requests are welcome.

## Before you start

For anything beyond a small fix, please open an issue first so we can agree on the approach, especially for changes of
the API.

## Ground rules

- No cgo, and every GOOS/GOARCH including `js/wasm`. The module `forma` depends on the standard library only. A
  dependency elsewhere needs a decision in `docs/adr/`.
- No allocations in steady state, and a budget for all memory and work that a font or a text can cause.
- The references are the test files of Unicode, HarfBuzz for shaping and Chromium for layouts and pixels. A difference
  is a bug or is listed with a reason.
- The same input gives the same layout on every processor. Products of floats are converted before they are added, so
  that the compiler does not fuse them.
- Every fix comes with a test. Changes for speed come with numbers from before and after.

## Comparisons

`make conformance` compares with whatever of the references is on the machine, and skips the rest. The results are known
for these versions:

| Reference | Version | From |
| --- | --- | --- |
| Test files of Unicode | 18.0.0 | unicode.org, kept in `conformance/testdata/unicode/18.0.0` |
| HarfBuzz | 15.0.0 | uharfbuzz 0.57.0 from PyPI, or the container of `make oracle` |
| Chromium | 153.0.8010.12 | Playwright 1.63.0, as in `conformance/oracle/package-lock.json` |
| fontTools with brotli | 4.69.1 and 1.2.1 | PyPI |
| FreeType, through freetype-py 2.5.1 | 2.13.2 | PyPI |
| Tests of HarfBuzz, more fonts | as in `conformance/go.sum` | the module go-text/typesetting-utils |
| fontconfig | any | `fc-list`, with the fonts of the machine |
| Noto Sans, Noto Naskh Arabic | any | `/usr/share/fonts/truetype/noto`, package fonts-noto-core |

`make stage` gets them, but for the Noto fonts, and says what is there. It fails if the Chromium of that Playwright does
not start afterwards. The layouts and pixels were compared with 159.0.8154.112 too. After that `make offline` runs every comparison
without a network, and fails where a reference is missing or has another version.

## Workflow

1. Fork and create a branch from `main`.
2. Make your change with tests.
3. Run `make test wasm`, which needs only Go. `make check` also runs the comparisons.
4. Open a pull request.

By contributing you agree that your contributions are licensed under the [MIT License](LICENSE).
