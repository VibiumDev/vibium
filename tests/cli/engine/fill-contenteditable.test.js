/**
 * CLI Tests: fill on a contenteditable types over its contents
 */

const { test, describe } = require("../../helpers/capabilities").suite("core");
const assert = require('node:assert');
const { execSync } = require('node:child_process');
const { VIBIUM } = require('../../helpers');

// Fixture HTML set with `content`, not a data: URL: Firefox 159 blocks
// top-level data: navigation (#648). Scripts are block-scoped because every
// `content` call reuses the document, so a top-level const would throw.
const PAGE = '<div id="ce" contenteditable="true">old</div>' +
  '<div id="rich" contenteditable="true"><b>old</b> <i>markup</i></div>' +
  '<div id="host" contenteditable="true">before <input id="q" value="orig"> <textarea id="ta">orig</textarea> after</div>' +
  '<div id="model" contenteditable="true">old</div>' +
  '<div id="blocks" contenteditable="true"><p id="p1">first</p><p id="p2"><br></p></div>' +
  '<div id="away" contenteditable="true">old</div><input id="other">' +
  '<div id="locked" contenteditable="true">old</div>' +
  '<div id="zw" contenteditable="true"><p id="zp1">keep</p><p id="zp2">\ufeff<br></p></div>' +
  '<div id="own" contenteditable="true">old</div>' +
  '<div id="slate" contenteditable="true">\ufeff</div>' +
  '<ul id="list" contenteditable="true"><li id="li1">one</li><li id="li2">two</li></ul>' +
  '<div id="pretty" contenteditable="true"><p id="pp1">first</p><p id="pp2">\n  <br>\n</p></div>' +
  '<div id="tail" contenteditable="true">old</div>' +
  '<div id="composer" contenteditable="true">old</div>' +
  '<div id="cap" contenteditable="true">Hello</div>' +
  '<div id="ed" contenteditable="true"><p data-block id="blk">old</p></div>' +
  '<div id="jump" contenteditable="true">old</div>' +
  '<div id="exp" contenteditable="true">old</div>' +
  '<div id="rej" contenteditable="true"><p id="rblk">old</p></div>' +
  '<div id="ed2" contenteditable="true"><p>first</p><p id="blk2">old</p></div>' +
  '<x-val id="xv" contenteditable="true">old</x-val>' +
  '<div id="rt" contenteditable="true"><p id="rtb">old</p></div>' +
  '<div id="rd" contenteditable="true"><p>hello</p><p id="rdb">old</p></div>' +
  '<div id="sib" contenteditable="true"><p>my todo</p><p id="sibb">todo</p></div>' +
  '<div id="wr" contenteditable="true"><p id="wra">first</p><p id="wrb">old</p></div>' +
  '<div id="ws" contenteditable="true">old&nbsp;</div>' +
  '<div id="slph" contenteditable="true"><p><span><span contenteditable="false" style="position:absolute;pointer-events:none">Type a message</span><span>\ufeff<br></span></span></p></div>' +
  '<div id="lim" contenteditable="true"></div>' +
  '<div id="chip" contenteditable="true"><span contenteditable="false">@Alice</span>&nbsp;</div>' +
  '<div id="rev" contenteditable="true" oninput="this.innerHTML = this.innerHTML">old</div>' +
  '<div id="pp" contenteditable="true">\n<p id="ppa">Alpha</p>\n<p>Beta</p>\n</div>' +
  '<pre id="log"></pre>' +
  '<script>{ const ce = document.getElementById("ce"); const log = document.getElementById("log");' +
  'ce.addEventListener("beforeinput", (e) => { log.textContent += "beforeinput " + e.inputType + "\\n"; });' +
  'ce.addEventListener("input", (e) => { log.textContent += "input " + e.inputType + " trusted=" + e.isTrusted + "\\n"; });' +
  'ce.addEventListener("change", () => { log.textContent += "change\\n"; });' +
  // An editor that owns its text, like Slate: it cancels every edit and
  // applies it to its own model, so the DOM only changes through the model.
  'const m = document.getElementById("model"); let model = "old";' +
  'm.addEventListener("beforeinput", (e) => { e.preventDefault();' +
  'if (!getSelection().isCollapsed || e.inputType.startsWith("delete")) model = "";' +
  'if (e.inputType === "insertText") model += e.data;' +
  'm.textContent = model; getSelection().collapse(m, m.childNodes.length); });' +
  // A widget whose focus() hands focus to another control.
  'document.getElementById("away").focus = () => document.getElementById("other").focus();' +
  // An editor that rejects every edit.
  'document.getElementById("locked").addEventListener("beforeinput", (e) => e.preventDefault());' +
  // An editor element with its own value setter, like trix-editor.
  'Object.defineProperty(document.getElementById("own"), "value", { set(v) { this.textContent = "set:" + v; } });' +
  // Like Slate: an empty editor holds a zero-width character and owns every edit.
  'document.getElementById("slate").addEventListener("beforeinput", (e) => e.preventDefault());' +
  // An editor that moves the caret to the end before each edit.
  '{ const t = document.getElementById("tail"); t.addEventListener("beforeinput", () => getSelection().collapse(t, t.childNodes.length)); }' +
  // A chat composer: a bare Enter sends.
  'document.getElementById("composer").addEventListener("keydown", (e) => { if (e.key === "Enter" && !e.shiftKey) log.textContent += "sent\\n"; });' +
  // An editor that capitalizes the first letter.
  '{ const c = document.getElementById("cap"); c.addEventListener("input", () => { const t = c.textContent;' +
  'if (/^[a-z]/.test(t)) { c.textContent = t[0].toUpperCase() + t.slice(1); getSelection().collapse(c, 1); } }); }' +
  // An editor that re-renders its block on every edit.
  '{ const ed = document.getElementById("ed"); ed.addEventListener("input", () => { const p = document.createElement("p");' +
  'p.setAttribute("data-block", ""); p.textContent = ed.textContent; ed.replaceChildren(p); getSelection().collapse(p, 1); }); }' +
  // A page that moves focus away after the first keystroke.
  'document.getElementById("jump").addEventListener("input", () => document.getElementById("other").focus());' +
  // Page code that once stored a value on the element.
  'document.getElementById("exp").value = "";' +
  // An editor that rejects every edit and re-renders the block anyway.
  '{ const r = document.getElementById("rej"); r.addEventListener("beforeinput", (e) => { e.preventDefault();' +
  'const p = document.createElement("p"); p.id = "rblk"; p.textContent = "old"; r.replaceChildren(p); }); }' +
  // An editor with several blocks that re-renders the block being edited.
  '{ const ed2 = document.getElementById("ed2"); ed2.addEventListener("input", () => { const n = getSelection().anchorNode;' +
  'const b = n.nodeType === 1 ? n.closest("p") : n.parentElement.closest("p"); if (!b) return;' +
  'const c = b.cloneNode(true); b.replaceWith(c); getSelection().collapse(c, c.childNodes.length); }); }' +
  // Re-rendering editors: one moves the caret to the end first, one rejects edits.
  '{ const rt = document.getElementById("rt"); rt.addEventListener("beforeinput", () => { const b = document.getElementById("rtb");' +
  'getSelection().collapse(b, b.childNodes.length); });' +
  'rt.addEventListener("input", () => { const b = document.getElementById("rtb"); const c = b.cloneNode(true); b.replaceWith(c);' +
  'getSelection().collapse(c, c.childNodes.length); }); }' +
  '{ const rd = document.getElementById("rd"); rd.addEventListener("beforeinput", (e) => { e.preventDefault();' +
  'const b = document.getElementById("rdb"); b.replaceWith(b.cloneNode(true)); }); }' +
  // Re-render the edited block in place; "wr" also moves the caret into its first block.
  '{ const rerender = (h) => h.addEventListener("input", () => { for (const b of h.querySelectorAll("p[id]")) {' +
  'const had = b.contains(getSelection().anchorNode); const c = b.cloneNode(true); b.replaceWith(c);' +
  'if (had) getSelection().collapse(c, c.childNodes.length); } });' +
  'rerender(document.getElementById("sib")); const wr = document.getElementById("wr"); rerender(wr);' +
  'wr.addEventListener("beforeinput", () => { const a = document.getElementById("wra"); getSelection().collapse(a, a.childNodes.length); });' +
  'const ws = document.getElementById("ws"); ws.addEventListener("beforeinput", () => getSelection().collapse(ws, ws.childNodes.length));' +
  // An empty Slate editor: a non-editable placeholder, and it owns every edit.
  'document.getElementById("slph").addEventListener("beforeinput", (e) => e.preventDefault());' +
  // A composer that stops taking text at 5 characters.
  '{ const lim = document.getElementById("lim"); lim.addEventListener("beforeinput", (e) => {' +
  'if (e.inputType === "insertText" && lim.textContent.length >= 5) e.preventDefault(); }); }' +
  // Rejects edits and re-renders compactly, so the target's position shifts.
  'const pp = document.getElementById("pp"); pp.addEventListener("beforeinput", (e) => { e.preventDefault(); pp.innerHTML = "<p>Alpha</p><p>Beta</p>"; }); }' +
  // An editor element whose class defines the value setter, like trix-editor.
  'if (!customElements.get("x-val")) customElements.define("x-val", class extends HTMLElement {' +
  'set value(v) { this.textContent = "class:" + v; } get value() { return this.textContent; } }); }</script>';

