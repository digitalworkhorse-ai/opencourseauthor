'use strict';
// Runs the program. The page and the preview send their requests here.
importScripts('files.js', 'wasm_exec.js');

const questions = new Map(); // waiting for an answer of the page
const store = (mode, task) => new Promise((resolve, reject) => {
  const request = indexedDB.open('opencourseauthor', 1);
  request.onupgradeneeded = () => request.result.createObjectStore('settings');
  request.onerror = () => reject(request.error);
  request.onsuccess = () => {
    try { // the program waits for this, so it has to end in every case
      const transaction = request.result.transaction('settings', mode);
      transaction.oncomplete = () => { request.result.close(); resolve(); };
      transaction.onerror = transaction.onabort = () => { request.result.close(); reject(transaction.error); };
      task(transaction.objectStore('settings'));
    } catch (error) {
      request.result.close();
      reject(error);
    }
  };
});

// Every tab has its own copy of the settings in memory, but all share what is
// stored. known is what was stored when this tab last read or wrote it.
const known = new Map(); // path -> data
const same = (a, b) => a === b || !!a && !!b && a.length === b.length && a.every((byte, i) => byte === b[i]);

// refresh takes over what other tabs have stored in paths that start with
// prefix. What nobody else has changed stays as it is in memory: it may be
// newer there, if storing it failed.
async function refresh(prefix) {
  const range = IDBKeyRange.bound(prefix, prefix + '\uffff');
  let keys, values;
  await store('readonly', (all) => { keys = all.getAllKeys(range); values = all.getAll(range); });
  const now = new Map(keys.result.map((path, i) => [path, values.result[i]]));
  for (const path of new Set([...now.keys(), ...[...known.keys()].filter((path) => path.startsWith(prefix))])) {
    const data = now.get(path);
    if (same(data, known.get(path))) continue;
    if (data) {
      memory.put(path, data.slice()); // the program changes it in place
      known.set(path, data);
    } else {
      memory.remove(path);
      known.delete(path);
    }
  }
}

// keep stores changes, pairs of a path and its data or nothing to remove it,
// all of them or none. It does none and reports false if another tab has
// changed one of the paths since this one has read it.
async function keep(changes) {
  let others = false;
  await store('readwrite', (all) => {
    let waiting = changes.length;
    for (const [path] of changes) {
      const request = all.get(path);
      request.onsuccess = () => {
        others ||= !same(request.result, known.get(path));
        if (--waiting || others) return;
        for (const [to, data] of changes) data ? all.put(data, to) : all.delete(to);
      };
    }
  });
  if (others) return false;
  for (const [path, data] of changes) data ? known.set(path, data) : known.delete(path);
  return true;
}

// Holds a lock that all tabs share while the program reads a file, or reads,
// changes and writes it, see app/lock_js.go. name is the lock file of the
// desktop program. done gets the way to unlock, or nothing if another tab has
// the lock for longer than wait milliseconds.
globalThis.lockStored = (name, wait, done) => {
  const locked = () => new Promise((unlock) => {
    refresh(name.replace(/\.lock$/, ''))
      .catch((error) => console.warn('settings:', error))
      .then(() => done(unlock));
  });
  if (!navigator.locks) { locked(); return; } // keep still protects what others stored
  const givenUp = new AbortController();
  const timer = setTimeout(() => givenUp.abort(), wait);
  navigator.locks.request(name, { signal: givenUp.signal }, () => { clearTimeout(timer); return locked(); })
    .catch((error) => {
      clearTimeout(timer);
      if (givenUp.signal.aborted) done(null);
      else { console.warn('settings:', error); locked(); }
    });
};

