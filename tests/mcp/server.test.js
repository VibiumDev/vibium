/**
 * MCP Server Tests
 * Tests the vibium mcp command via stdin/stdout JSON-RPC
 */

const { test, describe, before, after } = require('node:test');
const assert = require('node:assert');
const { spawn, execFileSync, execSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const { VIBIUM } = require('../helpers');

/**
 * Helper to run MCP server and send/receive JSON-RPC messages
 */
class MCPClient {
  constructor() {
    this.proc = null;
    this.buffer = '';
    this.responses = [];
    this.resolvers = [];
  }

  start(env) {
    return new Promise((resolve, reject) => {
      // --headless: without it every suite's lazy browser launch opens a
      // visible, focus-stealing Chrome window during the parallel test phase.
      this.proc = spawn(VIBIUM, ['mcp', '--headless'], {
        stdio: ['pipe', 'pipe', 'pipe'],
        env: env || process.env,
      });

      this.proc.stdout.on('data', (data) => {
        this.buffer += data.toString();
        // Process complete JSON lines
        const lines = this.buffer.split('\n');
        this.buffer = lines.pop(); // Keep incomplete line in buffer
        for (const line of lines) {
          if (line.trim()) {
            try {
              const response = JSON.parse(line);
              if (this.resolvers.length > 0) {
                const resolver = this.resolvers.shift();
                resolver(response);
              } else {
                this.responses.push(response);
              }
            } catch (e) {
              // Ignore parse errors for non-JSON output
            }
          }
        }
      });

      this.proc.on('error', reject);

      // Give process a moment to start
      setTimeout(resolve, 100);
    });
  }

  send(method, params = {}, id = null) {
    const msg = {
      jsonrpc: '2.0',
      id: id ?? Date.now(),
      method,
      params,
    };
    this.proc.stdin.write(JSON.stringify(msg) + '\n');
    return msg.id;
  }

  receive(timeout = 120000) {
    return new Promise((resolve, reject) => {
      // Check if we already have a response buffered
      if (this.responses.length > 0) {
        resolve(this.responses.shift());
        return;
      }

      const timer = setTimeout(() => {
        reject(new Error(`Timeout waiting for response after ${timeout}ms`));
      }, timeout);

      this.resolvers.push((response) => {
        clearTimeout(timer);
        resolve(response);
      });
    });
  }

  async call(method, params = {}) {
    const id = this.send(method, params);
    const response = await this.receive();
    assert.strictEqual(response.id, id, 'Response ID should match request ID');
    return response;
  }

  stop() {
    if (this.proc) {
      if (process.platform === 'win32') {
        // On Windows, proc.kill() only kills the immediate process.
        // Use taskkill /T to kill the entire process tree (clicker + chromedriver + Chrome).
        try {
          execFileSync('taskkill', ['/T', '/F', '/PID', this.proc.pid.toString()], { stdio: 'ignore' });
        } catch {
          // Process may have already exited
        }
      } else {
        this.proc.kill();
      }
      this.proc = null;
    }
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

describe('MCP Server: Protocol', () => {
  let client;

  before(async () => {
    client = new MCPClient();
    await client.start();
  });

  after(() => {
    client.stop();
  });

  test('initialize returns server info and capabilities', async () => {
    const response = await client.call('initialize', {
      protocolVersion: '2024-11-05',
      capabilities: {},
      clientInfo: { name: 'test', version: '1.0' },
    });

    assert.strictEqual(response.jsonrpc, '2.0');
    assert.ok(response.result, 'Should have result');
    assert.strictEqual(response.result.protocolVersion, '2024-11-05');
    assert.strictEqual(response.result.serverInfo.name, 'vibium');
    assert.ok(response.result.capabilities.tools, 'Should have tools capability');
  });

  // The version was hard-coded to 2024-11-05, so clients that dropped it could
  // not handshake at all (#650). initialize now echoes a newer version the
  // client proposes, and falls back to the newest for an unknown one.
  test('initialize echoes a newer protocol version the client proposes', async () => {
    const response = await client.call('initialize', {
      protocolVersion: '2025-06-18',
      capabilities: {},
      clientInfo: { name: 'test', version: '1.0' },
    });
    assert.strictEqual(response.result.protocolVersion, '2025-06-18');
  });

  test('initialize falls back to a supported version for an unknown one', async () => {
    const response = await client.call('initialize', {
      protocolVersion: '2099-01-01',
      capabilities: {},
      clientInfo: { name: 'test', version: '1.0' },
    });
    assert.notStrictEqual(response.result.protocolVersion, '2099-01-01');
    assert.match(response.result.protocolVersion, /^\d{4}-\d{2}-\d{2}$/);
  });

  test('tools/list returns all 93 tools including Check, Run, Say and Listen', async () => {
    const response = await client.call('tools/list', {});

    assert.ok(response.result, 'Should have result');
    assert.ok(response.result.tools, 'Should have tools array');
    assert.strictEqual(response.result.tools.length, 94, 'Should have 94 tools');

    const toolNames = response.result.tools.map(t => t.name);
    const expectedTools = [
      'vibium_check', 'vibium_run', 'vibium_say', 'vibium_listen',
      'browser_start', 'browser_navigate', 'browser_click', 'browser_type',
      'browser_screenshot', 'browser_find', 'browser_evaluate', 'browser_stop',
      'browser_get_text', 'browser_get_url', 'browser_get_title',
      'browser_get_html', 'browser_find_all', 'browser_wait',
      'browser_hover', 'browser_select', 'browser_scroll', 'browser_keys',
      'browser_new_page', 'browser_list_pages', 'browser_switch_page', 'browser_close_page',
      'browser_a11y_tree',
      'page_clock_install', 'page_clock_fast_forward', 'page_clock_run_for',
      'page_clock_pause_at', 'page_clock_resume', 'page_clock_set_fixed_time',
      'page_clock_set_system_time', 'page_clock_set_timezone',
      'browser_fill', 'browser_press',
      'browser_back', 'browser_forward', 'browser_reload',
      'browser_get_value', 'browser_get_attribute', 'browser_is_visible',
      'browser_set', 'browser_unset', 'browser_scroll_into_view',
      'browser_wait_for_url', 'browser_wait_for_load', 'browser_sleep',
      'browser_map', 'browser_diff_map', 'browser_pdf', 'browser_highlight',
      'browser_dblclick', 'browser_focus', 'browser_count',
      'browser_is_enabled', 'browser_is_set',
      'browser_wait_for_text', 'browser_wait_for_fn',
      'browser_dialog_accept', 'browser_dialog_dismiss',
      'browser_get_cookies', 'browser_set_cookie', 'browser_delete_cookies',
      'browser_mouse_move', 'browser_mouse_down', 'browser_mouse_up', 'browser_mouse_click', 'browser_drag',
      'browser_tap', 'browser_swipe', 'browser_long_press',
      'browser_set_viewport', 'browser_get_viewport',
      'browser_get_window', 'browser_set_window',
      'browser_set_offline', 'browser_emulate_media',
      'browser_set_geolocation', 'browser_set_permission', 'browser_set_content',
      'browser_frames', 'browser_frame',
      'browser_upload',
      'browser_record_start', 'browser_record_stop',
      'browser_record_start_group', 'browser_record_stop_group',
      'browser_record_start_chunk', 'browser_record_stop_chunk',
      'browser_storage_state', 'browser_restore_storage',
      'browser_download_set_dir',
    ];
    for (const tool of expectedTools) {
      assert.ok(toolNames.includes(tool), `Should have ${tool}`);
    }
  });

  test('unknown method returns error', async () => {
    const response = await client.call('unknown/method', {});

    assert.ok(response.error, 'Should have error');
    assert.strictEqual(response.error.code, -32601, 'Should be method not found error');
  });

  test('invalid JSON returns parse error', async () => {
    client.proc.stdin.write('not valid json\n');
    const response = await client.receive();

    assert.ok(response.error, 'Should have error');
    assert.strictEqual(response.error.code, -32700, 'Should be parse error');
  });
});

describe('MCP Server: Browser Tools', () => {
  let client;

  before(async () => {
    client = new MCPClient();
    await client.start();

    // Initialize first
    await client.call('initialize', { capabilities: {} });
  });

  after(() => {
    client.stop();
  });

  test('browser_navigate auto-launches browser (lazy launch)', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/example` },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('/example'),
      'Should confirm navigation'
    );
  });

  test('browser_start when already running returns success', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_start',
      arguments: { headless: true },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('already running') ||
      response.result.content[0].text.includes('Browser launched'),
      'Should confirm browser state'
    );
  });

  test('browser_navigate goes to URL', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/example` },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('/example'),
      'Should confirm navigation'
    );
  });

  test('browser_find returns element info', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_find',
      arguments: { selector: 'h1' },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('@e1'),
      'Should return @e1 ref'
    );
    assert.ok(
      response.result.content[0].text.includes('[h1]'),
      'Should find h1 element'
    );
  });

  test('browser_find narrows a semantic locator with a selector (#780)', async () => {
    // Text alone picks the shorter link; the selector restricts to the form.
    await client.call('tools/call', {
      name: 'browser_evaluate',
      arguments: { expression: `document.open();document.write('<a id="go" href="#">Go</a><form><button id="stop">Stop</button><button id="go-now">Go now</button></form>');document.close();'ready'` },
    });

    const combined = await client.call('tools/call', {
      name: 'browser_find',
      arguments: { selector: 'form button', text: 'Go' },
    });
    assert.ok(!combined.result.isError, 'Combined find should succeed');
    assert.ok(
      combined.result.content[0].text.includes('Go now'),
      `Should pick the form button, got: ${combined.result.content[0].text}`
    );

    const textOnly = await client.call('tools/call', {
      name: 'browser_find',
      arguments: { text: 'Go' },
    });
    assert.ok(
      !textOnly.result.content[0].text.includes('Go now'),
      'Text alone should still pick the shorter link match'
    );

    await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/example` },
    });
  });

  test('browser_set_permission answers a permission for the page origin (#711)', async () => {
    const call = (name, args) => client.call('tools/call', { name, arguments: args });
    const state = async () => (await call('browser_evaluate', {
      expression: "navigator.permissions.query({ name: 'geolocation' }).then((s) => s.state)",
    })).result.content[0].text;

    const granted = await call('browser_set_permission', { name: 'geolocation', state: 'granted' });
    assert.ok(!granted.result.isError, 'Should not be an error');
    assert.ok(granted.result.content[0].text.includes(`Permission geolocation set to granted for ${baseURL}`), granted.result.content[0].text);
    assert.ok((await state()).includes('granted'));

    await call('browser_set_permission', { name: 'geolocation', state: 'prompt' });
    assert.ok((await state()).includes('prompt'));

    const bad = await call('browser_set_permission', { name: 'geolocation', state: 'allowed' });
    assert.ok(bad.result.isError, 'An unknown state should be an error');
  });

  test('browser_set_offline cuts the page off and reconnects it (#713)', async () => {
    const call = (name, args) => client.call('tools/call', { name, arguments: args });
    const fetched = async () => (await call('browser_evaluate', {
      expression: "fetch(location.href).then(() => 'served').catch(() => 'failed')",
    })).result.content[0].text;

    const off = await call('browser_set_offline', { offline: true });
    try {
      assert.ok(off.result.content[0].text.includes('Network offline'), off.result.content[0].text);
      assert.ok((await fetched()).includes('failed'));
    } finally {
      await call('browser_set_offline', { offline: false });
    }
    assert.ok((await fetched()).includes('served'));
  });

  test('browser_evaluate executes JavaScript', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_evaluate',
      arguments: { expression: 'document.title' },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('Example Domain'),
      'Should return page title'
    );
  });

  test('browser_screenshot returns image', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_screenshot',
      arguments: {},
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');

    const content = response.result.content[0];
    assert.strictEqual(content.type, 'image', 'Should be image type');
    assert.strictEqual(content.mimeType, 'image/png', 'Should be PNG');
    assert.ok(content.data.length > 100, 'Should have base64 data');
  });

  test('browser_click clicks element', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_click',
      arguments: { selector: 'a' },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('Clicked'),
      'Should confirm click'
    );

    // Navigation commits asynchronously after the click — poll briefly
    let urlText;
    for (let i = 0; i < 50; i++) {
      const urlResponse = await client.call('tools/call', {
        name: 'browser_get_url',
        arguments: {},
      });
      urlText = urlResponse.result.content[0].text;
      if (urlText.includes('/more-information')) break;
      await new Promise((r) => setTimeout(r, 100));
    }
    assert.ok(
      urlText.includes('/more-information'),
      `Should land on /more-information after clicking the link, got: ${urlText}`
    );
  });

  test('browser_record_stop with upload needs a station', async () => {
    const zip = require('node:path').join(require('node:os').tmpdir(), `mcp-record-upload-${process.pid}.zip`);
    const started = await client.call('tools/call', { name: 'browser_record_start', arguments: { path: zip } });
    assert.ok(started.result && !started.result.isError, 'recording starts');
    const refused = await client.call('tools/call', { name: 'browser_record_stop', arguments: { upload: true } });
    assert.ok(refused.result && refused.result.isError, 'an upload with no station is refused');
    assert.match(refused.result.content[0].text, /needs a station/);
    const stopped = await client.call('tools/call', { name: 'browser_record_stop', arguments: {} });
    assert.ok(stopped.result && !stopped.result.isError, 'the recording is still there to stop');
    assert.match(stopped.result.content[0].text, /Saved /);
    require('node:fs').rmSync(zip, { force: true });
  });

  test('browser_stop closes session', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_stop',
      arguments: {},
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('closed'),
      'Should confirm close'
    );
  });

  test('browser_stop when no session returns gracefully', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_stop',
      arguments: {},
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
  });
});

describe('MCP Server: New Tools', () => {
  let client;

  before(async () => {
    client = new MCPClient();
    await client.start();
    await client.call('initialize', { capabilities: {} });

    // Navigate to the local example page for testing
    await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/example` },
    });
  });

  after(async () => {
    await client.call('tools/call', { name: 'browser_stop', arguments: {} });
    client.stop();
  });

  test('browser_get_text returns page text', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_get_text',
      arguments: {},
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('Example Domain'),
      'Should contain page text'
    );
  });

  test('browser_get_text with selector returns element text', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_get_text',
      arguments: { selector: 'h1' },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('Example Domain'),
      'Should contain h1 text'
    );
  });

  test('browser_get_url returns current URL', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_get_url',
      arguments: {},
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('/example'),
      'Should contain /example URL'
    );
  });

  test('browser_get_title returns page title', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_get_title',
      arguments: {},
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('Example Domain'),
      'Should return page title'
    );
  });

  test('browser_get_html returns page HTML', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_get_html',
      arguments: { selector: 'h1' },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('Example Domain'),
      'Should contain HTML'
    );
  });

  test('browser_find_all returns array of elements', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_find_all',
      arguments: { selector: 'p' },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('@e1'),
      'Should contain @e1 ref'
    );
    assert.ok(
      response.result.content[0].text.includes('[p]'),
      'Should contain [p] tag label'
    );
  });

  test('browser_wait succeeds for existing element', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_wait',
      arguments: { selector: 'h1', state: 'visible' },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('reached state'),
      'Should confirm wait succeeded'
    );
  });

  test('browser_hover hovers over element', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_hover',
      arguments: { selector: 'a' },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('Hovered'),
      'Should confirm hover'
    );
  });

  test('browser_scroll scrolls without error', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_scroll',
      arguments: { direction: 'down', amount: 1 },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('Scrolled'),
      'Should confirm scroll'
    );
  });

  test('browser_keys presses Enter without error', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_keys',
      arguments: { keys: 'Enter' },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('Pressed'),
      'Should confirm key press'
    );
  });

  test('browser_type with no selector types into the focused element', async () => {
    await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/login` },
    });
    await client.call('tools/call', {
      name: 'browser_focus',
      arguments: { selector: '#username' },
    });
    const typed = await client.call('tools/call', {
      name: 'browser_type',
      arguments: { text: 'calc' },
    });
    assert.ok(typed.result, 'Should have result');
    assert.ok(!typed.result.isError, 'Should not be an error');
    assert.ok(
      typed.result.content[0].text.includes('focused'),
      'Should say the text went to the focused element'
    );

    const value = await client.call('tools/call', {
      name: 'browser_get_value',
      arguments: { selector: '#username' },
    });
    assert.strictEqual(value.result.content[0].text, 'calc', 'The focused field got the text');
  });

  test('browser_list_pages returns page list', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_list_pages',
      arguments: {},
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('[0]'),
      'Should list at least one page'
    );
  });

  test('browser_new_page creates a page and list shows 2', async () => {
    const newPageResponse = await client.call('tools/call', {
      name: 'browser_new_page',
      arguments: {},
    });

    assert.ok(newPageResponse.result, 'Should have result');
    assert.ok(!newPageResponse.result.isError, 'Should not be an error');

    const listResponse = await client.call('tools/call', {
      name: 'browser_list_pages',
      arguments: {},
    });

    assert.ok(listResponse.result.content[0].text.includes('[1]'), 'Should have 2 pages');
  });

  test('browser_switch_page switches to page', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_switch_page',
      arguments: { index: 0 },
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('Switched'),
      'Should confirm switch'
    );
  });

  test('browser_close_page closes page and list shows 1', async () => {
    const closeResponse = await client.call('tools/call', {
      name: 'browser_close_page',
      arguments: { index: 1 },
    });

    assert.ok(closeResponse.result, 'Should have result');
    assert.ok(!closeResponse.result.isError, 'Should not be an error');

    const listResponse = await client.call('tools/call', {
      name: 'browser_list_pages',
      arguments: {},
    });

    assert.ok(!listResponse.result.content[0].text.includes('[1]'), 'Should have 1 page');
  });
});

describe('MCP Server: Viewport & Window', () => {
  /** @type {MCPClient} */
  let client;

  before(async () => {
    client = new MCPClient();
    await client.start();
    await client.call('initialize', {
      protocolVersion: '2024-11-05',
      capabilities: {},
      clientInfo: { name: 'test-viewport', version: '1.0.0' },
    });
  });

  after(async () => {
    await client.call('tools/call', { name: 'browser_stop', arguments: {} });
    client.stop();
  });

  test('browser_get_viewport returns width and height', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_get_viewport',
      arguments: {},
    });
    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    const text = response.result.content[0].text;
    assert.ok(text.includes('width'), 'Should contain width');
    assert.ok(text.includes('height'), 'Should contain height');
  });

  test('browser_set_viewport then browser_get_viewport', async () => {
    await client.call('tools/call', {
      name: 'browser_set_viewport',
      arguments: { width: 800, height: 600 },
    });

    const response = await client.call('tools/call', {
      name: 'browser_get_viewport',
      arguments: {},
    });
    assert.ok(!response.result.isError, 'Should not be an error');
    const text = response.result.content[0].text;
    assert.ok(text.includes('800'), 'Should reflect width 800');
    assert.ok(text.includes('600'), 'Should reflect height 600');
  });

  test('browser_get_window returns state and dimensions', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_get_window',
      arguments: {},
    });
    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    const text = response.result.content[0].text;
    assert.ok(text.includes('width'), 'Should contain width');
    assert.ok(text.includes('height'), 'Should contain height');
  });

  test('browser_set_window then browser_get_window', async () => {
    await client.call('tools/call', {
      name: 'browser_set_window',
      arguments: { width: 900, height: 700 },
    });

    const response = await client.call('tools/call', {
      name: 'browser_get_window',
      arguments: {},
    });
    assert.ok(!response.result.isError, 'Should not be an error');
    const text = response.result.content[0].text;
    assert.ok(text.includes('900'), 'Should reflect width 900');
    assert.ok(text.includes('700'), 'Should reflect height 700');
  });
});

// --- Recording helpers ---

function unzipRecording(zipPath) {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'vibium-mcp-rec-'));
  execSync(`unzip -o "${zipPath}" -d "${tmpDir}/extracted"`, { stdio: 'pipe' });
  return { tmpDir, extractedDir: path.join(tmpDir, 'extracted') };
}

function cleanupDir(dir) {
  fs.rmSync(dir, { recursive: true, force: true });
}

function readRecordingEvents(extractedDir) {
  const files = fs.readdirSync(extractedDir).filter(f => f.endsWith('.trace'));
  const events = [];
  for (const file of files) {
    const content = fs.readFileSync(path.join(extractedDir, file), 'utf-8');
    for (const line of content.split('\n')) {
      if (line.trim()) {
        events.push(JSON.parse(line));
      }
    }
  }
  return events;
}

function readNetworkEvents(extractedDir) {
  const files = fs.readdirSync(extractedDir).filter(f => f.endsWith('.network'));
  const events = [];
  for (const file of files) {
    const content = fs.readFileSync(path.join(extractedDir, file), 'utf-8');
    for (const line of content.split('\n')) {
      if (line.trim()) {
        events.push(JSON.parse(line));
      }
    }
  }
  return events;
}

describe('MCP Server: Recording', { timeout: 120000 }, () => {
  let client;
  const tmpFiles = [];

  function tmpPath(name) {
    const p = path.join(os.tmpdir(), `vibium-mcp-rec-${Date.now()}-${name}`);
    tmpFiles.push(p);
    return p;
  }

  before(async () => {
    client = new MCPClient();
    await client.start();
    await client.call('initialize', { capabilities: {} });

    // Navigate to the local example page so browser is launched
    await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/example` },
    });
  });

  after(async () => {
    await client.call('tools/call', { name: 'browser_stop', arguments: {} });
    client.stop();
    for (const f of tmpFiles) {
      try { fs.unlinkSync(f); } catch {}
    }
  });

  test('browser_record_start begins recording', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_record_start',
      arguments: {},
    });

    assert.ok(response.result, 'Should have result');
    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('started'),
      'Should confirm recording started'
    );

    // Clean up
    const stopPath = tmpPath('start-test.zip');
    await client.call('tools/call', {
      name: 'browser_record_stop',
      arguments: { path: stopPath },
    });
  });

  test('browser_record_start rejects when already recording', async () => {
    // Start recording
    await client.call('tools/call', {
      name: 'browser_record_start',
      arguments: {},
    });

    // Try to start again
    const response = await client.call('tools/call', {
      name: 'browser_record_start',
      arguments: {},
    });

    assert.ok(response.result, 'Should have result');
    assert.strictEqual(response.result.isError, true, 'Should be an error');
    assert.ok(
      response.result.content[0].text.includes('already recording'),
      'Should say already recording'
    );

    // Clean up
    const stopPath = tmpPath('double-start.zip');
    await client.call('tools/call', {
      name: 'browser_record_stop',
      arguments: { path: stopPath },
    });
  });

  test('browser_record_stop saves valid Playwright-compatible zip', async () => {
    // Start recording
    await client.call('tools/call', {
      name: 'browser_record_start',
      arguments: {},
    });

    // Navigate to generate events
    await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/example` },
    });

    // Stop and save
    const zipPath = tmpPath('valid-zip.zip');
    const response = await client.call('tools/call', {
      name: 'browser_record_stop',
      arguments: { path: zipPath },
    });

    assert.ok(!response.result.isError, 'Should not be an error');
    assert.ok(
      response.result.content[0].text.includes('Saved'),
      'Should confirm save'
    );

    // Verify file exists and has content
    assert.ok(fs.existsSync(zipPath), 'Zip file should exist');
    assert.ok(fs.statSync(zipPath).size > 0, 'Zip file should not be empty');

    // Unzip and verify structure
    const { tmpDir, extractedDir } = unzipRecording(zipPath);
    try {
      const files = fs.readdirSync(extractedDir);
      assert.ok(files.some(f => f.endsWith('.trace')), 'Should have .trace file');
      assert.ok(files.some(f => f.endsWith('.network')), 'Should have .network file');

      // Verify trace events
      const events = readRecordingEvents(extractedDir);
      assert.ok(events.length > 0, 'Should have recording events');
      assert.strictEqual(events[0].type, 'context-options');
      assert.strictEqual(events[0].browserName, 'chromium');

      // Verify before/after action events (unified with API path)
      const beforeEvents = events.filter(e => e.type === 'before' && e.method !== 'group');
      assert.ok(beforeEvents.length > 0, 'Should have before events for actions');
      assert.ok(beforeEvents[0].callId, 'before event should have callId');
      assert.ok(beforeEvents[0].title, 'before event should have title');

      const afterEvents = events.filter(e => e.type === 'after');
      assert.ok(afterEvents.length > 0, 'Should have after events for actions');
      assert.ok(afterEvents[0].callId, 'after event should have callId');
      assert.ok(afterEvents[0].endTime, 'after event should have endTime');

      // Verify before/after callIds match
      const beforeCallId = beforeEvents[0].callId;
      const matchingAfter = afterEvents.find(e => e.callId === beforeCallId);
      assert.ok(matchingAfter, 'Should have matching after event for first before event');

      // Verify network events
      const networkEvents = readNetworkEvents(extractedDir);
      assert.ok(networkEvents.length > 0, 'Should have network events (resource-snapshot)');
      assert.strictEqual(networkEvents[0].type, 'resource-snapshot', 'Network event should be resource-snapshot');
    } finally {
      cleanupDir(tmpDir);
    }
  });

  test('browser_record_stop rejects when not recording', async () => {
    const response = await client.call('tools/call', {
      name: 'browser_record_stop',
      arguments: {},
    });

    assert.ok(response.result, 'Should have result');
    assert.strictEqual(response.result.isError, true, 'Should be an error');
    assert.ok(
      response.result.content[0].text.includes('no recording'),
      'Should say no recording in progress'
    );
  });

  test('browser_record_start with screenshots captures per-action screenshots', async () => {
    await client.call('tools/call', {
      name: 'browser_record_start',
      arguments: { screenshots: true },
    });

    // Perform actions to trigger screenshots
    await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/example` },
    });
    await client.call('tools/call', {
      name: 'browser_click',
      arguments: { selector: 'a' },
    });

    const zipPath = tmpPath('screenshots.zip');
    await client.call('tools/call', {
      name: 'browser_record_stop',
      arguments: { path: zipPath },
    });

    const { tmpDir, extractedDir } = unzipRecording(zipPath);
    try {
      // Check for resources directory with screenshot files
      const resourcesDir = path.join(extractedDir, 'resources');
      assert.ok(fs.existsSync(resourcesDir), 'resources/ directory should exist');
      const resources = fs.readdirSync(resourcesDir);
      assert.ok(resources.length > 0, 'Should have screenshot resources');

      // Check for screencast-frame events in trace
      const events = readRecordingEvents(extractedDir);
      const frames = events.filter(e => e.type === 'screencast-frame');
      assert.ok(frames.length > 0, 'Should have screencast-frame events');
      assert.ok(frames[0].sha1, 'screencast-frame should have sha1');
      assert.ok(frames[0].width > 0, 'screencast-frame should have width');
      assert.ok(frames[0].height > 0, 'screencast-frame should have height');

      // Verify before/after action events are present alongside screenshots
      const beforeEvents = events.filter(e => e.type === 'before' && e.method !== 'group');
      assert.ok(beforeEvents.length >= 2, `Should have >= 2 before events (navigate + click), got ${beforeEvents.length}`);

      // Check action titles map correctly
      const navBefore = beforeEvents.find(e => e.title === 'Page.navigate');
      assert.ok(navBefore, 'Should have before event with title Page.navigate');
      const clickBefore = beforeEvents.find(e => e.title === 'Element.click');
      assert.ok(clickBefore, 'Should have before event with title Element.click');

      // Check input event with point and box for click action
      const inputEvents = events.filter(e => e.type === 'input');
      assert.ok(inputEvents.length > 0, 'Should have input events for click actions');
      assert.ok(inputEvents[0].point, 'input event should have point');
      assert.ok(typeof inputEvents[0].point.x === 'number', 'point.x should be a number');
      assert.ok(typeof inputEvents[0].point.y === 'number', 'point.y should be a number');
      assert.ok(inputEvents[0].box, 'input event should have box');
      assert.ok(inputEvents[0].box.width > 0, 'box.width should be > 0');
      assert.ok(inputEvents[0].box.height > 0, 'box.height should be > 0');
    } finally {
      cleanupDir(tmpDir);
    }
  });

  test('browser_record_start_group / stop_group adds group markers', async () => {
    await client.call('tools/call', {
      name: 'browser_record_start',
      arguments: {},
    });

    // Start group
    const groupResp = await client.call('tools/call', {
      name: 'browser_record_start_group',
      arguments: { name: 'test-group' },
    });
    assert.ok(!groupResp.result.isError, 'start_group should not error');
    assert.ok(groupResp.result.content[0].text.includes('test-group'), 'Should confirm group name');

    // Perform action inside group
    await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/example` },
    });

    // Stop group
    const stopGroupResp = await client.call('tools/call', {
      name: 'browser_record_stop_group',
      arguments: {},
    });
    assert.ok(!stopGroupResp.result.isError, 'stop_group should not error');

    // Stop recording
    const zipPath = tmpPath('groups.zip');
    await client.call('tools/call', {
      name: 'browser_record_stop',
      arguments: { path: zipPath },
    });

    const { tmpDir, extractedDir } = unzipRecording(zipPath);
    try {
      const events = readRecordingEvents(extractedDir);

      // Look for group before event
      const beforeEvents = events.filter(e => e.type === 'before' && e.title === 'test-group' && e.method === 'tracingGroup');
      assert.ok(beforeEvents.length > 0, 'Should have before event with title "test-group" and method "tracingGroup"');

      // Look for matching after event
      const callId = beforeEvents[0].callId;
      const afterEvents = events.filter(e => e.type === 'after' && e.callId === callId);
      assert.ok(afterEvents.length > 0, 'Should have matching after event with same callId');
    } finally {
      cleanupDir(tmpDir);
    }
  });

  test('browser_record_start_chunk / stop_chunk saves chunk zip', async () => {
    await client.call('tools/call', {
      name: 'browser_record_start',
      arguments: {},
    });

    // First chunk: navigate
    await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/example` },
    });

    // Stop first chunk
    const chunkPath1 = tmpPath('chunk1.zip');
    const chunk1Resp = await client.call('tools/call', {
      name: 'browser_record_stop_chunk',
      arguments: { path: chunkPath1 },
    });
    assert.ok(!chunk1Resp.result.isError, 'stop_chunk should not error');
    assert.ok(chunk1Resp.result.content[0].text.includes('Chunk saved'), 'Should confirm chunk saved');

    // Start second chunk
    await client.call('tools/call', {
      name: 'browser_record_start_chunk',
      arguments: {},
    });

    // Navigate again
    await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/example` },
    });

    // Stop second chunk
    const chunkPath2 = tmpPath('chunk2.zip');
    await client.call('tools/call', {
      name: 'browser_record_stop_chunk',
      arguments: { path: chunkPath2 },
    });

    // Verify both files exist and have events
    assert.ok(fs.existsSync(chunkPath1), 'Chunk 1 should exist');
    assert.ok(fs.existsSync(chunkPath2), 'Chunk 2 should exist');

    const { tmpDir: td1, extractedDir: ed1 } = unzipRecording(chunkPath1);
    const { tmpDir: td2, extractedDir: ed2 } = unzipRecording(chunkPath2);
    try {
      const events1 = readRecordingEvents(ed1);
      assert.ok(events1.length > 0, 'Chunk 1 should have events');
      const events2 = readRecordingEvents(ed2);
      assert.ok(events2.length > 0, 'Chunk 2 should have events');
    } finally {
      cleanupDir(td1);
      cleanupDir(td2);
    }

    // Stop recording to clean up
    const stopPath = tmpPath('chunks-final.zip');
    await client.call('tools/call', {
      name: 'browser_record_stop',
      arguments: { path: stopPath },
    });
  });

  test('browser_record_start with title sets trace viewer title', async () => {
    await client.call('tools/call', {
      name: 'browser_record_start',
      arguments: { title: 'My Test Title' },
    });

    await client.call('tools/call', {
      name: 'browser_navigate',
      arguments: { url: `${baseURL}/example` },
    });

    const zipPath = tmpPath('title.zip');
    await client.call('tools/call', {
      name: 'browser_record_stop',
      arguments: { path: zipPath },
    });

    const { tmpDir, extractedDir } = unzipRecording(zipPath);
    try {
      const events = readRecordingEvents(extractedDir);
      assert.strictEqual(events[0].title, 'My Test Title', 'First event should have the custom title');
    } finally {
      cleanupDir(tmpDir);
    }
  });
});

describe('MCP Server: regression fixes', () => {
  let client;

  before(async () => {
    client = new MCPClient();
    await client.start();
    await client.call('initialize', { capabilities: {} });
    await client.call('tools/call', { name: 'browser_navigate', arguments: { url: `${baseURL}/example` } });
  });

  after(() => {
    client.stop();
  });

  const tool = (name, args = {}) => client.call('tools/call', { name, arguments: args });

  test('browser_sleep accepts a stringified number (#85)', async () => {
    const r = await tool('browser_sleep', { ms: '100' });
    assert.ok(!r.result.isError, `ms:"100" should be accepted: ${JSON.stringify(r.result)}`);
  });

  test('browser_count returns an integer (#149)', async () => {
    const r = await tool('browser_count', { selector: 'a' });
    assert.ok(!r.result.isError, 'count should not error');
    assert.ok(/^\d+$/.test(r.result.content[0].text.trim()), `count should be an integer, got: ${r.result.content[0].text}`);
  });

  test('browser_evaluate returning "" gives {type:text,text:""} not invalid_union (#154)', async () => {
    const r = await tool('browser_evaluate', { expression: "[].join(',')" });
    assert.ok(!r.result.isError, `empty result should not error: ${JSON.stringify(r.result)}`);
    const c = r.result.content[0];
    assert.strictEqual(c.type, 'text');
    assert.strictEqual(c.text, '', 'empty string result must carry an explicit empty text field');
  });

  test('browser_get_attribute on an absent attribute does not error (#153)', async () => {
    const r = await tool('browser_get_attribute', { selector: 'h1', attribute: 'data-nonexistent' });
    assert.ok(!r.result.isError, `absent attribute should not error: ${JSON.stringify(r.result)}`);
    assert.strictEqual(r.result.content[0].type, 'text');
  });

  test('browser_get_text on an empty element returns "" (#157)', async () => {
    await tool('browser_navigate', { url: 'data:text/html,<div id="e"></div>' });
    const r = await tool('browser_get_text', { selector: '#e' });
    assert.ok(!r.result.isError, `empty text should not error: ${JSON.stringify(r.result)}`);
    assert.strictEqual(r.result.content[0].text, '');
    await tool('browser_navigate', { url: `${baseURL}/example` });
  });

  test('browser_set_cookie derives domain from the page when omitted (#152)', async () => {
    const r = await tool('browser_set_cookie', { name: 'tc', value: 'abc' });
    assert.ok(!r.result.isError, `set_cookie without domain should succeed: ${JSON.stringify(r.result)}`);
  });

  test('browser_storage_state parses cookies without crashing (#150)', async () => {
    const r = await tool('browser_storage_state', {});
    assert.ok(!r.result.isError, `storage_state should not crash: ${JSON.stringify(r.result)}`);
  });

  test('browser_screenshot annotate:true returns an image (#156)', async () => {
    const r = await tool('browser_screenshot', { annotate: true });
    assert.ok(!r.result.isError, `annotate should not crash: ${JSON.stringify(r.result)}`);
    const img = r.result.content.find((c) => c.type === 'image');
    assert.ok(img && img.data && img.data.length > 100, 'should return image data');
  });
});

describe('MCP Server: Touch gestures', () => {
  /** @type {MCPClient} */
  let client;

  before(async () => {
    client = new MCPClient();
    await client.start();
    await client.call('initialize', {
      protocolVersion: '2024-11-05',
      capabilities: {},
      clientInfo: { name: 'test-touch', version: '1.0.0' },
    });
    // Own page with no links to activate; document-level capture recorder with
    // touch-action:none so a swipe is not turned into a scroll (pointercancel).
    await client.call('tools/call', { name: 'browser_navigate', arguments: { url: 'about:blank' } });
  });

  after(async () => {
    await client.call('tools/call', { name: 'browser_stop', arguments: {} });
    client.stop();
  });

  const tool = (name, args) => client.call('tools/call', { name, arguments: args });
  const RECORDER = "(function(){document.documentElement.style.touchAction='none';document.body.style.touchAction='none';window.__ev=[];if(!window.__touchrec){window.__touchrec=true;for(const t of ['pointerdown','pointermove','pointerup'])document.addEventListener(t,e=>window.__ev.push({type:t,x:e.clientX,y:e.clientY,pt:e.pointerType}),true);}return 'ok'})()";

  const setup = () => tool('browser_evaluate', { expression: RECORDER });
  const evalText = async (expression) => {
    const r = await tool('browser_evaluate', { expression });
    assert.ok(!r.result.isError, `evaluate should not error: ${expression}`);
    return r.result.content[0].text;
  };

  test('browser_tap drives a touch pointerdown at the point', async () => {
    await setup();
    const tap = await tool('browser_tap', { x: 60, y: 80 });
    assert.ok(!tap.result.isError, 'tap should not error');
    assert.match(tap.result.content[0].text, /Tapped at \(60, 80\)/);
    const summary = await evalText("(function(){var d=window.__ev.find(e=>e.type==='pointerdown');return [d.pt,d.x,d.y].join('|')})()");
    assert.match(summary, /touch\|60\|80/, 'records a touch pointerdown at (60, 80)');
  });

  test('browser_swipe presses at start, moves while held, releases at end', async () => {
    await setup();
    const swipe = await tool('browser_swipe', { x1: 40, y1: 100, x2: 240, y2: 100, duration: 200 });
    assert.ok(!swipe.result.isError, 'swipe should not error');
    const summary = await evalText("(function(){var e=window.__ev;return [e.every(x=>x.pt==='touch'),e.find(x=>x.type==='pointerdown').x,e.filter(x=>x.type==='pointermove').length>0,e[e.length-1].type,e[e.length-1].x].join('|')})()");
    assert.match(summary, /true\|40\|true\|pointerup\|240/, 'drags a held touch pointer from start to end');
  });

  test('browser_swipe with a direction starts at the named edge', async () => {
    await setup();
    const [, h] = JSON.parse(await evalText('JSON.stringify([window.innerWidth, window.innerHeight])'));
    const swipe = await tool('browser_swipe', { direction: 'right', from: 'left', distance: 150 });
    assert.ok(!swipe.result.isError, 'swipe should not error');
    const y = Math.floor(h / 2);
    assert.match(swipe.result.content[0].text, new RegExp(`Swiped from \\(0, ${y}\\) to \\(150, ${y}\\)`));
    const summary = await evalText("(function(){var e=window.__ev;var d=e.find(x=>x.type==='pointerdown');var u=e[e.length-1];return [d.x,d.y,u.type,u.x,u.y].join('|')})()");
    assert.strictEqual(summary, `0|${y}|pointerup|150|${y}`);
  });

  test('browser_swipe from a corner starts on the corner pixel', async () => {
    await setup();
    const [w] = JSON.parse(await evalText('JSON.stringify([window.innerWidth, window.innerHeight])'));
    const swipe = await tool('browser_swipe', { direction: 'down', from: 'top-right', distance: 100 });
    assert.ok(!swipe.result.isError, 'swipe should not error');
    const summary = await evalText("(function(){var e=window.__ev;var d=e.find(x=>x.type==='pointerdown');var u=e[e.length-1];return [d.x,d.y,u.type,u.x,u.y].join('|')})()");
    assert.strictEqual(summary, `${w - 1}|0|pointerup|${w - 1}|100`);
  });

  test('browser_swipe rejects an unknown direction', async () => {
    const swipe = await tool('browser_swipe', { direction: 'sideways' });
    assert.ok(swipe.result.isError, 'should be an error');
    assert.match(swipe.result.content[0].text, /direction must be one of up, down, left, right/);
  });

  test('browser_long_press holds a touch pointer then releases', async () => {
    await setup();
    const lp = await tool('browser_long_press', { x: 120, y: 120, duration: 300 });
    assert.ok(!lp.result.isError, 'long press should not error');
    assert.match(lp.result.content[0].text, /Long-pressed at \(120, 120\)/);
    const summary = await evalText("(function(){var e=window.__ev;var d=e.find(x=>x.type==='pointerdown');return [d.pt,d.x,d.y,!!e.find(x=>x.type==='pointerup')].join('|')})()");
    assert.match(summary, /touch\|120\|120\|true/, 'holds then releases a touch pointer');
  });
});

describe('MCP Server: select empty value (#730)', () => {
  /** @type {MCPClient} */
  let client;

  before(async () => {
    client = new MCPClient();
    await client.start();
    await client.call('initialize', {
      protocolVersion: '2024-11-05',
      capabilities: {},
      clientInfo: { name: 'test-select', version: '1.0.0' },
    });
    await client.call('tools/call', { name: 'browser_navigate', arguments: { url: 'about:blank' } });
  });

  after(async () => {
    await client.call('tools/call', { name: 'browser_stop', arguments: {} });
    client.stop();
  });

  const tool = (name, args) => client.call('tools/call', { name, arguments: args });

  // An <option value=""> (the common None/placeholder) must be selectable; the
  // agent handler used to reject "" with "value is required".
  test('browser_select can select an <option value="">', async () => {
    await tool('browser_set_content', {
      html: '<select id="s"><option value="a" selected>Alpha</option><option value="">None</option><option value="b">Beta</option></select>',
    });

    const sel = await tool('browser_select', { selector: '#s', value: '' });
    assert.ok(!sel.result.isError, `select "" should not error: ${JSON.stringify(sel.result)}`);

    const check = await tool('browser_evaluate', {
      expression: "document.querySelector('#s').value === '' ? 'SELECTED_EMPTY' : 'got:' + document.querySelector('#s').value",
    });
    assert.ok(!check.result.isError, 'evaluate should not error');
    assert.match(check.result.content[0].text, /SELECTED_EMPTY/, 'the empty-value option should be selected');
  });
});

describe('MCP Server: find by intent', () => {
  /** @type {MCPClient} */
  let client;
  let pattern;

  before(async () => {
    const env = { ...process.env, VIBIUM_LOAD_AI_ENV: '0' };
    for (const key of Object.keys(env)) {
      if (key.startsWith('VIBIUM_AI_') || /_API_KEY$/.test(key)) delete env[key];
    }
    pattern = require('../helpers/test-server').PATTERN_PNG.toString('base64');
    client = new MCPClient();
    await client.start(env);
    await client.call('initialize', {
      protocolVersion: '2024-11-05',
      capabilities: {},
      clientInfo: { name: 'test-find', version: '1.0.0' },
    });
    await client.call('tools/call', { name: 'browser_navigate', arguments: { url: `${baseURL}/find-images` } });
  });

  after(async () => {
    await client.call('tools/call', { name: 'browser_stop', arguments: {} });
    client.stop();
  });

  const tool = (name, args) => client.call('tools/call', { name, arguments: args });

  test('the find tools declare the locator contract', async () => {
    const list = await client.call('tools/list', {});
    const find = list.result.tools.find((t) => t.name === 'browser_find');
    const all = list.result.tools.find((t) => t.name === 'browser_find_all');
    for (const t of [find, all]) {
      for (const key of ['description', 'image', 'css', 'selector', 'tag', 'role', 'strategy', 'details']) {
        assert.ok(t.inputSchema.properties[key], `${t.name} should accept ${key}`);
      }
      assert.deepStrictEqual(t.inputSchema.properties.strategy.enum, ['auto', 'cv', 'vlm', 'tree']);
    }
    assert.ok(all.inputSchema.properties.limit);
  });

  test('a description resolves in the tree and returns a structured ref', async () => {
    const r = await tool('browser_find', { description: 'the Add to Cart button' });
    assert.ok(!r.result.isError, r.result.content[0].text);
    assert.match(r.result.content[0].text, /^@e\d+ \[button\] "Add to Cart"$/);
    const [m] = r.result.structuredContent;
    assert.strictEqual(m.source, 'tree');
    assert.strictEqual(m.tag, 'button');
    assert.ok(m.selector, 'a DOM-backed match carries its selector');
    const click = await tool('browser_click', { selector: m.ref });
    assert.ok(!click.result.isError, click.result.content[0].text);
  });

  test('selector and css are exact and never call a model', async () => {
    const css = await tool('browser_find', { css: 'h1' });
    assert.match(css.result.content[0].text, /\[h1\] "Gallery"/);
    const sel = await tool('browser_find', { selector: 'h1' });
    assert.strictEqual(sel.result.structuredContent[0].ref, css.result.structuredContent[0].ref, 'the same element keeps its ref');
    const bad = await tool('browser_find', { css: 'h1', strategy: 'vlm' });
    assert.ok(bad.result.isError);
    assert.match(bad.result.content[0].text, /never by a model/);
  });

  test('a CSS-looking description is a miss that names the css form', async () => {
    const r = await tool('browser_find', { description: 'h1', timeout: 300 });
    assert.ok(r.result.isError);
    assert.match(r.result.content[0].text, /css/);
    assert.match(r.result.content[0].text, /none is configured/);
  });

  test('an image is matched locally and every copy gets a ref', async () => {
    const r = await tool('browser_find_all', { image: pattern, details: true });
    assert.ok(!r.result.isError, r.result.content[0].text);
    const matches = r.result.structuredContent;
    assert.strictEqual(matches.length, 3);
    for (const m of matches) {
      assert.strictEqual(m.source, 'image');
      assert.strictEqual(m.box.width, 96);
      assert.strictEqual(m.details.method, 'sift');
    }
    const none = await tool('browser_find_all', { image: require('../helpers/test-server').makePatternPNG(4242).toString('base64'), timeout: 300 });
    assert.ok(!none.result.isError);
    assert.deepStrictEqual(none.result.structuredContent, []);
    const vlm = await tool('browser_find', { image: pattern, strategy: 'vlm' });
    assert.ok(vlm.result.isError);
    assert.match(vlm.result.content[0].text, /configured vision model/);
  });

  test('image rejects anything but PNG or JPEG bytes', async () => {
    const r = await tool('browser_find', { image: Buffer.from('not an image').toString('base64') });
    assert.ok(r.result.isError);
    assert.match(r.result.content[0].text, /PNG or JPEG/);
  });
});
