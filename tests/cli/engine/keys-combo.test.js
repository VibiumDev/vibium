/**
 * CLI Tests: keys refuses an unknown key without leaving modifiers held
 */

const { test, describe, before, after } = require("../../helpers/capabilities").suite("core");
const assert = require('node:assert');
const { execSync } = require('node:child_process');
const { VIBIUM } = require('../../helpers');

// Fixture HTML set with `content`, not a data: URL: Firefox 159 blocks
// top-level data: navigation (#648).
const PAGE = '<input id="t"><button id="b">b</button><pre id="log"></pre>' +
  '<script>document.getElementById("b").addEventListener("click", (e) => ' +
  'document.getElementById("log").textContent += "click ctrl=" + e.ctrlKey);</script>';

// A key left held would leak into every later command in the session, so
// this runs under its own session.
const ENV = { ...process.env, VIBIUM_SESSION: `keys-combo-${process.pid}` };

function cli(args) {
  return execSync(`${VIBIUM} --headless ${args}`, { encoding: 'utf-8', timeout: 60000, env: ENV });
}

// stop exits 0 when nothing is running, so a failure here is real.
before(() => cli('stop'));
after(() => cli('stop'));

describe('CLI: keys combos', () => {
  // The first command cold-starts this file's own browser.
  test('an unknown key is refused by name and leaves no modifier held', { timeout: 120000 }, () => {
    cli(`content '${PAGE}'`);
    assert.throws(() => cli('keys "Control+Bogus"'), /unknown key "Bogus"/);
    cli('click "#b"');
    assert.strictEqual(cli('text "#log"').trim(), 'click ctrl=false');
    cli('type "#t" "abc"');
    assert.strictEqual(cli('value "#t"').trim(), 'abc');
  });

  test('a key the engine rejects partway leaves no modifier held', () => {
    cli(`content '${PAGE}'`);
    // Not ASCII, so it reaches the engine. Chrome rejects it after pressing
    // Control; Firefox checks first, so only Chrome exercises the release.
    assert.throws(() => cli('keys "Control+éé"'), /invalid argument/);
    cli('click "#b"');
    assert.strictEqual(cli('text "#log"').trim(), 'click ctrl=false');
  });

  test('press refuses an unknown key before clicking', () => {
    cli(`content '${PAGE}'`);
    let err;
    try { cli('press "Control+Bogus" "#b"'); } catch (e) { err = e; }
    assert.strictEqual(cli('text "#log"').trim(), '');
    assert.match(String(err), /unknown key "Bogus"/);
  });
});
