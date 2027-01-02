'use strict';
// Runs web/editor/worker.js with the real program once for every tab. The tabs
// share a stand-in for IndexedDB and for the Web Locks. See web_test.go.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const [folder, glue, program, empty] = process.argv.slice(2);
const read = (file) => fs.readFileSync(file);
const later = () => new Promise((resolve) => setTimeout(resolve, Math.random() * 4));

// Just what worker.js uses. Transactions run one after the other and write all
// or nothing.
// wait is how long a tab waits for a lock, instead of the five seconds of the
// program.
function browser({ locks = true, wait = 5000 } = {}) {
  const stored = new Map();
  const held = new Map(); // name of a lock -> when it is free again
  const world = { stored, full: false, tabs: 0 };
  let last = Promise.resolve();

  const transaction = (copy) => {
    const queue = [];
    const changes = [];
    const done = {};
    const request = (task) => { const one = {}; queue.push([one, task]); return one; };
    const found = (range) => [...stored.keys()].filter((key) => !range || key >= range.lower && key <= range.upper).sort();
    done.objectStore = () => ({
      get: (key) => request(() => stored.has(key) ? copy(stored.get(key)) : undefined),
      getAll: (range) => request(() => found(range).map((key) => copy(stored.get(key)))),
      getAllKeys: (range) => request(() => found(range)),
      put: (data, key) => { const value = copy(data); return request(() => { changes.push([key, value]); }); },
      delete: (key) => request(() => { changes.push([key]); }),
    });
    last = last.then(async () => {
      await later();
      while (queue.length) {
        const [one, task] = queue.shift();
        one.result = task();
        one.onsuccess?.();
      }
      if (world.full && changes.length) {
        done.error = new Error('QuotaExceededError');
        done.onabort();
        return;
      }
      for (const [key, value] of changes) value ? stored.set(key, value) : stored.delete(key);
      done.oncomplete();
    });
    return done;
  };

  const manager = {
    request(name, { signal } = {}, task) {
      const before = held.get(name) || Promise.resolve();
      let free;
      const mine = new Promise((resolve) => { free = resolve; });
      held.set(name, before.then(() => mine));
      return new Promise((resolve, reject) => {
        signal?.addEventListener('abort', () => { free(); reject(new Error('AbortError')); });
        before.then(async () => {
          if (signal?.aborted) return;
          await task();
          free();
          resolve();
        });
      });
    },
  };
  world.locks = manager;

  world.tab = async () => {
    const posted = new Map();
    const context = vm.createContext({
      console: { log: () => {}, warn: () => {}, error: console.error },
      TextEncoder, TextDecoder, URL, Blob, crypto, performance, clearTimeout, AbortController,
      setTimeout: (task, ms) => setTimeout(task, ms === 5000 ? wait : ms),
      navigator: locks ? { locks: manager } : {},
      IDBKeyRange: { bound: (lower, upper) => ({ lower, upper }) },
    });
    context.onmessage = null;
    const Bytes = vm.runInContext('Uint8Array', context);
    const copy = (data) => new Bytes(data);
    context.indexedDB = {
      open() {
        const request = { result: { transaction: () => transaction(copy), createObjectStore: () => {}, close: () => {} } };
        setImmediate(() => request.onsuccess());
        return request;
      },
    };
    context.WebAssembly = WebAssembly; // compileStreaming needs the Response of this realm
    context.fetch = async (address) => {
      const name = address.split('?')[0];
      const wasm = name === 'editor.wasm';
      return new Response(read(wasm ? program : empty), { headers: { 'Content-Type': wasm ? 'application/wasm' : 'application/zip' } });
    };
    context.importScripts = (...names) => {
      for (const name of names) vm.runInContext(read(name === 'wasm_exec.js' ? glue : path.join(folder, name)).toString(), context, { filename: name });
    };
    let started;
    const ready = new Promise((resolve, reject) => { started = { resolve, reject }; });
    context.postMessage = (message) => {
      if (message.type === 'started') started.resolve();
      else if (message.type === 'failed') started.reject(new Error(message.message));
      else posted.set(message.type, message);
    };
    vm.runInContext(read(path.join(folder, 'worker.js')).toString(), context, { filename: 'worker.js' });
    context.onmessage({ data: { type: 'start', play: 'http://play.invalid', version: 'test' }, ports: [] });
    await ready;

    const call = (url, body) => new Promise((resolve) => {
      const port = { postMessage: ({ status, body: data }) => resolve({ status, text: Buffer.from(data || []).toString() }) };
      const bytes = body && copy(Buffer.from(JSON.stringify(body))).buffer;
      context.onmessage({ data: { frame: false, method: body ? 'POST' : 'GET', url, headers: [['X-OpenCourseAuthor', '1']], body: bytes }, ports: [port] });
    });
    const ok = async (url, body) => {
      const answer = await call(url, body);
      assert.equal(answer.status, 200, `${url} ${answer.text}`);
      return JSON.parse(answer.text);
    };
    return {
      call, ok,
      language: (code) => ok('/api/language', { language: code }),
      toured: () => ok('/api/toured', {}),
      add: (name) => ok('/api/design', { action: 'add', design: { name } }),
      designs: async () => (await ok('/api/design')).list.map((design) => design.name),
    };
  };

  // Waits until nothing is being written any more.
  world.settled = async () => {
    let seen;
    do {
      seen = last;
      await seen;
      await new Promise((resolve) => setTimeout(resolve, 10));
    } while (seen !== last);
  };
  const json = (name) => stored.has(`/settings/${name}`) ? JSON.parse(Buffer.from(stored.get(`/settings/${name}`)).toString()) : undefined;
  world.settings = async () => { await world.settled(); return json('settings.json'); };
  world.designs = async () => { await world.settled(); return (json('design.json')?.list || []).map((design) => design.name).sort(); };
  return world;
}

