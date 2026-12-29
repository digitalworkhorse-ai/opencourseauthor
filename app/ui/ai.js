'use strict';
// Drafts with the AI account of the user. The program talks to the provider,
// keys and sign-ins are never on this page again after they were entered.

let aiRequest; // running request, can be cancelled

async function callAI(path, body = {}) {
  aiRequest = new AbortController();
  const response = await fetch('/api/ai/' + path, {
    method: 'POST', signal: aiRequest.signal,
    headers: { 'Content-Type': 'application/json', 'X-OpenCourseAuthor': '1' },
    body: JSON.stringify(body),
  });
  const result = await response.json();
  if (!response.ok) throw new Error(texts.ai[result.reason] || result.message);
  return result;
}

const browse = (page) => call('/api/ai/browse', { page }).catch((error) => showError(error.message));

// Every kind says how a draft becomes the content that people would type.
const fromDraft = {
  'H5P.MultiChoice': (draft) => [
    { path: ['question'], value: toHTML(draft.question, 'p') },
    { path: ['answers'], value: draft.answers.map(({ text, correct }) => newAnswer(text, correct)) },
  ],
  'H5P.TrueFalse': (draft) => [
    { path: ['question'], value: toHTML(draft.question, 'p') },
    { path: ['correct'], value: String(!!draft.correct) },
  ],
  'H5P.Blanks': (draft) => [
    { path: ['text'], value: toHTML(draft.question, 'p') },
    { path: ['questions'], value: draft.sentences.map((line) => toHTML(line, 'p')) },
  ],
  'H5P.DragText': (draft) => [
    { path: ['taskDescription'], value: toHTML(draft.question, 'p') },
    { path: ['textField'], value: escapeText(draft.sentences.join('\n')) },
  ],
  'H5P.MarkTheWords': (draft) => [
    { path: ['taskDescription'], value: toHTML(draft.question, 'p') },
    { path: ['textField'], value: toParagraphs(draft.sentences.join('\n')) },
  ],
};

async function showAI() {
  const a = texts.ai;
  const dialog = el('dialog', { className: 'ai' });
  dialog.addEventListener('close', () => { aiRequest?.abort(); dialog.remove(); });
  const problem = el('p', { className: 'warn', role: 'alert', hidden: true });
  const cancel = () => button({ textContent: t.cancel }, () => dialog.close());
  const link = (label, page) => button({ className: 'all', textContent: label }, () => browse(page));

  // Runs a request with the buttons off and shows what is going on.
  const busy = async (label, task) => {
    problem.hidden = true;
    const controls = [...dialog.querySelectorAll('button, input, textarea')].filter((c) => c.textContent !== t.cancel && !c.disabled);
    const note = el('p', { className: 'note', role: 'status', textContent: label });
    controls.forEach((c) => { c.disabled = true; });
    problem.before(note);
    try {
      await task();
    } catch (error) {
      if (error.name === 'AbortError') return;
      problem.textContent = error.message;
      problem.hidden = false;
    } finally {
      note.remove();
      controls.forEach((c) => { c.disabled = false; });
    }
  };

  const showPlan = () => {
    dialog.replaceChildren(el('h2', { textContent: a.planTitle }), el('p', { textContent: a.planText }),
      el('div', { className: 'buttons' }, button({ className: 'primary', textContent: a.gotIt }, async () => show(await call('/api/ai'))),
        button({ textContent: a.manageUsage }, () => browse('chatgpt'))));
  };

  const connect = () => {
    const keyForm = (provider, name, about) => {
      const key = el('input', { type: 'password', placeholder: a.key, autocomplete: 'off', spellcheck: false });
      key.setAttribute('aria-label', `${name}: ${a.key}`);
      const form = el('form', { className: 'provider' }, el('h3', { textContent: name }), el('p', { className: 'note', textContent: about }),
        el('div', { className: 'buttons' }, key, el('button', { textContent: a.useKey })), link(a.createKey, provider));
      form.addEventListener('submit', (event) => {
        event.preventDefault();
        const value = key.value;
        busy('…', async () => {
          const next = await callAI('connect', { provider, key: value });
          key.value = '';
          show(next);
        });
      });
      return form;
    };
    const signIn = button({ className: 'chatgpt', textContent: a.chatgpt }, () => busy(a.waiting, async () => {
      await callAI('connect', { provider: 'chatgpt' });
      showPlan();
    }));
    dialog.replaceChildren(el('h2', { textContent: a.connect }), el('p', { textContent: a.connectText }), problem,
      el('div', { className: 'provider' }, el('h3', { textContent: 'ChatGPT' }), el('p', { className: 'note', textContent: a.chatgptText }), signIn),
      keyForm('claude', 'Claude', a.claudeText), keyForm('openai', 'OpenAI', a.openaiText),
      el('p', { className: 'note', textContent: a.kept }), el('div', { className: 'buttons end' }, cancel()));
  };

  const write = ({ provider, name }) => {
    const topic = el('textarea', { rows: 5, placeholder: a.topic });
    topic.setAttribute('aria-label', a.topic);
    const make = button({ className: 'primary', textContent: a.make }, () => {
      const kind = state.library.split(' ')[0];
      if (!topic.value.trim()) { topic.focus(); return; }
      busy(a.working, async () => {
        const draft = await callAI('draft', { topic: topic.value });
        await edit(...fromDraft[kind](draft));
        dialog.close();
        render();
      });
    });
    const account = el('p', { className: 'note' }, provider === 'chatgpt' ? a.usingPlan : a.connected.replace('{provider}', name), ' ');
    if (provider === 'chatgpt') account.append(link(a.manageUsage, 'chatgpt'), ' ');
    account.append(button({ className: 'all', textContent: a.disconnect }, () => busy('…', async () => show(await callAI('disconnect')))));
    dialog.replaceChildren(el('h2', { textContent: a.draft }), topic,
      el('p', { className: 'note', textContent: a.sent.replace('{provider}', name) }),
      el('p', { className: 'note', textContent: a.replaces }), problem,
      el('div', { className: 'buttons' }, make, cancel()), account);
    topic.focus();
  };

  const show = (next) => (next.provider ? write(next) : connect());
  show(await call('/api/ai'));
  document.body.append(dialog);
  dialog.showModal();
}

const aiButton = () => button({ className: 'all', textContent: texts.ai.draft }, () => run(showAI));
