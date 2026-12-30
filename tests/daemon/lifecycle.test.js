/**
 * Daemon Lifecycle Tests
 * Tests daemon start/stop, navigate+find across commands, auto-start
 */

const { test, describe, before, after } = require('node:test');
const assert = require('node:assert');
const { execSync, spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { VIBIUM } = require('../helpers');

// Helper to run clicker with --json and parse output
function clicker(args, opts = {}) {
  const result = execSync(`${VIBIUM} ${args}`, {
    encoding: 'utf-8',
    timeout: opts.timeout || 60000,
    env: { ...process.env, ...opts.env },
  });
  return result.trim();
}

function clickerJSON(args, opts = {}) {
  const result = clicker(`--json ${args}`, opts);
  return JSON.parse(result);
}

// find --json answers with an array of refs; render it like the text form.
function refs(r) {
  return r.result.map((m) => `${m.ref} ${m.label}`).join('\n');
}

// `daemon status` exits non-zero when nothing is running, which is the contract.
// Use this where the output matters but the exit code is expected to be non-zero.
function clickerAllowExit(args, opts = {}) {
  try {
    return clicker(args, opts);
  } catch (e) {
    return ((e.stdout || '') + (e.stderr || '')).trim();
  }
}

// Helper to stop daemon (ignore errors if not running)
function stopDaemon() {
  try {
    execSync(`${VIBIUM} daemon stop`, { encoding: 'utf-8', timeout: 10000 });
  } catch (e) {
    // Daemon may not be running
  }
}

let serverProcess, baseURL;

before(async () => {
  serverProcess = spawn('node', [path.join(__dirname, '../helpers/test-server.js')], {
    stdio: ['pipe', 'pipe', 'pipe'],
  });
  baseURL = await new Promise((resolve) => {
    serverProcess.stdout.once('data', (data) => {
      resolve(data.toString().trim());
    });
  });
});

after(() => {
  if (serverProcess) serverProcess.kill();
});

describe('Daemon: Lifecycle', () => {
  before(() => {
    // Ensure no daemon is running before tests
    stopDaemon();
  });

  after(() => {
    // Clean up
    stopDaemon();
  });

  test('daemon status reports not running when stopped', () => {
    const result = clickerAllowExit('daemon status');
    assert.match(result, /not running/i, 'Should report not running');
  });

  test('daemon start starts background daemon', () => {
    const result = clicker('daemon start --headless');
    assert.match(result, /started|pid/i, 'Should confirm daemon started');

    // Verify status
    const status = clicker('daemon status');
    assert.match(status, /running/i, 'Should report running');
  });

  test('daemon stop shuts down cleanly', () => {
    // Should be running from previous test
    const result = clicker('daemon stop');
    assert.match(result, /stopped/i, 'Should confirm daemon stopped');

    // Verify not running
    const status = clickerAllowExit('daemon status');
    assert.match(status, /not running/i, 'Should report not running');
  });
});

describe('Daemon: Multi-step workflow', () => {
  before(() => {
    stopDaemon();
    // Start daemon explicitly for this test suite
    clicker('daemon start --headless');
  });

  after(() => {
    stopDaemon();
  });

  test('go then find reuses browser session', () => {
    // Navigate
    const navResult = clickerJSON(`go ${baseURL}/example`);
    assert.strictEqual(navResult.ok, true, 'Navigate should succeed');
    assert.ok(
      navResult.result.includes('/example'),
      'Should confirm navigation'
    );

    // Find element on same page (no URL needed — session persists)
    const findResult = clickerJSON('find css "h1"');
    assert.strictEqual(findResult.ok, true, 'Find should succeed');
    assert.ok(
      refs(findResult).includes('h1'),
      'Should find h1 element'
    );
  });

  test('eval on current page works', () => {
    const result = clickerJSON(`eval ${baseURL}/example "document.title"`);
    assert.strictEqual(result.ok, true, 'Eval should succeed');
    assert.ok(
      result.result.includes('Example Domain'),
      'Should return page title'
    );
  });
});

describe('Daemon: Auto-start', () => {
  before(() => {
    stopDaemon();
  });

  after(() => {
    stopDaemon();
  });

  test('CLI command auto-starts daemon when not running', () => {
    // No daemon running — this should auto-start one
    const result = clickerJSON(`go ${baseURL}/example --headless`);
    assert.strictEqual(result.ok, true, 'Navigate should succeed via auto-start');

    // Verify daemon is now running
    const status = clicker('daemon status');
    assert.match(status, /running/i, 'Daemon should be running after auto-start');
  });
});


describe('Daemon: status exit code', () => {
  before(() => {
    stopDaemon();
  });

  after(() => {
    stopDaemon();
  });

  test('exits non-zero when the daemon is stopped', () => {
    try {
      execSync(`${VIBIUM} daemon status`, { encoding: 'utf-8', timeout: 10000, stdio: 'pipe' });
      assert.fail('daemon status should exit non-zero when nothing is running');
    } catch (err) {
      assert.match(err.stdout + err.stderr, /not running/i);
    }
  });

  test('--json emits only JSON when the daemon is stopped', () => {
    try {
      execSync(`${VIBIUM} --json daemon status`, { encoding: 'utf-8', timeout: 10000, stdio: 'pipe' });
      assert.fail('daemon status should exit non-zero when nothing is running');
    } catch (err) {
      // The human-readable line used to be printed alongside the JSON, which
      // broke any consumer piping this to a parser. ok arrived with #517:
      // true because the check ran, beside the old keys, not around them.
      assert.deepStrictEqual(JSON.parse(err.stdout.trim()), { ok: true, running: false });
    }
  });

  test('exits zero when the daemon is running', () => {
    clicker('daemon start --headless');
    const status = clicker('daemon status');
    assert.match(status, /running/i);
  });
});

describe('Daemon: browser mode mismatch', () => {
  before(() => {
    stopDaemon();
  });

  after(() => {
    stopDaemon();
  });

  test('requesting a different mode than the running browser is refused (#194)', () => {
    // Headless daemon, so the request below asks for the opposite.
    clicker('daemon start --headless');
    clicker(`go ${baseURL}/example`);

    try {
      execSync(`${VIBIUM} --headless=false start`, {
        encoding: 'utf-8',
        timeout: 30000,
        stdio: 'pipe',
      });
      assert.fail('should refuse to attach a headed request to a headless browser');
    } catch (err) {
      const out = err.stdout + err.stderr;
      assert.match(out, /already running headless/, `got: ${out.slice(0, 200)}`);
      assert.match(out, /vibium stop/, 'should say how to resolve it');
    }

    // Matching mode still attaches, and so does no flag at all — the flag must
    // only assert a mode when the user actually typed it.
    assert.match(clicker('--headless start'), /already running/i);
    assert.match(clicker('start'), /already running/i);
  });
});

describe('Daemon: startup does not wait for the temp-dir sweep', { skip: process.platform === 'win32' }, () => {
  // The sweep must list processes with `ps` before it deletes a leftover
  // dir. A `ps` slower than the CLI's 5 s socket wait stands in for
  // thousands of leftover dirs.
  let dir, env, leftover;

  before(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), 'vs-'));
    for (const d of ['bin', 'tmp']) fs.mkdirSync(path.join(dir, d));
    fs.mkdirSync(path.join(dir, 'run'), { mode: 0o700 });
    leftover = path.join(dir, 'tmp', 'org.chromium.Chromium.scoped_dir.0');
    fs.mkdirSync(leftover);
    const hourAgo = new Date(Date.now() - 3600 * 1000);
    fs.utimesSync(leftover, hourAgo, hourAgo);
    fs.writeFileSync(path.join(dir, 'bin', 'ps'), '#!/bin/sh\nsleep 8\nexec /bin/ps "$@"\n', { mode: 0o755 });
    env = {
      PATH: `${path.join(dir, 'bin')}${path.delimiter}${process.env.PATH}`,
      TMPDIR: path.join(dir, 'tmp') + path.sep,
      VIBIUM_RUNTIME_DIR: path.join(dir, 'run'),
      VIBIUM_SESSION: 'sweep',
    };
  });

  after(() => {
    clickerAllowExit('daemon stop', { env, timeout: 15000 });
    fs.rmSync(dir, { recursive: true, force: true });
  });

  test('daemon start answers while the sweep runs, and the sweep still runs', () => {
    const t0 = Date.now();
    assert.match(clicker('daemon start', { env, timeout: 15000 }), /Daemon started/);
    assert.ok(Date.now() - t0 < 6000, `daemon start took ${Date.now() - t0} ms`);
    assert.strictEqual(clickerJSON('daemon status', { env, timeout: 4000 }).running, true);
    const deadline = Date.now() + 15000;
    while (fs.existsSync(leftover) && Date.now() < deadline) {
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 200);
    }
    assert.ok(!fs.existsSync(leftover), 'the leftover dir was not swept');
  });
});
