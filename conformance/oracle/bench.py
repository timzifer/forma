"""Measures HarfBuzz with the texts and fonts of BenchmarkShapeForma.

usage: bench.py perf_reference
"""
import sys
import time

import uharfbuzz as hb

BENCHES = [
    ("Roboto-Regular.ttf", "en-thelittleprince.txt", "Latn", "en", "ltr"),
    ("Roboto-Regular.ttf", "en-words.txt", "Latn", "en", "ltr"),
    ("Amiri-Regular.ttf", "fa-thelittleprince.txt", "Arab", "fa", "rtl"),
    ("NotoNastaliqUrdu-Regular.ttf", "fa-thelittleprince.txt", "Arab", "fa", "rtl"),
]

for name, text, script, language, direction in BENCHES:
    font = hb.Font(hb.Face(open(f"{sys.argv[1]}/fonts/{name}", "rb").read()))
    lines = [l for l in open(f"{sys.argv[1]}/texts/{text}", encoding="utf8").read().split("\n") if l]
    best, glyphs = 1e9, 0
    for _ in range(12):
        total, glyphs = 0, 0
        for line in lines:
            buf = hb.Buffer()
            buf.add_str(line)
            buf.script, buf.language, buf.direction = script, language, direction
            start = time.perf_counter_ns()
            hb.shape(font, buf)
            total += time.perf_counter_ns() - start
            glyphs += len(buf)
        best = min(best, total)
    print(f"{name}/{text}: {best / glyphs:.1f} ns/glyph, {glyphs} glyphs, {len(lines)} lines")
