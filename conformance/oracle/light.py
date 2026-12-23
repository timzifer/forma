"""Prints how much ink FreeType puts into each row of characters with light hinting.

Usage: light.py font size... < characters
The first line is the version of FreeType. Then follows a line of JSON for each size: for
each character a list of the row above the uppermost one, counted from the baseline, and
the ink of each row in pixels.
"""
import json
import sys

import freetype as ft

print(".".join(map(str, ft.version())))
face = ft.Face(sys.argv[1])
text = sys.stdin.read()
for size in sys.argv[2:]:
    face.set_char_size(int(float(size) * 64))
    out = []
    for c in text:
        face.load_char(c, ft.FT_LOAD_NO_BITMAP | ft.FT_LOAD_TARGET_LIGHT | ft.FT_LOAD_FORCE_AUTOHINT | ft.FT_LOAD_RENDER)
        b = face.glyph.bitmap
        out.append([face.glyph.bitmap_top] + [sum(b.buffer[y * b.pitch : y * b.pitch + b.width]) / 255 for y in range(b.rows)])
    print(json.dumps(out))
