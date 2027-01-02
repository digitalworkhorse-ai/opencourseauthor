'use strict';
// Runs web/editor/worker.js with the real program, and web/editor/web.js with a
// stand-in for the page. See web_test.go.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const [folder, glue, program, empty] = process.argv.slice(2);
const read = (file) => fs.readFileSync(file);
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const files = ['editor.wasm', 'h5p.zip', 'content-types.zip'];

const unhandled = [];
process.on('unhandledRejection', (error) => unhandled.push(error));

async function until(what, check) {
  for (let i = 0; i < 1000; i++) {
    if (check()) return;
    await pause(10);
  }
  throw new Error(`never: ${what}`);
}

// A worker that loads the program. faults names what goes wrong with a file:
// 'status', 'network', 'cut', 'garbage' or 'type'. held keeps the archives back
// until release is called.
function worker({ faults = {}, held = false } = {}) {
  let release;
  const gate = held ? new Promise((resolve) => { release = resolve; }) : Promise.resolve();
  const messages = [];
  const state = { messages, running: false, release };
  const context = vm.createContext({
    console: { log: () => {}, warn: () => {}, error: () => {} },
    TextEncoder, TextDecoder, URL, Blob, crypto, performance, setTimeout, clearTimeout, AbortController,
    WebAssembly, // compileStreaming needs the Response of this realm
    navigator: {},
    IDBKeyRange: { bound: (lower, upper) => ({ lower, upper }) },
  });
  context.onmessage = null;
  context.indexedDB = {
    open() { // there is no storage, which is not a reason to stop
      const request = { error: new Error('no storage') };
      setImmediate(() => request.onerror());
      return request;
    },
  };
  context.fetch = async (address) => {
    const name = address.split('?')[0];
    const wasm = name === 'editor.wasm';
    if (!wasm) await gate;
    const fault = faults[name];
    if (fault === 'network') throw new TypeError('network error');
    let data = read(wasm ? program : empty);
    if (fault === 'garbage') data = Buffer.from('neither a program nor an archive');
    if (fault === 'cut') {
      let sent = false;
      data = new ReadableStream({
        pull(controller) {
          if (sent) controller.error(new TypeError('connection lost'));
          else controller.enqueue(new Uint8Array(read(wasm ? program : empty).subarray(0, 10)));
          sent = true;
        },
      });
    }
    const type = wasm && fault !== 'type' ? 'application/wasm' : 'application/octet-stream';
    return new Response(data, { status: fault === 'status' ? 500 : 200, headers: { 'Content-Type': type } });
  };
  context.importScripts = (...names) => {
    for (const name of names) vm.runInContext(read(name === 'wasm_exec.js' ? glue : path.join(folder, name)).toString(), context, { filename: name });
    const run = context.Go.prototype.run;
    context.Go.prototype.run = function (instance) { state.running = true; return run.call(this, instance); };
  };
  context.postMessage = (message) => messages.push(message);
  vm.runInContext(read(path.join(folder, 'worker.js')).toString(), context, { filename: 'worker.js' });
  context.onmessage({ data: { type: 'start', play: 'http://play.invalid', version: 'test' }, ports: [] });
  state.has = (type) => messages.some((message) => message.type === type);
  return state;
}

// The page of the editor while it loads.
function page({ size = 100 } = {}) {
  const element = () => ({ hidden: false, textContent: '' });
  const heading = element();
  const text = element();
  const bar = { hidden: false, value: 0, max: 0, indeterminate: false, removeAttribute(name) { if (name === 'value') this.indeterminate = true; } };
  const loading = { hidden: false, querySelector: (name) => ({ h1: heading, p: text, progress: bar })[name] };
  const listeners = new Set();
  const state = { loading, heading, text, bar, frame: null, timers: [] };
  const context = vm.createContext({
    console: { error: () => {} },
    URL, Blob, Response, TextEncoder, MessageChannel,
    navigator: { languages: ['en'] },
    document: {
      getElementById: (id) => id === 'web' ? { textContent: JSON.stringify({ play: 'http://play.invalid', site: '', version: 'test', size }) } : loading,
      createElement: () => ({ contentWindow: {} }),
      body: { append: (frame) => { state.frame = frame; } },
    },
    Worker: class { constructor() { state.worker = this; } postMessage() {} },
    addEventListener: (type, listener) => type === 'message' && listeners.add(listener),
    removeEventListener: (type, listener) => listeners.delete(listener),
    setTimeout: (task) => state.timers.push(task),
    clearTimeout: () => {},
    fetch: () => {},
  });
  context.window = context;
  vm.runInContext(read(path.join(folder, 'web.js')).toString(), context, { filename: 'web.js' });
  state.from = (data) => state.worker.onmessage({ data });
  state.bridge = (error) => {
    for (const listener of [...listeners]) listener({ data: { type: 'bridge', error }, origin: 'http://play.invalid', source: state.frame.contentWindow, ports: [] });
  };
  return state;
}

