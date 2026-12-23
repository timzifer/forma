# 0009: dictionaries for words without spaces

- Status: accepted
- Date: 2026-12-23

## Context

Thai, Lao, Khmer and Burmese have no spaces between words. UAX #14 leaves their line breaks to a dictionary, and without one
a paragraph has none but at spaces. ICU, and with it browsers, uses dictionaries; for Burmese and Thai it also
has a neural network, which neither Node's nor Chromium's build has.

## Decision

- **The algorithm of ICU** is written anew in `segment/dictionary.go`: the longest word that is followed by two
  others, and rules for what is no word. Another choice might be better here and there, but could not be checked against
  anything, and texts would break elsewhere than in browsers.
- **The words of ICU 79.1** are stored as a minimal automaton with four bytes for each arc. It is used as it is in the
  program, without being unpacked: 155 KB for Thai, 199 KB for Lao, 530 KB for Khmer, 305 KB for Burmese.
- **Opt in.** `Engine.Dictionaries` is empty at first. A dictionary that nobody imports is not in the program. They are packages
  of the module `forma` and not modules of their own, as they are small next to the fonts for these scripts.
- **Only within the text of a script.** Next to digits and other letters the rules of UAX #29 hold. ICU lets `Intl.Segmenter`
  join Thai with Latin letters and digits there.
- **Never within a character** as people see it, which ICU does before a few marks.

## Consequences

- Breaks are those of ICU 78.3 in 12,000 random texts of words, parts of words and errors (`TestWords`), and lines in Thai
  and Burmese those of Chromium in all of 800 paragraphs (`TestLayoutWords`). For Lao and Khmer Chromium has smaller
  dictionaries of its own, and divides compounds that ICU keeps.
- Words that are in no dictionary, such as names, can be divided wrongly, as in browsers. U+2060 prevents a break, U+200B
  allows one.
- Thai takes 20 percent longer to segment than with the rules alone, at 48 MB/s, and does not allocate.
- 29 Khmer and 111 Burmese words with joiners are left out: neither ICU nor forma could ever find them, as a joiner ends the
  text that is looked up.
