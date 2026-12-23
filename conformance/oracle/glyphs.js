// Draws glyphs with Chromium in a grid of 160 pixels, each with its origin at
// 20, 120. Prints the version of Chromium.
//
// Usage: node glyphs.js cases.json out.png
const fs = require('fs');
const { chromium } = require('playwright');

(async () => {
  const cases = JSON.parse(fs.readFileSync(process.argv[2]));
  const names = [...new Set(cases.map(c => c.font))];
  const browser = await chromium.launch({ args: ['--font-render-hinting=none', '--disable-lcd-text'] });
  const page = await browser.newPage({ viewport: { width: 1600, height: 800 } });
  const faces = names.map((f, i) =>
    `@font-face{font-family:F${i};src:url(data:font/ttf;base64,${fs.readFileSync(f).toString('base64')})}`).join('\n');
  await page.setContent(`<style>${faces} body{margin:0} canvas{display:block}</style><canvas id=c width=1600 height=${Math.ceil(cases.length / 10) * 160}></canvas>`);
  const url = await page.evaluate(async ({ cases, names }) => {
    for (const i of names.keys()) await document.fonts.load(`20px F${i}`);
    const c = document.getElementById('c'), g = c.getContext('2d', { willReadFrequently: true });
    g.fillStyle = 'white';
    g.fillRect(0, 0, c.width, c.height);
    g.fillStyle = 'black';
    cases.forEach((x, i) => {
      g.font = `${x.size}px F${names.indexOf(x.font)}`;
      g.fillText(x.text, i % 10 * 160 + 20, Math.floor(i / 10) * 160 + 120);
    });
    return c.toDataURL('image/png');
  }, { cases, names });
  fs.writeFileSync(process.argv[3], Buffer.from(url.split(',')[1], 'base64'));
  console.log(browser.version());
  await browser.close();
})();
