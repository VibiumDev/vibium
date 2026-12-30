/**
 * JS Library Tests: Element Interaction
 * Tests click, dblclick, fill, type, press, clear, set, unset,
 * selectOption, hover, focus, tap, scrollIntoView, dispatchEvent.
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

// --- Checkpoint test: Login flow ---

describe('Interaction: Checkpoint', () => {
  test('login flow: fill + click', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/login');

    const username = await vibe.find({ css: '#username' });
    await username.fill('tomsmith');

    const password = await vibe.find({ css: '#password' });
    await password.fill('SuperSecretPassword!');

    const loginBtn = await vibe.find({ css: 'button[type="submit"]' });
    await loginBtn.click();

    await vibe.waitForURL('**/secure');
    const url = await vibe.url();
    assert.ok(url.includes('/secure'), `Should be on /secure page, got: ${url}`);
  });

  test('checkbox: set and unset', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/checkboxes');

    const first = await vibe.find({ css: 'input[type="checkbox"]' });

    // First checkbox starts unchecked
    await first.set();
    await first.set(false);
    assert.strictEqual(await first.isSet(), false);
    await first.set(true);
    assert.strictEqual(await first.isSet(), true, 'First checkbox should be checked');

    // Uncheck it
    await first.unset();
    assert.strictEqual(await first.isSet(), false, 'First checkbox should be unchecked');
  });

  test('checkbox found by role: set and unset', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/checkboxes');

    const first = await vibe.find({ role: 'checkbox' });

    await first.set();
    assert.strictEqual(await first.isSet(), true);
    await first.unset();
    assert.strictEqual(await first.isSet(), false);
  });

  test('hover reveals hidden content', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/hovers');

    const figures = await vibe.findAll({ css: '.figure' });
    await figures[0].hover();

    // Poll for CSS transition to complete (opacity 0 → 1)
    const visible = await vibe.evaluate(`new Promise(resolve => {
      const check = () => {
        const caption = document.querySelector('.figure .figcaption');
        const style = window.getComputedStyle(caption);
        if (style.opacity !== '0' && style.display !== 'none') {
          resolve(true);
        } else {
          requestAnimationFrame(check);
        }
      };
      check();
      setTimeout(() => resolve(false), 5000);
    })`);

    assert.ok(visible, 'Hovering should reveal caption');
  });
});

// --- Individual interaction tests ---

describe('Interaction: Click variants', () => {
  test('click navigates via link', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL);

    const link = await vibe.find({ css: 'a[href="/login"]' });
    await link.click();

    await vibe.waitForURL('**/login');
    const url = await vibe.url();
    assert.ok(url.includes('/login'), `Should navigate to /login, got: ${url}`);
  });

  test('dblclick selects text', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/example');

    const h1 = await vibe.find({ css: 'h1' });
    await h1.dblclick();

    // Double-clicking on text should select it
    const selectedText = await vibe.evaluate(`
      window.getSelection().toString();
    `);
    assert.ok(selectedText.length > 0, 'Double-click should select text');
  });
});

describe('Interaction: Input methods', () => {
  test('fill clears and enters text', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/login');

    const username = await vibe.find({ css: '#username' });
    await username.fill('firstvalue');
    await username.fill('secondvalue');

    const value = await vibe.evaluate(`
      document.getElementById('username').value;
    `);
    assert.strictEqual(value, 'secondvalue', 'fill() should clear and replace text');
  });

  test('type appends text', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/inputs');

    const input = await vibe.find({ css: 'input' });
    await input.type('123');
    await input.type('45');

    const value = await vibe.evaluate(`
      document.querySelector('input').value;
    `);
    assert.strictEqual(value, '12345', 'type() should append text');
  });

  test('clear removes text', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/login');

    const username = await vibe.find({ css: '#username' });
    await username.fill('sometext');
    await username.clear();

    const value = await vibe.evaluate(`
      document.getElementById('username').value;
    `);
    assert.strictEqual(value, '', 'clear() should empty the input');
  });

  test('press sends key events', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/login');

    const username = await vibe.find({ css: '#username' });
    await username.fill('tomsmith');

    const password = await vibe.find({ css: '#password' });
    await password.fill('SuperSecretPassword!');

    // Press Enter to submit instead of clicking
    await password.press('Enter');

    await vibe.waitForURL('**/secure');
    const url = await vibe.url();
    assert.ok(url.includes('/secure'), `Enter should submit form, got: ${url}`);
  });
});

