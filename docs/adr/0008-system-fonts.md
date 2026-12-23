# 0008: the fonts of the system

- Status: accepted
- Date: 2026-12-23

## Context

A desktop program had to bring fonts, large ones for Chinese, Japanese and Korean. cera has a search by name in
`fonts/system`, which is no help for a character that a font lacks.

## Decision

Package `system` belongs to the module `forma`, as it needs the standard library only. The engine does not know of it.

- **Reading.** The font files in the directories of the platform are listed, and `head`, `maxp`, `name`, `OS/2`, `post`
  and `fvar` read of each, on all processors. `cmap` is read when a search for a character gets to the font, and kept as a
  set of bits. Only fonts that are used are read as a whole; they stay in memory, so that a font has one identity for the
  caches of engines.
- **By style** it chooses as CSS Fonts 4 does, with variable fonts at the weight and width asked for.
- **For characters** it tries the families of the query, then a list of what Windows, macOS and Linux use for a script, then
  every font. The rule for whether a font has a character is that of the engine. Han characters follow the language, or
  the script around them if none is given.
- **No configuration.** The directories in `fonts.conf` are respected, the rules of fontconfig are not: it has a language of
  its own for them. Neither are fonts that Windows registers elsewhere than in its two directories.

## Consequences

- With 382 fonts the list takes 7 ms and 0.2 MB, and looking into all of them for a character 20 ms once, with the files in
  the cache of the operating system.
- Style and characters agree with fontconfig for all of these fonts (`TestSystem`). It gives control characters without a
  shape no place, forma does.
- The lists of families need care when platforms change their fonts. A family that is missing costs time, not
  characters.
- `font.Font.Characters` is new, and lists what a font has.
