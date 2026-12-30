'use strict';
// Connects the page to the program in the worker. Loaded before the page's own
// scripts, which run as in the desktop program and do not know about this.
(function () {
  const { play, version, size, site } = JSON.parse(document.getElementById('web').textContent);
  const worker = new Worker('worker.js?' + version);
  const words = {
    de: ['Der Editor wird geladen', 'Nur beim ersten Mal dauert das etwas.', 'Der Editor läuft in diesem Browser nicht.', 'Programm für Mac, Windows und Ubuntu', 'Impressum', 'Datenschutz', 'Die Übung ist nur in diesem Tab. Speichere sie, bevor du ihn schließt.'],
    en: ['Loading the editor', 'This only takes a moment the first time.', 'The editor does not run in this browser.', 'Program for Mac, Windows and Ubuntu', 'Legal notice', 'Privacy', 'The exercise is only in this tab. Save it before you close it.'],
    fr: ['Chargement de l’éditeur', 'Ce n’est un peu long que la première fois.', 'L’éditeur ne fonctionne pas dans ce navigateur.', 'Programme pour Mac, Windows et Ubuntu', 'Mentions légales', 'Confidentialité', 'L’exercice n’existe que dans cet onglet. Enregistre-le avant de le fermer.'],
    es: ['Cargando el editor', 'Solo tarda un poco la primera vez.', 'El editor no funciona en este navegador.', 'Programa para Mac, Windows y Ubuntu', 'Aviso legal', 'Privacidad', 'El ejercicio solo está en esta pestaña. Guárdalo antes de cerrarla.'],
    it: ['Caricamento dell’editor', 'Ci vuole un po’ solo la prima volta.', 'L’editor non funziona in questo browser.', 'Programma per Mac, Windows e Ubuntu', 'Note legali', 'Privacy', 'L’esercizio esiste solo in questa scheda. Salvalo prima di chiuderla.'],
  };
  const word = (language) => words[language] || words.en;
  const own = navigator.languages.map((code) => code.slice(0, 2)).find((code) => words[code]) || 'en';

  // The page while the program loads.
  const loading = document.getElementById('loading');
  const bar = loading.querySelector('progress');
  loading.querySelector('h1').textContent = word(own)[0];
  loading.querySelector('p').textContent = word(own)[1];
  bar.max = size;
  let failed = (message) => {
    console.error(message);
    loading.hidden = false;
    loading.querySelector('h1').textContent = word(own)[2];
    loading.querySelector('p').textContent = message;
    bar.hidden = true;
  };

  // Requests of the page to the program do not go to the internet.
  let ready;
  const started = new Promise((resolve) => { ready = resolve; });
  const send = (request, port) => worker.postMessage(request, request.body ? [port, request.body] : [port]);
  const network = window.fetch.bind(window);
  window.fetch = async (address, options = {}) => {
    if (typeof address !== 'string' || !address.startsWith('/api/')) return network(address, options);
    await started;
    const { port1, port2 } = new MessageChannel();
    const body = options.body === undefined ? undefined : new TextEncoder().encode(options.body).buffer;
    const answer = new Promise((resolve) => { port1.onmessage = ({ data }) => { port1.close(); resolve(data); }; });
    send({ frame: false, method: options.method || 'GET', url: address, headers: Object.entries(options.headers || {}), body }, port2);
    const { status, headers, body: data } = await answer;
    return new Response(data, { status, headers });
  };

  // The preview has an address of its own, because exercises run scripts. Its
  // service worker sends every request through the bridge to us.
  addEventListener('message', ({ data, origin, ports }) => {
    if (origin !== play || data?.type !== 'request') return;
    send({ frame: true, method: data.method, url: data.url, headers: data.headers, body: data.body }, ports[0]);
  });
  const bridge = (path) => new Promise((resolve, reject) => {
    const frame = document.createElement('iframe');
    frame.hidden = true;
    frame.src = `${play}/bridge.html?${path.slice(1)}`;
    const timer = setTimeout(() => reject(new Error('the preview does not start')), 20000);
    addEventListener('message', function receive({ data, origin, source }) {
      if (origin !== play || source !== frame.contentWindow || data?.type !== 'bridge') return;
      removeEventListener('message', receive);
      clearTimeout(timer);
      if (data.error) reject(new Error(data.error));
      else resolve();
    });
    document.body.append(frame);
  });

  const answers = {
    pick: (endings) => new Promise((resolve) => {
      const input = Object.assign(document.createElement('input'), { type: 'file', accept: endings });
      input.addEventListener('cancel', () => resolve({}));
      input.addEventListener('change', async () => {
        const file = input.files[0];
        try { resolve(file ? { file: { name: file.name, data: await file.arrayBuffer() } } : {}); } catch { resolve({}); }
      });
      input.click();
    }),
    discard: () => new Promise((resolve) => {
      const { unsaved, unsavedText, continue: go, cancel } = texts.dialogs;
      let yes = false;
      const dialog = el('dialog', {}, el('h2', { textContent: unsaved }), el('p', { textContent: unsavedText }),
        el('div', { className: 'buttons end' }, button({ className: 'primary', textContent: go }, () => { yes = true; dialog.close(); }),
          button({ textContent: cancel }, () => dialog.close())));
      dialog.addEventListener('close', () => { dialog.remove(); resolve({ yes }); });
      document.body.append(dialog);
      dialog.showModal();
    }),
  };
  worker.onerror = (event) => failed(event.message || 'worker');
  worker.onmessage = async ({ data }) => {
    if (data.type === 'loaded') bar.value = data.loaded;
    else if (data.type === 'failed') failed(data.message);
    else if (data.type === 'started') {
      try { await bridge(data.path); } catch (error) { failed(error.message); return; }
      ready();
      loading.hidden = true;
    } else if (data.type === 'ask') {
      const answer = await answers[data.kind](data.detail);
      worker.postMessage({ type: 'answer', id: data.id, ...answer }, answer.file ? [answer.file.data] : []);
    } else if (data.type === 'download') {
      const link = Object.assign(document.createElement('a'), { download: data.name, href: URL.createObjectURL(new Blob([data.data])) });
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 60000);
    }
  };
  worker.postMessage({ type: 'start', play, version });

  addEventListener('beforeunload', (event) => { if (state.open && state.dirty) event.preventDefault(); });
  // What only the web page has: links below the start page.
  window.webFooter = (language) => {
    const [, , , program, legal, privacy, tab] = word(language);
    const folder = language === 'de' ? '' : '/en';
    const link = (textContent, href) => Object.assign(document.createElement('a'), { textContent, href });
    return { note: tab, links: [link(program, `${site}${folder}/`), link(legal, `${site}/impressum`), link(privacy, `${site}${folder}/${language === 'de' ? 'datenschutz' : 'privacy'}`), link('GitHub', 'https://github.com/digitalworkhorse-ai/opencourseauthor')] };
  };
})();
