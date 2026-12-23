"""Prints the glyphs of font programs as FreeType reads them, in font units.

Usage: outlines.py font...
The first line is the version of FreeType. Then follows a line of JSON for each
font: null if FreeType cannot read it, or its units per em, the glyphs of its own
encoding, and for each glyph its advance, its name and its contours. A contour is
a list of points: x, y and 1 for a point on the curve, 0 for a control point of
a cubic and 2 for one of a quadratic curve.
"""
import json
import sys

import freetype as ft

print(".".join(map(str, ft.version())))
for path in sys.argv[1:]:
    try:
        face = ft.Face(path)
    except ft.FT_Exception:
        print("null")
        continue
    # The parts of a CID-keyed font can have units of their own, which FreeType
    # brings together only when it scales.
    named = face.has_glyph_names
    flags, unit = ft.FT_LOAD_NO_HINTING, 64
    if named:
        flags, unit = flags | ft.FT_LOAD_NO_SCALE, 1
    else:
        face.set_pixel_sizes(0, face.units_per_EM)
    glyphs = []
    for g in range(face.num_glyphs):
        try:
            face.load_glyph(g, flags)
        except ft.FT_Exception:
            glyphs.append(None)
            continue
        o = face.glyph.outline
        contours, start = [], 0
        for end in o.contours:
            contours.append([[x / unit, y / unit, {1: 1, 2: 0, 0: 2}[t & 3]] for (x, y), t in zip(o.points[start : end + 1], o.tags[start : end + 1])])
            start = end + 1
        name = face.get_glyph_name(g).decode("latin1") if named else ""
        glyphs.append([face.glyph.metrics.horiAdvance / unit, name, contours])
    codes = []
    for cmap in face.charmaps:
        if cmap.encoding in (ft.FT_ENCODING_ADOBE_CUSTOM, ft.FT_ENCODING_ADOBE_STANDARD):
            face.set_charmap(cmap)
            codes = [face.get_char_index(c) for c in range(256)]
    print(json.dumps([face.units_per_EM, codes, glyphs]))
