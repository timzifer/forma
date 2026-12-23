// Finds the words of texts with the ICU of Node. Reads JSON, a list of [language,
// text], and writes the version of ICU and the places in UTF-16 where words begin.
const texts = JSON.parse(require('fs').readFileSync(0, 'utf8'));
const by = {};
const out = texts.map(([lang, text]) => {
  const s = by[lang] ??= new Intl.Segmenter(lang, { granularity: 'word' });
  return Array.from(s.segment(text), (x) => x.index);
});
process.stdout.write(JSON.stringify({ version: process.versions.icu, words: out }));
