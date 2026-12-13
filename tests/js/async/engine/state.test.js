/**
 * JS Library Tests: Element State + Waiting
 * Tests el.text, innerText, html, value, attr, bounds, isVisible, isHidden,
 * isEnabled, isSet, isEditable, eval, screenshot, waitForFunction.
 * Also tests page.wait, page.waitForFunction.
 */

const { test, describe, before, after } = require("../../../helpers/capabilities").suite("core");
const assert = require('node:assert');

const { browser } = require('../../../../clients/javascript/dist');
const { createTestServer } = require('../../../helpers/test-server');

let server, baseURL, bro;

before(async () => {
  ({ server, baseURL } = await createTestServer());
  bro = await browser.start({ headless: true });
});

after(async () => {
  await bro.stop();
  if (server) server.close();
});

// --- Element State ---

describe('Element State: text and content', () => {
  test('text() returns textContent', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const h1 = await vibe.find({ css: 'h1' });
    const text = await h1.text();
    assert.strictEqual(text, 'Example Domain');
  });

  test('innerText() returns rendered text', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const h1 = await vibe.find({ css: 'h1' });
    const text = await h1.innerText();
    assert.strictEqual(text, 'Example Domain');
  });

  test('html() returns innerHTML', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const h1 = await vibe.find({ css: 'h1' });
    const html = await h1.html();
    assert.strictEqual(html, 'Example Domain');
  });

  test('value() returns input value', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/login`);

    const input = await vibe.find({ css: '#username' });
    await input.fill('testuser');
    const val = await input.value();
    assert.strictEqual(val, 'testuser');
  });
});

describe('Element State: attributes', () => {
  test('attr() returns attribute value', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const link = await vibe.find({ css: 'a' });
    const href = await link.attr('href');
    assert.ok(href.includes('/more-information'), `href should contain /more-information, got: ${href}`);
  });

  test('attr() returns null for missing attribute', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const h1 = await vibe.find({ css: 'h1' });
    const val = await h1.attr('data-nonexistent');
    assert.strictEqual(val, null);
  });

  test('getAttribute() is an alias for attr()', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const link = await vibe.find({ css: 'a' });
    const attr = await link.attr('href');
    const getAttribute = await link.getAttribute('href');
    assert.strictEqual(attr, getAttribute);
  });
});

describe('Element State: bounds', () => {
  test('bounds() returns bounding box', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const h1 = await vibe.find({ css: 'h1' });
    const box = await h1.bounds();
    assert.ok(typeof box.x === 'number', 'x should be a number');
    assert.ok(typeof box.y === 'number', 'y should be a number');
    assert.ok(box.width > 0, 'width should be > 0');
    assert.ok(box.height > 0, 'height should be > 0');
  });

  test('boundingBox() is an alias for bounds()', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const h1 = await vibe.find({ css: 'h1' });
    const bounds = await h1.bounds();
    const boundingBox = await h1.boundingBox();
    assert.deepStrictEqual(bounds, boundingBox);
  });
});

describe('Element State: visibility', () => {
  test('isVisible() returns true for visible element', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const h1 = await vibe.find({ css: 'h1' });
    const visible = await h1.isVisible();
    assert.strictEqual(visible, true);
  });

  test('isHidden() returns false for visible element', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const h1 = await vibe.find({ css: 'h1' });
    const hidden = await h1.isHidden();
    assert.strictEqual(hidden, false);
  });
});

describe('Element State: enabled/checked/editable', () => {
  test('isEnabled() returns true for enabled input', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/login`);

    const input = await vibe.find({ css: '#username' });
    const enabled = await input.isEnabled();
    assert.strictEqual(enabled, true);
  });

  test('isEnabled() reflects aria-disabled and a disabled fieldset (#919)', async () => {
    const vibe = await bro.page();
    await vibe.setContent(
      '<button id="aria" aria-disabled="true">A</button>' +
      '<fieldset disabled><input id="fs"></fieldset>' +
      '<button id="ok">B</button>'
    );
    assert.strictEqual(await (await vibe.find({ css: '#aria' })).isEnabled(), false,
      'aria-disabled must read as not enabled');
    assert.strictEqual(await (await vibe.find({ css: '#fs' })).isEnabled(), false,
      'an input in a disabled fieldset must read as not enabled');
    assert.strictEqual(await (await vibe.find({ css: '#ok' })).isEnabled(), true,
      'a plain button stays enabled');
  });

  test('isSet() returns state of checkbox', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/checkboxes`);

    const checkboxes = await vibe.findAll({ css: 'input[type="checkbox"]' });
    // First checkbox is unchecked, second is checked
    const firstChecked = await checkboxes[0].isSet();
    const secondChecked = await checkboxes[1].isSet();
    assert.strictEqual(firstChecked, false, 'First checkbox should be unchecked');
    assert.strictEqual(secondChecked, true, 'Second checkbox should be checked');
  });

  test('isEditable() returns true for editable input', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/login`);

    const input = await vibe.find({ css: '#username' });
    const editable = await input.isEditable();
    assert.strictEqual(editable, true);
  });
});

