// Prints the version of Chromium.
const { chromium } = require('playwright');

(async () => {
  const browser = await chromium.launch();
  console.log(browser.version());
  await browser.close();
})();
