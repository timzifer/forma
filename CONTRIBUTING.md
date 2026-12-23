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

## Workflow

1. Fork and create a branch from `main`.
2. Make your change with tests.
3. Run `make test wasm`, which needs only Go. `make check` also runs the comparisons.
4. Open a pull request.

By contributing you agree that your contributions are licensed under the [MIT License](LICENSE).