const tests = {
  async 'settings of another tab stay'() {
    const world = browser();
    const a = await world.tab();
    const b = await world.tab();
    await a.language('fr');
    await b.toured();
    assert.deepEqual(await world.settings(), { language: 'fr', toured: true });
  },

  async 'designs of another tab stay'() {
    const world = browser();
    const a = await world.tab();
    const b = await world.tab();
    await a.add('Design C');
    await b.add('Design D');
    assert.deepEqual(await world.designs(), ['Design C', 'Design D']);
    assert.deepEqual((await b.designs()).sort(), ['Design C', 'Design D']);
    // What was stored before a tab opened and what came later.
    const c = await world.tab();
    await c.add('Design E');
    await a.add('Design F');
    assert.deepEqual(await world.designs(), ['Design C', 'Design D', 'Design E', 'Design F']);
  },

  async 'changes at the same moment'() {
    const world = browser();
    const a = await world.tab();
    const b = await world.tab();
    const names = [...Array(10).keys()].map((i) => `Design ${i}`);
    await Promise.all([...names.map((name, i) => (i % 2 ? a : b).add(name)), a.language('fr'), b.toured()]);
    assert.deepEqual(await world.designs(), names);
    assert.deepEqual(await world.settings(), { language: 'fr', toured: true });
  },

  async 'without Web Locks'() {
    const world = browser({ locks: false });
    const a = await world.tab();
    const b = await world.tab();
    await a.language('fr');
    await b.toured();
    assert.deepEqual(await world.settings(), { language: 'fr', toured: true });
    await a.add('Design C');
    await b.add('Design D');
    assert.deepEqual(await world.designs(), ['Design C', 'Design D']);
    // Nothing keeps two tabs apart here. One may be told to try again, but what
    // was reported as saved is there.
    for (let round = 0; round < 5; round++) {
      const answers = await Promise.all([a, b].map((tab, i) => tab.call('/api/design', { action: 'add', design: { name: `${round}-${i}` } })));
      assert.ok(answers.some(({ status }) => status === 200));
      const now = await world.designs();
      answers.forEach(({ status }, i) => assert.equal(now.includes(`${round}-${i}`), status === 200));
    }
  },

  async 'storage that is full'() {
    const world = browser();
    const a = await world.tab();
    const b = await world.tab();
    await a.add('Design C');
    await world.settled();
    world.full = true;
    await a.add('Design D'); // as before, it stays in the tab
    await a.language('fr');
    await world.settled();
    world.full = false;
    assert.deepEqual(await world.designs(), ['Design C']);
    await a.add('Design E');
    assert.deepEqual(await world.designs(), ['Design C', 'Design D', 'Design E']);
    // What another tab stored in the meantime wins over what never was.
    await world.settled();
    world.full = true;
    await a.add('never stored');
    await world.settled();
    world.full = false;
    await b.add('Design F');
    await a.add('Design G');
    assert.deepEqual(await world.designs(), ['Design C', 'Design D', 'Design E', 'Design F', 'Design G']);
  },

  async 'a lock that is not given back'() {
    const world = browser({ wait: 100 });
    const a = await world.tab();
    let release;
    world.locks.request('/settings/settings.json.lock', {}, () => new Promise((resolve) => { release = resolve; }));
    const { status, text } = await a.call('/api/toured', {});
    assert.equal(status, 500);
    assert.match(text, /another window/);
    assert.equal(await world.settings(), undefined);
    release();
    await a.toured();
    assert.deepEqual(await world.settings(), { toured: true });
  },

  async 'a damaged file is set aside once'() {
    const world = browser();
    world.stored.set('/settings/design.json', new Uint8Array(Buffer.from('not json')));
    const a = await world.tab();
    await world.settled();
    assert.deepEqual([...world.stored.keys()], ['/settings/design.json.damaged']);
    const b = await world.tab();
    await a.add('Design C');
    await b.add('Design D');
    await world.settled();
    assert.deepEqual([...world.stored.keys()].sort(), ['/settings/design.json', '/settings/design.json.damaged']);
    assert.equal(Buffer.from(world.stored.get('/settings/design.json.damaged')).toString(), 'not json');
    assert.deepEqual(await world.designs(), ['Design C', 'Design D']);
  },
};

(async () => {
  let failed = 0;
  for (const [name, test] of Object.entries(tests)) {
    let timer;
    try {
      await Promise.race([test(), new Promise((_, reject) => { timer = setTimeout(() => reject(new Error('no answer')), 20000); })]);
      console.log('ok  ', name);
    } catch (error) {
      failed++;
      console.log('FAIL', name, error.message);
    }
    clearTimeout(timer);
  }
  process.exit(failed ? 1 : 0); // the programs run on
})();