function cli(args) {
  return execSync(`${VIBIUM} --headless ${args}`, { encoding: 'utf-8', timeout: 30000 });
}

function js(expr) {
  return cli(`eval "${expr}"`).trim();
}

describe('CLI: fill on a contenteditable', () => {
  test('replaces the text with real keys', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#ce" "new text"');
    assert.strictEqual(js("document.querySelector('#ce').textContent"), 'new text');
    assert.strictEqual(js("String(document.getElementById('ce').value)"), 'undefined');
    const log = cli('text "#log"').trim().split('\n');
    assert.ok(log.includes('beforeinput insertText'), log.join('|'));
    assert.ok(log.every((l) => !l.startsWith('input') || l.endsWith('trusted=true')), log.join('|'));
    assert.ok(!log.includes('change'), log.join('|'));
  });

  test('replaces the text of an element holding markup', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#rich" "plain"');
    assert.strictEqual(js("document.querySelector('#rich').textContent"), 'plain');
  });

  test('fill "" empties it', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#ce" ""');
    assert.strictEqual(js("document.querySelector('#ce').textContent"), '');
  });

  test('a form control inside an editable region still gets its value', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#q" "new"');
    cli('fill "#ta" "new"');
    assert.strictEqual(js("document.getElementById('q').value"), 'new');
    assert.strictEqual(js("document.getElementById('ta').value"), 'new');
    assert.strictEqual(js("document.getElementById('host').textContent.replace(/\\\\s+/g, ' ').trim()"), 'before orig after');
  });

  test('fill "" leaves an already-empty block where it is', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#p2" ""');
    assert.strictEqual(js("document.getElementById('blocks').children.length"), '2');
  });

  test('fails instead of typing elsewhere when focus moves away', () => {
    cli(`content '${PAGE}'`);
    assert.throws(() => cli('fill "#away" "new"'), /focus did not stay on the element/);
    assert.strictEqual(js("document.getElementById('other').value"), '');
  });

  test('fills a block inside an editable region while another field has focus', () => {
    cli(`content '${PAGE}'`);
    cli('focus "#other"');
    cli('fill "#p1" "new"');
    assert.strictEqual(js("document.getElementById('p1').textContent"), 'new');
    assert.strictEqual(js("document.getElementById('other').value"), '');
  });

  test('clears an empty block marked with a zero-width character without merging it', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#zp2" ""');
    assert.strictEqual(js("document.getElementById('zw').children.length"), '2');
    assert.strictEqual(js("document.getElementById('zp1').textContent"), 'keep');
  });

  test('clears an empty editor that holds a zero-width character', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#slate" ""');
    // The editor rejects edits, so a real value must not read as a change.
    assert.throws(() => cli('fill "#slate" "x"'), /did not change/);
  });

  test('fills a list item, whose built-in value is a number', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#li2" "new"');
    assert.strictEqual(js("document.getElementById('li2').textContent"), 'new');
  });

  test('leaves a block that holds only whitespace alone on fill ""', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#pp2" ""');
    assert.strictEqual(js("document.getElementById('pretty').children.length"), '2');
  });

  test('fails when the new text lands beside the old instead of replacing it', () => {
    cli(`content '${PAGE}'`);
    assert.throws(() => cli('fill "#tail" "new"'), /kept its old text/);
    cli(`content '${PAGE}'`);
    assert.throws(() => cli('fill "#tail" "old new"'), /kept its old text; it holds "oldold new"/);
  });

  test('an editor element with its own value setter keeps it', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#own" "new"');
    assert.strictEqual(js("document.getElementById('own').textContent"), 'set:new');
    cli('fill "#xv" "new"');
    assert.strictEqual(js("document.getElementById('xv').textContent"), 'class:new');
  });

  test('a newline is a line break, not an Enter that sends', () => {
    cli(`content '${PAGE}'`);
    cli(`fill "#composer" "a\nb"`);
    assert.strictEqual(js("document.getElementById('composer').innerText.replace(/\\n+/g, '|')"), 'a|b');
    assert.ok(!cli('text "#log"').includes('sent'));
  });

  test('filling the same multi-line value again succeeds', () => {
    cli(`content '${PAGE}'`);
    cli(`fill "#ce" "a\nb"`);
    cli(`fill "#ce" "a\nb"`);
    assert.strictEqual(js("document.getElementById('ce').innerText.replace(/\\n+/g, '|')"), 'a|b');
  });

  test('a tab is refused before anything is typed', () => {
    cli(`content '${PAGE}'`);
    // In Chrome a Tab moves focus on, into the next editor.
    assert.throws(() => cli(`fill "#ce" "a\tb"`), /can't be filled with a tab/);
    assert.strictEqual(js("document.getElementById('ce').textContent"), 'old');
    assert.strictEqual(js("document.getElementById('rich').textContent"), 'old markup');
  });

  test('a page that reformats the typed text still passes', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#cap" "hello world"');
    assert.strictEqual(js("document.getElementById('cap').textContent"), 'Hello world');
  });

  test('an editor that re-renders the block being filled still passes', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#blk" "new"');
    assert.strictEqual(js("document.getElementById('ed').textContent"), 'new');
    for (let i = 0; i < 2; i++) cli('fill "#blk2" "new"');
    assert.strictEqual(js("document.getElementById('ed2').textContent"), 'firstnew');
  });

  test('fails when focus leaves the element partway through typing', () => {
    cli(`content '${PAGE}'`);
    assert.throws(() => cli('fill "#jump" "ab"'), /focus left the element while typing/);
  });

  test('a CRLF is one line break', () => {
    cli(`content '${PAGE}'`);
    cli(`fill "#composer" "a\r\nb"`);
    assert.strictEqual(js("document.getElementById('composer').innerText.replace(/\\n+/g, '|')"), 'a|b');
  });

  test('a value the page stored on the element is not a value setter', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#exp" "new"');
    assert.strictEqual(js("document.getElementById('exp').textContent"), 'new');
  });

  test('fails when an editor that re-renders its block rejects the typing', () => {
    cli(`content '${PAGE}'`);
    assert.throws(() => cli('fill "#rblk" "new"'), /did not change; it holds "old"/);
    // The value is elsewhere in the editor already, but nothing changed.
    assert.throws(() => cli('fill "#rdb" "hello"'), /did not change; it holds "old"/);
  });

  test('fails when a re-rendering editor keeps the old text beside the new', () => {
    cli(`content '${PAGE}'`);
    assert.throws(() => cli('fill "#rtb" "new"'), /kept its old text; it holds "oldnew"/);
  });

  test('a re-rendered block is checked on its own, not with its neighbors', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#sibb" "done"');
    assert.strictEqual(js("document.getElementById('sibb').textContent"), 'done');
    // The typing lands in the first block, so the target did not change.
    assert.throws(() => cli('fill "#wrb" "new"'), /did not change; it holds "old"/);
    // Another block now sits where the target was.
    assert.throws(() => cli('fill "#ppa" "Gamma"'), /replaced while typing; it holds "Beta"/);
  });

  test('old text ending in a space still counts as kept', () => {
    cli(`content '${PAGE}'`);
    assert.throws(() => cli('fill "#ws" "new"'), /kept its old text/);
  });

  test('clears an empty editor that shows a placeholder', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#slph" ""');
  });

  test('clears a composer that holds only a mention chip', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#chip" ""');
    assert.strictEqual(js("document.getElementById('chip').textContent.trim()"), '');
  });

  test('fails when the page scrambles the typed text', () => {
    cli(`content '${PAGE}'`);
    // Resetting innerHTML on input puts the caret back at the start.
    assert.throws(() => cli('fill "#rev" "hello world"'), /holds "dlrow olleh", not the value/);
  });

  test('fails when the editor takes only part of the value', () => {
    cli(`content '${PAGE}'`);
    assert.throws(() => cli('fill "#lim" "abcdefghij"'), /took only part of the value; it holds "abcde"/);
  });

  test('fails when the page rejects the typing', () => {
    cli(`content '${PAGE}'`);
    assert.throws(() => cli('fill "#locked" "new"'), /contenteditable did not change; it holds "old"/);
  });

  test('an editor that keeps its own model sees every edit', () => {
    cli(`content '${PAGE}'`);
    cli('fill "#model" "new"');
    assert.strictEqual(js("document.querySelector('#model').textContent"), 'new');
  });
});
