# 0006: fonts for programs in modules of their own

- Status: accepted
- Date: 2026-12-23

## Context

cera draws the text of PDF files that do not carry their fonts, and figure draws text without asking for a font. Both
took the files from go-opentype/fonts. It is one module of 68 MB with fifty families; they use twelve, and only
documents in Chinese, Japanese and Korean need the three large ones.

## Decision

Two modules hold font files and nothing else: `forma/fonts` with Arimo, Cousine, Tinos, Go, Noto Sans, Noto Sans Arabic,
Noto Sans Devanagari and Noto Emoji, and `forma/fonts/cjk` with Noto Sans JP, KR and SC. Each family is a package with
the files as `[]byte`. A program has in it what it imports, and the modules download apart.

The files are those of Google Fonts and of the Go project, each with its license. The bold fonts of Arimo, which there is
only as a variable font, are made by `fonts/gen/bold.py`.

Package `font` and the layout do not know of them: a program says which fonts it uses.

## Consequences

- A clone of the repository has 47 MB more, most of it CJK. The modules can move to a repository of their own; only
  import paths would change.