describe('Element State: screenshot', () => {
  test('screenshot() returns a PNG buffer', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const link = await vibe.find({ css: 'a' });
    const buf = await link.screenshot();
    assert.ok(buf.length > 0, 'Screenshot buffer should not be empty');
    // PNG magic bytes
    assert.ok(buf[0] === 0x89 && buf[1] === 0x50 && buf[2] === 0x4e && buf[3] === 0x47,
      'Screenshot should be a PNG');
  });
});

// --- Page-level Waiting ---

describe('Page Waiting', () => {
  test('find(selector) auto-waits for element', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const h1 = await vibe.find({ css: 'h1' });
    assert.ok(h1, 'find should return an element (auto-waits)');
    const text = await h1.text();
    assert.strictEqual(text, 'Example Domain');
  });

  test('wait(ms) delays execution', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const start = Date.now();
    await vibe.wait(200);
    const elapsed = Date.now() - start;
    assert.ok(elapsed >= 150, `Should wait at least 150ms, waited ${elapsed}ms`);
  });

  test('waitForFunction(fn) resolves when function returns truthy', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const result = await vibe.waitForFunction('() => document.querySelector("h1") !== null');
    assert.ok(result, 'waitForFunction should return truthy value');
  });

  test('waitUntil(fn) still works as a deprecated alias (#304)', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const result = await vibe.waitUntil('() => document.querySelector("h1") !== null');
    assert.ok(result, 'waitUntil alias should return truthy value');
  });

  test('waitUntil(bare expression) resolves, not just functions (#123)', async () => {
    const vibe = await bro.page();
    await vibe.setContent('<h1>hi</h1>');

    // A bare boolean expression (no "() =>") previously always timed out.
    const result = await vibe.waitForFunction(`document.readyState === 'complete'`, { timeout: 3000 });
    assert.ok(result, 'bare-expression waitForFunction should resolve');
  });
});

// --- Fluent Chaining with State ---

describe('Fluent chaining: state methods', () => {
  test('find().text() chains fluently', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const text = await vibe.find({ css: 'h1' }).text();
    assert.strictEqual(text, 'Example Domain');
  });

  test('find().attr() chains fluently', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const href = await vibe.find({ css: 'a' }).attr('href');
    assert.ok(href.includes('/more-information'));
  });

  test('find().isVisible() chains fluently', async () => {
    const vibe = await bro.page();
    await vibe.go(`${baseURL}/example`);

    const visible = await vibe.find({ css: 'h1' }).isVisible();
    assert.strictEqual(visible, true);
  });
});

// --- Checkpoint ---

describe('Element State Checkpoint', () => {
  test('full checkpoint: state queries + waiting + screenshot', async () => {
    const vibe = await bro.newPage();
    await vibe.go(`${baseURL}/example`);

    const link = await vibe.find({ css: 'a' });
    const linkText = await link.text();
    console.log('text:', linkText);
    assert.ok(linkText.length > 0, 'link text should not be empty');

    console.log('attr:', await link.attr('href'));
    assert.ok((await link.attr('href')).includes('/more-information'));

    console.log('isVisible:', await link.isVisible());
    assert.strictEqual(await link.isVisible(), true);

    console.log('isHidden:', await link.isHidden());
    assert.strictEqual(await link.isHidden(), false);

    console.log('bounds:', await link.bounds());
    const box = await link.bounds();
    assert.ok(box.width > 0 && box.height > 0);

    const h1 = await vibe.find({ css: 'h1' });
    console.log('html:', await h1.html());
    assert.strictEqual(await h1.html(), 'Example Domain');

    // Wait for element (find auto-waits)
    await vibe.find({ css: 'h1' });

    // Element screenshot
    const buf = await link.screenshot();
    console.log('screenshot length:', buf.length);
    assert.ok(buf.length > 0);

    console.log('Element state checkpoint passed');
  });
});
