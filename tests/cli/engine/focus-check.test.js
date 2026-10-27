/**
 * CLI Tests: focus fails when focus went nowhere
 */

const { test, describe } = require("../../helpers/capabilities").suite("core");
const assert = require('node:assert');
const { execSync } = require('node:child_process');
const { VIBIUM } = require('../../helpers');

// Fixture HTML set with `content`, not a data: URL: Firefox 159 blocks
// top-level data: navigation (#648). Scripts are block-scoped because every
// `content` call reuses the document, so a top-level const would throw.
const PAGE = '<input id="ok"><input id="hidden" style="display:none"><input id="off" disabled><div inert><input id="inert"></div>' +
  '<div id="plain">text</div><math><mi id="mi">x</mi></math><div id="tab" tabindex="0">tab</div>' +
  '<label id="lbl" for="x">label</label><input id="x">' +
  '<div id="redir" tabindex="0">redirects</div><input id="target">' +
  '<div id="wrap"><input id="inner"></div>' +
  '<div id="widget">widget</div><input id="widgetInput">' +
  '<div><legend id="stray2">beside a field</legend><input id="sib"></div>' +
  '<label id="lbl2" for="xc">custom</label><x-in id="xc"></x-in>' +
  '<input id="late" disabled>' +
  '<fieldset><legend id="ship">Ship</legend><input type="radio" name="s" id="sa"><input type="radio" name="s" id="sb" checked></fieldset>' +
  '<div id="throws" tabindex="0">throws</div>' +
  '<div id="ed" contenteditable="true"><p id="para">para</p></div>' +
  '<script>{ const $ = (id) => document.getElementById(id);' +
  '$("redir").addEventListener("focus", () => $("target").focus());' +
  // A component whose focus() forwards to its own input.
  '$("widget").focus = () => $("widgetInput").focus();' +
  '$("throws").focus = () => { throw new Error("no focus here"); };' +
  // A form-associated custom control that hands focus to its inner input.
  'if (!customElements.get("x-in")) customElements.define("x-in", class extends HTMLElement { static formAssociated = true;' +
  'constructor() { super(); this.attachShadow({ mode: "open", delegatesFocus: true }).innerHTML = "<input id=xi>"; } }); }</script>';
// Inside a shadow root, document.activeElement is the host, not the element.
const SHADOW = '<div id="host"></div><script>document.getElementById("host").attachShadow({ mode: "open" })' +
  '.innerHTML = "<input id=inner><input id=innerOff disabled>";</script>';

function cli(args) {
  return execSync(`${VIBIUM} --headless ${args}`, { encoding: 'utf-8', timeout: 30000 });
}

function active() {
  return cli(`eval "document.activeElement.id"`).trim();
}

describe('CLI: focus checks that focus moved', () => {
  test('focusable elements report success and take focus', () => {
    cli(`content '${PAGE}'`);
    for (const id of ['ok', 'tab']) {
      assert.match(cli(`focus "#${id}"`), /Focused/);
      assert.strictEqual(active(), id);
    }
  });

  test('hidden, disabled and non-focusable elements fail after the timeout', () => {
    cli(`content '${PAGE}'`);
    cli('focus "#ok"');
    for (const id of ['hidden', 'off', 'inert', 'plain', 'mi']) {
      assert.throws(() => cli(`focus "#${id}" --timeout 1s`), /timeout after 1s: element did not take focus; focus is still on input#ok/, id);
      assert.strictEqual(active(), 'ok', `${id} must not move focus`);
    }
  });

  test('a legend outside a fieldset fails even beside a focused field', () => {
    cli(`content '${PAGE}'`);
    cli('focus "#sib"');
    assert.throws(() => cli('focus "#stray2" --timeout 1s'), /did not take focus; focus is still on input#sib/);
  });

  test('waits for an element that becomes focusable', () => {
    cli(`content '${PAGE}'`);
    // Long enough that the first try almost always finds it disabled.
    cli(`eval "setTimeout(() => { document.getElementById('late').disabled = false; }, 2000); 1"`);
    assert.match(cli('focus "#late" --timeout 5s'), /Focused/);
    assert.strictEqual(active(), 'late');
  });

  test('focus that lands on another element on purpose succeeds, again too', () => {
    cli(`content '${PAGE}'`);
    cli('focus "#ok"');
    for (let i = 0; i < 2; i++) {
      assert.match(cli('focus "#lbl"'), /Focused/);
      assert.strictEqual(active(), 'x');
    }
    for (let i = 0; i < 2; i++) assert.match(cli('focus "#lbl2"'), /Focused/);
    for (let i = 0; i < 2; i++) {
      assert.match(cli('focus "#widget"'), /Focused/);
      assert.strictEqual(active(), 'widgetInput');
    }
    cli('focus "#ok"');
    for (let i = 0; i < 2; i++) assert.match(cli('focus "#redir"'), /Focused/);
  });

  test('a paragraph inside a focused editor succeeds', () => {
    cli(`content '${PAGE}'`);
    cli('focus "#ed"');
    assert.match(cli('focus "#para"'), /Focused/);
    assert.strictEqual(active(), 'ed');
    // Focus on the page, not the editor, does not count.
    cli('focus "#ok"');
    assert.throws(() => cli('focus "#para" --timeout 1s'), /did not take focus; focus is still on input#ok/);
    // Nothing focused: the body is an ancestor too, but not the editor.
    cli(`eval "document.activeElement.blur(); 1"`);
    assert.throws(() => cli('focus "#para" --timeout 1s'), /did not take focus; focus is still on body/);
  });

  test('a legend whose fieldset already holds focus succeeds', () => {
    cli(`content '${PAGE}'`);
    cli('focus "#sb"');
    for (let i = 0; i < 2; i++) assert.match(cli('focus "#ship"'), /Focused/);
  });

  test('a focus() override that throws fails without waiting', () => {
    cli(`content '${PAGE}'`);
    const t = Date.now();
    assert.throws(() => cli('focus "#throws"'), /focus\(\) threw: Error: no focus here/);
    assert.ok(Date.now() - t < 10000, `took ${Date.now() - t}ms`);
  });

  test('an element that already holds focus inside it succeeds', () => {
    cli(`content '${PAGE}'`);
    cli('focus "#inner"');
    assert.match(cli('focus "#wrap"'), /Focused/);
    assert.strictEqual(active(), 'inner');
    assert.match(cli('focus "body"'), /Focused/);
  });

  test('an element in a shadow root is checked against its own root', () => {
    cli(`content '${SHADOW}'`);
    const inner = () => cli(`eval "document.getElementById('host').shadowRoot.activeElement?.id ?? 'none'"`).trim();
    assert.match(cli('focus "#host >> #inner"'), /Focused/);
    assert.strictEqual(inner(), 'inner');
    // Already focused, so focus does not move: only the element's own state shows it took.
    assert.match(cli('focus "#host >> #inner"'), /Focused/);
    assert.throws(() => cli('focus "#host >> #innerOff" --timeout 1s'), /did not take focus/);
    assert.strictEqual(inner(), 'inner');
  });
});