describe('Interaction: Select', () => {
  test('selectOption changes dropdown value', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/dropdown');

    const dropdown = await vibe.find({ css: '#dropdown' });
    await dropdown.selectOption('2');

    const value = await vibe.evaluate(`
      document.getElementById('dropdown').value;
    `);
    assert.strictEqual(value, '2', 'selectOption should set dropdown value');
  });

  test('selectOption by label picks the matched option with duplicate values (#921)', async () => {
    const vibe = await bro.page();
    await vibe.setContent('<select id="s"><option value="x">Apple</option><option value="x">Banana</option></select>');
    await (await vibe.find({ css: '#s' })).selectOption('Banana');
    const idx = await vibe.evaluate("document.querySelector('#s').selectedIndex");
    assert.strictEqual(idx, 1, 'Banana (index 1) must be selected, not the first option sharing value "x"');
  });

  test('selectOption replaces the selection on a multiple select', async () => {
    const vibe = await bro.page();
    await vibe.setContent('<select id="m" multiple><option value="a" selected>A</option><option value="b">B</option><option value="c">C</option></select>');
    await (await vibe.find({ css: '#m' })).selectOption('c');
    const picked = await vibe.evaluate("Array.from(document.querySelector('#m').selectedOptions).map(o => o.value).join(',')");
    assert.strictEqual(picked, 'c', 'the option selected before must be deselected');
  });
});

describe('Interaction: Focus', () => {
  test('focus sets active element', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/login');

    const username = await vibe.find({ css: '#username' });
    await username.focus();

    const activeId = await vibe.evaluate(`
      document.activeElement ? document.activeElement.id : '';
    `);
    assert.strictEqual(activeId, 'username', 'focus() should set active element');
  });
});

describe('Interaction: Scroll', () => {
  test('scrollIntoView scrolls to element', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL);

    // The footer is below the fold
    const footer = await vibe.find({ css: '#page-footer' });
    await footer.scrollIntoView();

    const inView = await vibe.evaluate(`(() => {
      const footer = document.getElementById('page-footer');
      const rect = footer.getBoundingClientRect();
      return rect.top >= 0 && rect.top < window.innerHeight;
    })()`);

    assert.ok(inView, 'scrollIntoView should bring element into viewport');
  });
});

describe('Interaction: findAll index bug fix', () => {
  test('findAll().nth(1).click() acts on correct element', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/checkboxes');

    const checkboxes = await vibe.findAll({ css: 'input[type="checkbox"]' });
    assert.strictEqual(checkboxes.length, 2, 'Should find 2 checkboxes');

    // Second checkbox starts checked
    const secondChecked = await vibe.evaluate(`
      document.querySelectorAll('input[type="checkbox"]')[1].checked;
    `);
    assert.strictEqual(secondChecked, true, 'Second checkbox starts checked');

    // Click the second one (index 1) to uncheck it
    await checkboxes[1].click();

    const afterClick = await vibe.evaluate(`
      document.querySelectorAll('input[type="checkbox"]')[1].checked;
    `);
    assert.strictEqual(afterClick, false, 'nth(1).click() should toggle second checkbox');

    // First checkbox should be unchanged
    const firstUnchanged = await vibe.evaluate(`
      document.querySelectorAll('input[type="checkbox"]')[0].checked;
    `);
    assert.strictEqual(firstUnchanged, false, 'First checkbox should be unchanged');
  });
});

describe('Interaction: dispatchEvent', () => {
  test('dispatchEvent fires custom event', async () => {
    const vibe = await bro.page();
    await vibe.go(baseURL + '/example');

    // Set up an event listener
    await vibe.evaluate(`
      window.__eventFired = false;
      document.querySelector('h1').addEventListener('click', () => {
        window.__eventFired = true;
      });
    `);

    const h1 = await vibe.find({ css: 'h1' });
    await h1.dispatchEvent('click', { bubbles: true });

    const fired = await vibe.evaluate(`
      window.__eventFired;
    `);
    assert.strictEqual(fired, true, 'dispatchEvent should fire the event');
  });
});

// --- Regression: fill/select edge cases (#117, #140) ---

describe('Interaction: fill/select regressions', () => {
  // Set via setContent, not a data: URL: Firefox 159 blocks top-level data:
  // navigation (#648).
  const FORM =
    '<input id="i" type="text">' +
    '<textarea id="t"></textarea>' +
    '<select id="s"><option value="">--</option><option value="CA">California</option></select>';

  test('fill works on <textarea> (no "Illegal invocation") (#117)', async () => {
    const vibe = await bro.page();
    await vibe.setContent(FORM);
    await vibe.find({ css: '#t' }).fill('hello textarea');
    const value = await vibe.evaluate(`document.querySelector('#t').value`);
    assert.strictEqual(value, 'hello textarea', 'textarea should be filled');
  });

  test('selectOption rejects when no option matches (#140)', async () => {
    const vibe = await bro.page();
    await vibe.setContent(FORM);
    await assert.rejects(
      () => vibe.find({ css: '#s' }).selectOption('NoSuchValue'),
      /option/i,
      'selectOption should error instead of silently no-op',
    );
  });

  test('selectOption matches by visible label (#140)', async () => {
    const vibe = await bro.page();
    await vibe.setContent(FORM);
    await vibe.find({ css: '#s' }).selectOption('California');
    const value = await vibe.evaluate(`document.querySelector('#s').value`);
    assert.strictEqual(value, 'CA', 'label "California" should select value "CA"');
  });
});
