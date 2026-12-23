# 0005: package font reads what PDF files embed, and makes subsets

- Status: accepted
- Date: 2026-12-23

## Context

cera reads the fonts of PDF files, and writes subsets of fonts into them. It did both with go-opentype, next to forma:
two readers of fonts in one program, which did not always agree about a glyph.

PDF files embed fonts without the tables of OpenType: Type 1 programs and CFF programs.

## Decision

`font.ParseCFF` and `font.ParseType1` give a `font.Font` like any other. It has no characters: glyphs are found by
`GlyphByName`, `GlyphByCode` (the encoding built into the font) and `GlyphByCID`. The matrix of a font is applied, also
where the parts of a CID-keyed font have their own: outlines are always in `UnitsPerEm`. In OpenType fonts the matrix is
not used, as HarfBuzz does.

`Font.SubsetCFF` keeps the numbers of the glyphs and empties the others. So names, codes, CIDs and the private
dictionaries stay as they are. It works for CID-keyed fonts too, and leaves out the subroutines that nothing calls.
`Font.SubsetTrueType` numbers the glyphs anew, as a PDF file can say which code has which glyph.

A variable font is subset at its position, with whole units. There is no function that writes all of a variable font as
a static one: nobody needs the file, as a `font.Font` at a position does all that a static font does.

`shaping.Substitute` applies one feature to one glyph, for vertical text in PDF files.

## Consequences

- Widths of bare programs are found by running the programs of all glyphs, once, when the first one is asked for.
- The predefined encoding of CFF for small capitals ("Expert") gives no glyphs.
- Type 1 fonts with several masters are drawn at the weights in the file.
- FreeType is one more reference of the conformance tests.