// Settings and designs stay in the browser. Everything else is a download.
// from is the former path, if the file was renamed. For the settings the result
// is a promise, false if another tab was faster.
const inSettings = (path) => path.startsWith('/settings/') && !path.slice(path.lastIndexOf('/') + 1).startsWith('.');
globalThis.fileWritten = (path, data, from) => {
  const name = path.slice(path.lastIndexOf('/') + 1);
  if (inSettings(path)) {
    const changes = [[path, data]];
    if (from && inSettings(from)) changes.push([from]); // a damaged file that was set aside
    // If the browser cannot store it, it stays in this tab.
    return keep(changes).catch((error) => { console.warn('settings:', error); return true; });
  }
  if (path.startsWith('/files/') && !name.startsWith('.')) postMessage({ type: 'download', name, data }, [data.buffer]);
};
let picked = 0;
globalThis.askPage = (kind, detail, done) => {
  if (kind === 'target') { // the browser decides where downloads go
    done(`/files/${++picked}/${detail}`);
    return;
  }
  const id = crypto.randomUUID();
  questions.set(id, done);
  postMessage({ type: 'ask', id, kind, detail });
};

const largest = 8 << 20;
function answer({ frame, method, url, headers, body }, port) {
  headers = [...headers].map(([name, value]) => {
    // Players ask for all the rest of a video. Give it to them in pieces.
    const open = name.toLowerCase() === 'range' && /^bytes=(\d+)-$/.exec(value);
    return [name, open ? `bytes=${open[1]}-${Number(open[1]) + largest - 1}` : value];
  });
  handle(frame, method, url, headers, body && new Uint8Array(body), (status, type, data) => {
    port.postMessage({ status, headers: type, body: data?.buffer }, data ? [data.buffer] : []);
  });
}

const early = [];
let running = false;
onmessage = ({ data, ports }) => {
  if (data.type === 'start') start(data).catch((error) => postMessage({ type: 'failed', message: String(error) }));
  else if (data.type === 'answer') {
    const done = questions.get(data.id);
    questions.delete(data.id);
    if (!data.files?.length) { done(data.yes ? 'yes' : ''); return; }
    done(data.files.map((file) => {
      const path = `/files/${++picked}/${file.name}`;
      memory.put(path, new Uint8Array(file.data));
      return path;
    }).join('\n'));
  } else if (running) answer(data, ports[0]);
  else early.push([data, ports[0]]);
};

async function start({ play, version }) {
  globalThis.playOrigin = play;
  const failed = (error) => postMessage({ type: 'failed', message: String(error) });
  let loaded = 0;
  const get = async (name) => {
    const response = await fetch(`${name}?${version}`);
    if (!response.ok) throw new Error(`${name}: ${response.status}`);
    return response;
  };
  const read = async (response) => {
    const parts = [];
    for (const reader = response.body.getReader(); ;) {
      const { done, value } = await reader.read();
      if (done) break;
      parts.push(value);
      loaded += value.length;
      postMessage({ type: 'loaded', loaded });
    }
    return new Blob(parts);
  };
  const load = async (name) => new Uint8Array(await (await read(await get(name))).arrayBuffer());
  // The program is compiled while it arrives. A browser can only keep the result
  // for later starts if it gets the response as it came, so a copy is counted.
  const compile = async () => {
    const response = await get('editor.wasm');
    const counted = read(response.clone());
    const [module] = await Promise.all([
      // A server that does not name the file application/wasm.
      WebAssembly.compileStreaming(response).catch(async () => WebAssembly.compile(await (await counted).arrayBuffer())),
      counted,
    ]);
    return module;
  };
  const archives = Promise.all([load('h5p.zip'), load('content-types.zip'),
    refresh('/settings/').catch((error) => console.warn('settings:', error))]);
  // The program starts before the archives are there and asks for them.
  globalThis.awaitArchives = (done) => archives.then(([vendor, types]) => {
    globalThis.vendorArchive = vendor;
    globalThis.typesArchive = types;
    done();
  }).catch(failed);
  globalThis.started = (path) => {
    delete globalThis.vendorArchive;
    delete globalThis.typesArchive;
    running = true;
    for (const [data, port] of early.splice(0)) answer(data, port);
    postMessage({ type: 'started', path });
  };
  const run = async () => {
    const module = await compile();
    const go = new Go();
    const instance = await WebAssembly.instantiate(module, go.importObject);
    go.run(instance).then(() => failed('the program ended'), failed);
  };
  await Promise.all([run(), archives]);
}
