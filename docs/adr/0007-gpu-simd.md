# 0007: No GPU and no SIMD code in forma

- Status: accepted
- Date: 2026-12-23

## Context

Text is laid out and drawn for every frame of a user interface. Would a GPU or vector instructions make that faster?

## Measured

On four cores of a Xeon at 2.1 GHz, the best of 12 runs. Text of 14 pixels fills 1200 × 500 pixels, at one and at two
device pixels for each. The software adapter of wgpu stands in for a GPU, so there is only the time up to the GPU, which
is what the CPU does in any case; what a GPU needs then was not measured.

| | 1× | 2× |
| --- | ---: | ---: |
| `raster` to a canvas in memory | 1.7 ms | 4.0 ms |
| `raster` to a target of stilus/gpu, recorded | 1.3 ms | 1.6 ms |

- **Drawing on a GPU works without a change.** A `Renderer` draws on any canvas of stilus, also on one whose compositor
  is `stilus/gpu`. The pixels differ by 1 of 255 at most (`TestGPU` in `conformance`), with glyphs in colour, slanted
  text, and colours that let something through. It saves more the more pixels there are.
- **Laying out** a paragraph of 900 bytes takes 60 µs, or 125 µs with nothing cached. The time goes to tables looked up
  for each character and to records written for each cluster. No loop does the same to many bytes; the one that did, for
  text that needs no bidi, already runs at 1.8 GB/s.
- **Drawing glyphs on the CPU** spends 58 % of its time blending masks, in stilus. In a copy of stilus, letting the
  compiler inline the blending of a pixel took 12 % off the whole, and blending four pixels at once with AVX2 30 %. The
  latter needs `GOEXPERIMENT=simd`, as the kernels do that stilus has. These ignore spans under 16 pixels, and so the
  rows of small glyphs.

## Decision

forma has no code for GPUs or vector instructions. Whoever wants text on a GPU gives `raster` a canvas for one. What can
be gained in drawing on the CPU belongs in stilus, where it serves all that is drawn.

## Consequences

- The core stays without dependencies and `unsafe`, and `raster` does not depend on wgpu; only `conformance` does.
- An atlas of glyphs on the GPU would save copying masks for each frame. It is worth another look when a program shows
  that recording is what holds it up.
