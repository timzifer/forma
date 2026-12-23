#!/usr/bin/env python3
"""Makes the bold fonts of Arimo from the variable ones, with fontTools 4.69.1.

    python3 gen/bold.py
"""
import pathlib

from fontTools.ttLib import TTFont
from fontTools.varLib import instancer

here = pathlib.Path(__file__).resolve().parent.parent / "arimo"
for src, dst in ("arimo.ttf", "arimo-bold.ttf"), ("arimo-italic.ttf", "arimo-bolditalic.ttf"):
    font = TTFont(here / src, recalcTimestamp=False)
    instancer.instantiateVariableFont(font, {"wght": 700}, inplace=True, updateFontNames=True)
    font.save(here / dst)
