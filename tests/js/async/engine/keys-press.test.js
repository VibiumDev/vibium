/**
 * JS Library Tests: element.press refuses an unknown key before clicking
 */

const { test, describe, before, after } = require("../../../helpers/capabilities").suite("core");
const assert = require('node:assert');

const { browser } = require('../../../../clients/javascript/dist');

let bro;

before(async () => {
  bro = await browser.start({ headless: true });
});

after(async () => {
  await bro.stop();
});

describe('JS: element.press with an unknown key', () => {
  test('is refused by name and does not click', async () => {
    const vibe = await bro.page();
    await vibe.go('about:blank');
    await vibe.setContent('<button id="b">b</button><pre id="log"></pre>' +
      '<script>document.getElementById("b").addEventListener("click", () => ' +
      'document.getElementById("log").textContent += "click");</script>');
    const b = await vibe.find({ css: '#b' });
    await assert.rejects(b.press('Control+Bogus'), /unknown key "Bogus"/);
    assert.strictEqual(await vibe.evaluate("document.getElementById('log').textContent"), '');
  });
});
