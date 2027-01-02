'use strict';
// Connects the page to the program in the worker. Loaded before the page's own
// scripts, which run as in the desktop program and do not know about this.
(function () {
  const { play, version, size, site } = JSON.parse(document.getElementById('web').textContent);
  const worker = new Worker('worker.js?' + version);
  const words = {
    de: ['Der Editor wird geladen', 'Beim ersten Mal kann das etwas dauern.', 'Der Editor funktioniert in diesem Browser leider nicht.', 'Programm für Mac, Windows und Ubuntu', 'Impressum', 'Datenschutz', 'Deine Übung existiert nur in diesem Tab. Speichere sie, bevor du ihn schließt.', 'Alles ist heruntergeladen. Der Editor startet.'],
    en: ['Loading the editor', 'This only takes a moment the first time.', 'The editor does not run in this browser.', 'Program for Mac, Windows and Ubuntu', 'Legal notice', 'Privacy', 'The exercise is only in this tab. Save it before you close it.', 'Everything is downloaded. The editor is starting.'],
    fr: ['Chargement de l’éditeur', 'Ce n’est un peu long que la première fois.', 'L’éditeur ne fonctionne pas dans ce navigateur.', 'Programme pour Mac, Windows et Ubuntu', 'Mentions légales', 'Confidentialité', 'L’exercice n’existe que dans cet onglet. Enregistre-le avant de le fermer.', 'Tout est téléchargé. L’éditeur démarre.'],
    es: ['Cargando el editor', 'Solo tarda un poco la primera vez.', 'El editor no funciona en este navegador.', 'Programa para Mac, Windows y Ubuntu', 'Aviso legal', 'Privacidad', 'El ejercicio solo está en esta pestaña. Guárdalo antes de cerrarla.', 'Todo está descargado. El editor se está iniciando.'],
    it: ['Caricamento dell’editor', 'Ci vuole un po’ solo la prima volta.', 'L’editor non funziona in questo browser.', 'Programma per Mac, Windows e Ubuntu', 'Note legali', 'Privacy', 'L’esercizio esiste solo in questa scheda. Salvalo prima di chiuderla.', 'Tutto è scaricato. L’editor si sta avviando.'],
    nl: ['De editor wordt geladen', 'De eerste keer kan dit even duren.', 'De editor werkt helaas niet in deze browser.', 'Programma voor Mac, Windows en Ubuntu', 'Colofon', 'Privacy', 'Je oefening bestaat alleen in dit tabblad. Sla de oefening op voordat je het sluit.', 'Alles is gedownload. De editor start nu.'],
    pl: ['Wczytywanie edytora', 'Za pierwszym razem może to chwilę potrwać.', 'Edytor niestety nie działa w tej przeglądarce.', 'Program dla systemów Mac, Windows i Ubuntu', 'Informacje prawne', 'Prywatność', 'Ćwiczenie istnieje tylko w tej karcie. Zapisz je, zanim ją zamkniesz.', 'Wszystko jest pobrane. Edytor się uruchamia.'],
    pt: ['Carregando o editor', 'Na primeira vez, isso pode demorar um pouco.', 'Infelizmente, o editor não funciona neste navegador.', 'Programa para Mac, Windows e Ubuntu', 'Aviso legal', 'Privacidade', 'Seu exercício existe apenas nesta aba. Salve-o antes de fechá-la.', 'Tudo foi baixado. O editor está iniciando.'],
    tr: ['Düzenleyici yükleniyor', 'İlk seferde biraz sürebilir.', 'Düzenleyici bu tarayıcıda çalışmıyor.', 'Mac, Windows ve Ubuntu için program', 'Yasal bilgiler', 'Gizlilik', 'Alıştırmanız yalnızca bu sekmede duruyor. Sekmeyi kapatmadan önce kaydedin.', 'Her şey indirildi. Düzenleyici başlatılıyor.'],
    uk: ['Завантаження редактора', 'Першого разу це може тривати трохи довше.', 'На жаль, редактор не працює в цьому браузері.', 'Програма для Mac, Windows та Ubuntu', 'Правова інформація', 'Конфіденційність', 'Ваша вправа існує лише в цій вкладці. Збережіть її, перш ніж закрити вкладку.', 'Усе завантажено. Редактор запускається.'],
    cs: ['Načítání editoru', 'Napoprvé to může chvíli trvat.', 'Editor v tomto prohlížeči bohužel nefunguje.', 'Program pro Mac, Windows a Ubuntu', 'Právní informace', 'Ochrana údajů', 'Cvičení existuje jen na této kartě. Než ji zavřete, uložte ho.', 'Vše je staženo. Editor se spouští.'],
    sv: ['Redigeraren läses in', 'Första gången kan det ta en stund.', 'Redigeraren fungerar tyvärr inte i den här webbläsaren.', 'Program för Mac, Windows och Ubuntu', 'Juridisk information', 'Integritet', 'Din övning finns bara på den här fliken. Spara den innan du stänger fliken.', 'Allt är nedladdat. Redigeraren startar.'],
    da: ['Editoren indlæses', 'Første gang kan det tage et øjeblik.', 'Editoren virker desværre ikke i denne browser.', 'Program til Mac, Windows og Ubuntu', 'Juridiske oplysninger', 'Privatliv', 'Din øvelse findes kun på denne fane. Gem den, før du lukker fanen.', 'Alt er hentet. Editoren starter.'],
  };
  const word = (language) => words[language.slice(0, 2)] || words.en;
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
    const body = typeof options.body === 'string' ? new TextEncoder().encode(options.body).buffer : options.body;
    const answer = new Promise((resolve) => { port1.onmessage = ({ data }) => { port1.close(); resolve(data); }; });
    send({ frame: false, method: options.method || 'GET', url: address, headers: Object.entries(options.headers || {}), body }, port2);
    const { status, headers, body: data } = await answer;
    return new Response(data, { status, headers });
  };

  // Files of the exercise have an address in the preview only, which this page
  // cannot use. So it gets their content.
  const shown = new Map();
  window.webMedia = async (node, address) => {
    await started;
    const { port1, port2 } = new MessageChannel();
    const answer = new Promise((resolve) => { port1.onmessage = ({ data }) => { port1.close(); resolve(data); }; });
    send({ frame: true, method: 'GET', url: new URL(address, play).pathname, headers: [] }, port2);
    const { status, headers, body } = await answer;
    if (status !== 200) return;
    URL.revokeObjectURL(shown.get(address));
    node.src = URL.createObjectURL(new Blob([body], { type: new Headers(headers).get('Content-Type') }));
    if (node.tagName === 'IMG') node.addEventListener('load', () => URL.revokeObjectURL(node.src), { once: true });
    else shown.set(address, node.src);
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
    pickMany: (endings) => answers.pick(endings, true),
    pick: (endings, multiple = false) => new Promise((resolve) => {
      const input = Object.assign(document.createElement('input'), { type: 'file', accept: endings, multiple });
      input.addEventListener('cancel', () => resolve({}));
      input.addEventListener('change', async () => {
        try {
          resolve({ files: await Promise.all([...input.files].map(async (file) => ({ name: file.name, data: await file.arrayBuffer() }))) });
        } catch { resolve({}); }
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
    if (data.type === 'loaded') {
      if (bar.hidden) return; // it has failed
      if (data.loaded < size) { bar.value = data.loaded; return; }
      // What follows cannot be counted: the bar only shows that it goes on.
      bar.removeAttribute('value');
      loading.querySelector('p').textContent = word(own)[7];
    }
    else if (data.type === 'failed') failed(data.message);
    else if (data.type === 'started') {
      try { await bridge(data.path); } catch (error) { failed(error.message); return; }
      ready();
      if (!bar.hidden) loading.hidden = true; // the program may have ended meanwhile
    } else if (data.type === 'ask') {
      const answer = await answers[data.kind](data.detail);
      worker.postMessage({ type: 'answer', id: data.id, ...answer }, (answer.files || []).map((file) => file.data));
    } else if (data.type === 'download') {
      const link = Object.assign(document.createElement('a'), { download: data.name, href: URL.createObjectURL(new Blob([data.data])) });
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 60000);
    }
  };
  worker.postMessage({ type: 'start', play, version });

  addEventListener('beforeunload', (event) => { if (state.open && (state.dirty || unsent())) event.preventDefault(); });
  // What only the web page has: links below the start page.
  window.webFooter = (language, feedback) => {
    const [, , , program, legal, privacy, tab] = word(language);
    const folder = language === 'de' ? '' : '/en';
    const link = (textContent, href) => Object.assign(document.createElement('a'), { textContent, href });
    // A new tab, so that the exercise in this one stays. The address is the one of
    // feedbackPage in app/ai.go.
    const ask = Object.assign(link(feedback, `${site}${folder}/#${language === 'de' ? 'mitreden' : 'feedback'}`), { target: '_blank', rel: 'noopener noreferrer' });
    return { note: tab, links: [ask, link(program, `${site}${folder}/`), link(legal, `${site}/impressum`), link(privacy, `${site}${folder}/${language === 'de' ? 'datenschutz' : 'privacy'}`), link('GitHub', 'https://github.com/digitalworkhorse-ai/opencourseauthor')] };
  };
})();
