"""Packs fonts as WOFF and WOFF2, with fontTools and Google's brotli.

Usage: woff.py outdir font...
Writes n.woff and n.woff2 for font n, and n.woff.ttf and n.woff2.ttf, which are
what fontTools makes of them again. Of three fonts one
has the tables glyf and loca transformed, one hmtx too, and one only hmtx. Prints the version of fontTools and of brotli.
"""
import sys

import brotli
import fontTools
from fontTools.ttLib import TTFont
from fontTools.ttLib.woff2 import WOFF2FlavorData

keep = {"recalcBBoxes": False, "recalcTimestamp": False}
transformed = (["glyf", "loca"], ["glyf", "loca", "hmtx"], ["hmtx"])
out = sys.argv[1]
for i, path in enumerate(sys.argv[2:]):
    for flavor in ("woff", "woff2"):
        name = f"{out}/{i}.{flavor}"
        try:
            font = TTFont(path, lazy=True, **keep)
            font.flavor = flavor
            if flavor == "woff2":
                font.flavorData = WOFF2FlavorData(transformedTables=transformed[i % 3])
            font.save(name)
            font = TTFont(name, **keep)
            font.flavor = None
            font.save(name + ".ttf")
        except Exception as e:  # not every test font is sound
            print(path, flavor, repr(e)[:200], file=sys.stderr)
print(fontTools.version, brotli.__version__)
