'use strict';
// Answers every address below the secret folder of an open editor. Nothing of
// an exercise is on the server.
addEventListener('install', () => skipWaiting());
addEventListener('activate', (event) => event.waitUntil(clients.claim()));
addEventListener('fetch', (event) => {
  const url = new URL(event.request.url);
  const folder = url.pathname.split('/')[1];
  if (url.origin !== location.origin || !/^[A-Z2-7]{26}$/.test(folder)) return;
  event.respondWith(answer(event.request, url, folder));
});

async function answer(request, url, folder) {
  const all = await clients.matchAll({ type: 'window', includeUncontrolled: true });
  const bridge = all.find((client) => client.url === `${location.origin}/bridge.html?${folder}`);
  if (!bridge) return new Response('The editor is closed.', { status: 404 });
  const body = request.method === 'GET' || request.method === 'HEAD' ? undefined : await request.arrayBuffer();
  const { port1, port2 } = new MessageChannel();
  const reply = new Promise((resolve) => { port1.onmessage = ({ data }) => { port1.close(); resolve(data); }; });
  bridge.postMessage({ type: 'request', method: request.method, url: url.pathname + url.search, headers: [...request.headers], body }, body ? [port2, body] : [port2]);
  const { status, headers, body: data } = await reply;
  return new Response(status === 204 || status === 304 ? null : data, { status, headers });
}
