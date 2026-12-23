// Draws HTML with Chromium. Prints the version of Chromium.
//
// Usage: node page.js page.json out.png
// The page is {fonts: [{name, path}], html, width, height}.
const fs = require('fs');
const { chromium } = require('playwright');

(async () => {
  const p = JSON.parse(fs.readFileSync(process.argv[2]));
  const browser = await chromium.launch({ args: ['--font-render-hinting=none', '--disable-lcd-text'] });
  const page = await browser.newPage({ viewport: { width: p.width, height: p.height } });
  const faces = p.fonts.map(f =>
    `@font-face{font-family:"${f.name}";src:url(data:font/ttf;base64,${fs.readFileSync(f.path).toString('base64')})}`).join('\n');
  await page.setContent(`<meta charset=utf-8><style>${faces} body{margin:0;background:white;color:black;
    font-family:${p.fonts.map(f => `"${f.name}"`).join(',')}} div{position:absolute;white-space:pre-wrap;text-rendering:geometricPrecision}</style>${p.html}`);
  await page.evaluate(names => Promise.all(names.map(n => document.fonts.load(`20px "${n}"`))), p.fonts.map(f => f.name));
  await page.screenshot({ path: process.argv[3] });
  console.log(browser.version());
  await browser.close();
})();