function shows(shown, message) {
  assert.equal(shown.loading.hidden, false);
  assert.equal(shown.bar.hidden, true);
  assert.equal(shown.heading.textContent, 'The editor does not run in this browser.');
  assert.equal(shown.text.textContent, message);
}

const tests = {
  async 'the program is compiled and started while the archives arrive'() {
    const one = worker({ held: true });
    await until('running without the archives', () => one.running);
    assert.equal(one.has('started'), false);
    one.release();
    await until('started', () => one.has('started'));
    assert.equal(one.has('failed'), false);
    const counted = one.messages.filter(({ type }) => type === 'loaded').at(-1).loaded;
    assert.equal(counted, fs.statSync(program).size + 2 * fs.statSync(empty).size);
  },

  async 'a server that does not name the program application/wasm'() {
    const one = worker({ faults: { 'editor.wasm': 'type' } });
    await until('started', () => one.has('started'));
    assert.equal(one.has('failed'), false);
  },

  async 'what cannot be loaded is reported'() {
    const cases = files.flatMap((name) => ['status', 'network', 'cut'].map((fault) => [name, fault]));
    cases.push(['editor.wasm', 'garbage'], ['h5p.zip', 'garbage']); // the second ends the program
    for (const [name, fault] of cases) {
      const one = worker({ faults: { [name]: fault } });
      await until(`failed with ${name} ${fault}`, () => one.has('failed'));
      await pause(20);
      assert.equal(one.has('started'), false, `${name} ${fault}`);
    }
    // The program already runs when an archive fails.
    const late = worker({ held: true, faults: { 'h5p.zip': 'status' } });
    await until('running', () => late.running);
    late.release();
    await until('failed', () => late.has('failed'));
    assert.match(late.messages.find(({ type }) => type === 'failed').message, /h5p\.zip: 500/);
  },

  async 'the page shows that it goes on after the download'() {
    const shown = page();
    await shown.from({ type: 'loaded', loaded: 60 });
    assert.equal(shown.bar.value, 60);
    assert.equal(shown.bar.indeterminate, false);
    await shown.from({ type: 'loaded', loaded: 100 });
    assert.equal(shown.bar.indeterminate, true);
    assert.equal(shown.text.textContent, 'Everything is downloaded. The editor is starting.');
    const started = shown.from({ type: 'started', path: '/secret' });
    shown.bridge();
    await started;
    assert.equal(shown.loading.hidden, true);
  },

  async 'the page shows what went wrong'() {
    const early = page();
    await early.from({ type: 'failed', message: 'h5p.zip: 500' });
    await early.from({ type: 'loaded', loaded: 100 }); // the other files still arrive
    shows(early, 'h5p.zip: 500');

    const thrown = page();
    thrown.worker.onerror({ message: 'broken' });
    shows(thrown, 'broken');

    const refused = page();
    await refused.from({ type: 'loaded', loaded: 100 });
    const one = refused.from({ type: 'started', path: '/secret' });
    refused.bridge('SecurityError');
    await one;
    shows(refused, 'SecurityError');

    const silent = page();
    await silent.from({ type: 'loaded', loaded: 100 });
    const two = silent.from({ type: 'started', path: '/secret' });
    silent.timers[0]();
    await two;
    shows(silent, 'the preview does not start');

    const ended = page();
    const three = ended.from({ type: 'started', path: '/secret' });
    await ended.from({ type: 'failed', message: 'the program ended' });
    ended.bridge();
    await three;
    shows(ended, 'the program ended');
  },
};

(async () => {
  let failed = 0;
  for (const [name, test] of Object.entries(tests)) {
    let timer;
    try {
      await Promise.race([test(), new Promise((_, reject) => { timer = setTimeout(() => reject(new Error('no answer')), 60000); })]);
      assert.deepEqual(unhandled.splice(0), [], 'unhandled rejections');
      console.log('ok  ', name);
    } catch (error) {
      failed++;
      console.log('FAIL', name, error.message);
    }
    clearTimeout(timer);
  }
  process.exit(failed ? 1 : 0); // the programs run on
})();
