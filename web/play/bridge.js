'use strict';
// Lives in a hidden frame of the editor. It passes requests of the preview
// from the service worker to the editor, together with the port for the answer.
const editor = '@EDITOR@';
navigator.serviceWorker.addEventListener('message', ({ data, ports }) => parent.postMessage(data, editor, [ports[0], ...(data.body ? [data.body] : [])]));
navigator.serviceWorker.startMessages();
(async () => {
  await navigator.serviceWorker.register('/sw.js');
  await navigator.serviceWorker.ready;
  if (!navigator.serviceWorker.controller) await new Promise((resolve) => { navigator.serviceWorker.addEventListener('controllerchange', resolve, { once: true }); });
  parent.postMessage({ type: 'bridge' }, editor);
})().catch((error) => parent.postMessage({ type: 'bridge', error: String(error) }, editor));
