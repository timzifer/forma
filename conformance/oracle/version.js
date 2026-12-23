// Prints the version of Chromium.
//
// With the argument check it fails unless Playwright is the one of
// package.json and its browser starts and is the one that belongs to it.
const fs = require('fs');
const path = require('path');

(async () => {
  const { chromium } = require('playwright');
  const browser = await chromium.launch();
  const version = browser.version();
  await browser.close();
  if (process.argv[2] === 'check') {
    const want = require('./package.json').dependencies.playwright;
    const got = require('playwright/package.json').version;
    if (got !== want) throw new Error(`Playwright ${got}, want ${want}`);
    const core = path.dirname(require.resolve('playwright-core/package.json', { paths: [require.resolve('playwright')] }));
    const { browsers } = JSON.parse(fs.readFileSync(path.join(core, 'browsers.json')));
    const own = browsers.find(b => b.name === 'chromium').browserVersion;
    if (version !== own) throw new Error(`Chromium ${version}, want ${own}, the one of Playwright ${got}`);
  }
  console.log(version);
})().catch(err => {
  console.error(err.message);
  process.exit(1);
});
