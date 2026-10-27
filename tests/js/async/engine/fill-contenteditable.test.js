/**
 * JS Library Tests: fill and clear on a contenteditable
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

describe('JS: fill and clear on a contenteditable', () => {
  test('fill types over the text and clear empties it', async () => {
    const vibe = await bro.page();
    await vibe.go('about:blank');
    await vibe.setContent('<div id="ce" contenteditable="true">old</div>');
    const ce = await vibe.find({ css: '#ce' });
    await ce.fill('new text');
    assert.strictEqual(await vibe.evaluate("document.getElementById('ce').textContent"), 'new text');
    await ce.clear();
    assert.strictEqual(await vibe.evaluate("document.getElementById('ce').textContent"), '');
  });

  test('fill through a locator that matches the old text', async () => {
    const vibe = await bro.page();
    await vibe.go('about:blank');
    await vibe.setContent('<div id="ce" contenteditable="true">old text</div>');
    await (await vibe.find({ css: 'div', text: 'old text' })).fill('new');
    assert.strictEqual(await vibe.evaluate("document.getElementById('ce').textContent"), 'new');
  });
});
