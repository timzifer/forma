// Lays out texts with Chromium and writes where each character is.
// Prints the version of Chromium.
//
// Usage: node browser.js cases.json result.json
// Cases are {fonts: [{name, path}], cases: [{text, size, width, css, dir, lang}]}.
const fs = require('fs');
const { chromium } = require('playwright');

(async () => {
  const input = JSON.parse(fs.readFileSync(process.argv[2]));
  const browser = await chromium.launch({ args: ['--font-render-hinting=none', '--disable-lcd-text'] });
  const page = await browser.newPage({ viewport: { width: 1200, height: 800 } });
  const faces = input.fonts.map(f =>
    `@font-face{font-family:"${f.name}";src:url(data:font/ttf;base64,${fs.readFileSync(f.path).toString('base64')})}`).join('\n');
  await page.setContent(`<meta charset=utf-8><style>${faces}
    body{margin:0} #t{position:absolute;left:0;top:0;white-space:pre-wrap;overflow-wrap:anywhere;text-rendering:geometricPrecision;
    font-family:${input.fonts.map(f => `"${f.name}"`).join(',')}}</style><div id=t></div>`);
  await page.evaluate(names => Promise.all(names.map(n => document.fonts.load(`20px "${n}"`))), input.fonts.map(f => f.name));
  const out = await page.evaluate(cases => {
    const t = document.getElementById('t');
    const range = document.createRange();
    return cases.map(c => {
      t.style.cssText = `font-size:${c.size}px;inline-size:${c.width ? c.width + 'px' : 'max-content'};${c.css || ''}`;
      t.dir = c.dir || 'auto';
      t.lang = c.lang || '';
      t.style.unicodeBidi = 'plaintext';
      t.textContent = c.text;
      const node = t.firstChild, chars = [];
      if (node) for (let i = 0; i < c.text.length;) {
        const n = c.text.codePointAt(i) > 0xFFFF ? 2 : 1;
        range.setStart(node, i);
        range.setEnd(node, i + n);
        const r = range.getClientRects();
        const b = r[r.length - 1];
        chars.push(b ? [b.left, b.right, b.top, b.bottom] : null);
        i += n;
      }
      const box = t.getBoundingClientRect();
      return { chars, width: box.width, height: box.height };
    });
  }, input.cases);
  fs.writeFileSync(process.argv[3], JSON.stringify(out));
  console.log(browser.version());
  await browser.close();
})();
