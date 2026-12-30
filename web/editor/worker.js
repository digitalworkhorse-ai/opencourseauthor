'use strict';
// Runs the program. The page and the preview send their requests here.
importScripts('files.js', 'wasm_exec.js');

const questions = new Map(); // waiting for an answer of the page
const store = (mode, task) => new Promise((resolve, reject) => {
  const request = indexedDB.open('opencourseauthor', 1);
  request.onupgradeneeded = () => request.result.createObjectStore('settings');
  request.onerror = () => reject(request.error);
  request.onsuccess = () => {
    const transaction = request.result.transaction('settings', mode);
    const result = task(transaction.objectStore('settings'));
    transaction.oncomplete = () => { request.result.close(); resolve(result.result); };
    transaction.onerror = transaction.onabort = () => { request.result.close(); reject(transaction.error); };
  };
});

// Settings and designs stay in the browser. Everything else is a download.
globalThis.fileWritten = (path, data) => {
  const name = path.slice(path.lastIndexOf('/') + 1);
  if (path.startsWith('/settings/')) store('readwrite', (all) => all.put(data, path)).catch((error) => console.warn('settings:', error));
  else if (path.startsWith('/files/') && !name.startsWith('.')) postMessage({ type: 'download', name, data }, [data.buffer]);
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
  let loaded = 0;
  const load = async (name) => {
    const response = await fetch(`${name}?${version}`);
    if (!response.ok) throw new Error(`${name}: ${response.status}`);
    const parts = [];
    for (const reader = response.body.getReader(); ;) {
      const { done, value } = await reader.read();
      if (done) break;
      parts.push(value);
      loaded += value.length;
      postMessage({ type: 'loaded', loaded });
    }
    return new Uint8Array(await new Blob(parts).arrayBuffer());
  };
  const [program, vendor, types, settings] = await Promise.all([load('editor.wasm'), load('h5p.zip'), load('content-types.zip'),
    store('readonly', (all) => all.getAllKeys()).then((keys) => Promise.all(keys.map(async (key) => [key, await store('readonly', (all) => all.get(key))]))).catch(() => [])]);
  for (const [path, data] of settings) memory.put(path, data);
  globalThis.vendorArchive = vendor;
  globalThis.typesArchive = types;
  globalThis.started = (path) => {
    delete globalThis.vendorArchive;
    delete globalThis.typesArchive;
    running = true;
    for (const [data, port] of early.splice(0)) answer(data, port);
    postMessage({ type: 'started', path });
  };
  const go = new Go();
  const { instance } = await WebAssembly.instantiate(program, go.importObject);
  go.run(instance).then(() => postMessage({ type: 'failed', message: 'the program ended' }));
}
