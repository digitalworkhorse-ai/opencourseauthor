'use strict';
// Changes with the AI account of the user. The program talks to the provider,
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
      el('div', { className: 'provider' }, el('h3', { textContent: 'Claude Code' }), el('p', { className: 'note', textContent: a.claudeCodeText }),
        el('div', { className: 'buttons' }, button({ textContent: a.useKey }, () => busy('…', async () => show(await callAI('connect', { provider: 'claudecode' }))))), link(a.claudeCodeGet, 'claudecode')),
      keyForm('claude', 'Claude', a.claudeText), keyForm('openai', 'OpenAI', a.openaiText),
      el('p', { className: 'note', textContent: a.kept }), claudeApp(), el('div', { className: 'buttons end' }, cancel()));
  };

  // The Claude app can use this program as a tool.
  const claudeApp = () => el('div', { className: 'provider' }, el('h3', { textContent: a.claudeApp }), el('p', { className: 'note', textContent: a.claudeAppText }),
    el('div', { className: 'buttons' }, button({ textContent: a.claudeAppSave }, (event) => {
      const place = event.currentTarget.parentElement;
      busy('…', async () => {
        if ((await callAI('bundle')).saved) place.replaceChildren(el('p', { className: 'note', role: 'status', textContent: a.claudeAppSaved }));
      });
    })));

  const account = ({ provider, name }) => {
    dialog.replaceChildren(el('h2', { textContent: a.account }),
      el('p', { textContent: provider === 'chatgpt' ? a.usingPlan : a.connected.replace('{provider}', name) }), problem, claudeApp(),
      el('div', { className: 'buttons' }, button({ className: 'primary', textContent: a.gotIt }, () => dialog.close()),
        ...(provider === 'chatgpt' ? [button({ textContent: a.manageUsage }, () => browse('chatgpt'))] : []),
        button({ textContent: a.disconnect }, () => busy('…', async () => show(await callAI('disconnect'))))));
  };

  const show = (next) => {
    aiAccount = next;
    showAssist();
    showSettingsState();
    if (next.provider) account(next);
    else connect();
  };
  show(await call('/api/ai'));
  document.body.append(dialog);
  dialog.showModal();
}

// The field below the sheet: one sentence fills a new exercise or changes it.
let aiAccount; // {provider, name}, asked for once
let compare; // the last change: {note, content, before}

// The H5P editor writes some values in its own way. So its content is taken
// once after it has loaded, to see later whether somebody changed anything.
const editorText = async () => JSON.stringify(await askEditor());
async function untouched() {
  for (let i = 0; i < 40; i++) {
    await new Promise((resolve) => { setTimeout(resolve, 500); });
    if (mode !== 'full' || !$('h5p')) return undefined;
    try {
      const text = await editorText();
      if (text === await editorText()) return text;
    } catch { /* still loading */ }
  }
  return undefined;
}

// Shows on the sheet that the AI writes, and at which step it is.
function showWriting(step) {
  let sheet = document.querySelector('.writing');
  if (!step) { sheet?.remove(); return; }
  if (!sheet) {
    const line = (y, width, number) => [stroke(`M34 ${y}h${width}`, 'write line' + number), stroke(`M10 ${y - 1}l4 4 7-9`, 'tick write line' + number)];
    sheet = el('div', { className: 'writing' }, drawing(130, 96, [stroke('M26 4v88', 'margin'), ...line(18, 84, 1), ...line(38, 58, 2), ...line(58, 72, 3), ...line(78, 44, 4)]),
      el('p', { role: 'status' }), el('p', { className: 'note', textContent: texts.ai.working }));
    $('desk').append(sheet);
  }
  sheet.querySelector('p').textContent = step;
}

// Plans an exercise for the task and makes an empty one. Returns the plan.
// source names the documents of a chosen folder, see chosen.js.
async function createFor(task, source) {
  ({ types, languages: typeLanguages } = await call('/api/types'));
  const plan = await callAI('choose', { task, ...source });
  const agreed = await showPlanned(plan);
  if (!agreed) return undefined;
  await loadPreferences(); // for a language that the content types do not have
  if (!await startFile(agreed.library, agreed.title, typeLanguages.includes(plan.language) ? plan.language : exerciseLanguage())) return undefined;
  return agreed.points;
}

// Names the documents behind a change: "Sources: Script.pdf (p. 3, 5–7)".
const sourceText = (sources) => (sources?.length ? t.material.sources.replace('{files}', () => sources.map(({ file, pages, slides }) =>
  file + (pages ? ` (${(slides ? t.material.slide : t.material.page).replace('{pages}', pages)})` : '')).join(', ')) : '');

async function showResult(result, more) {
  state = await call('/api/state');
  compare = { note: [more, result.note, sourceText(result.sources), t.pictures[result.missing]].filter(Boolean).join(' '), content: JSON.stringify(state.content), changed: result.changed, before: false };
  render();
  refreshPreview();
  if (mode === 'full') compare.untouched = untouched();
}

// Lets the AI look for wrong and ambiguous answers. first is what it said
// about a new exercise, which stays as it is if the check does not work.
async function checkAnswers(task, first, source) {
  showWriting(texts.ai.checking);
  try {
    const result = await callAI('change', { task, check: true, keep: Boolean(first), ...source });
    const missing = [first?.missing, result.missing].includes('busy') ? 'busy' : first?.missing || result.missing;
    await showResult(first ? { ...result, missing, sources: result.sources?.length ? result.sources : first.sources } : result, first?.note);
  } catch (error) {
    if (!first) throw error;
    if (error.name !== 'AbortError') compare.note += ' ' + texts.ai.notChecked;
  }
}

// Makes a new exercise from the documents of a chosen folder, with the same
// steps as the field below. Says whether there is one.
let makeFromFolder; // set by setupAssist

function setupAssist() {
  const a = texts.ai;
  const form = $('assist');
  const task = el('textarea', { id: 'task', rows: 1 });
  const go = el('button', { className: 'primary', textContent: a.go });
  const stop = button({ type: 'button', textContent: t.cancel, hidden: true }, () => aiRequest?.abort());
  const note = el('p', { className: 'note', role: 'status' });
  form.replaceChildren(icon('write'), el('div', { className: 'buttons' }, task, go, stop), note);
  const fit = () => { task.style.height = 'auto'; task.style.height = task.scrollHeight + 'px'; };
  task.addEventListener('input', fit);
  task.addEventListener('keydown', (event) => {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) { event.preventDefault(); form.requestSubmit(); }
  });
  // from: documents of a chosen folder and the description, instead of the field.
  const work = async (check, from) => {
    // Nothing else can change the exercise until the answer is there.
    go.disabled = task.readOnly = $('work').inert = true;
    go.hidden = !(stop.hidden = false);
    note.replaceChildren();
    const begin = Boolean(from) || choosing || !state.open;
    const source = from && { folder: from.folder, files: from.files };
    let made = false;
    let plan;
    try {
      if (from || materialInUse().length) {
        showWriting(t.material.reading);
        if (!from) await call('/api/material/read', {}); // takes a moment the first time
      }
      if (check) {
        if (mode === 'full') await collect(false);
        await checkAnswers('');
        return true;
      }
      const wish = from ? from.task : task.value;
      if (begin) {
        showWriting(a.choosing);
        if (!(plan = await createFor(wish, source))) return false;
      } else if (mode === 'full') await collect(false);
      const fresh = state.fresh;
      showWriting(fresh ? a.making : a.changing);
      const open = inside !== null ? pointPath().slice(0, -1) : slide !== null ? sectionPath() : [];
      const result = await callAI('change', { task: wish, plan, open: open.join('/'), ...source });
      made = true;
      await showResult(result);
      if (result.changed) {
        task.value = '';
        fit();
      }
      if (fresh && result.changed) await checkAnswers(wish, result, source);
    } catch (error) {
      if (error.name !== 'AbortError') throw error;
    } finally {
      if (begin && !made && state.open && !choosing) { // not into an empty exercise
        choosing = 'home';
        render();
      }
      showWriting();
      go.disabled = task.readOnly = $('work').inert = false;
      go.hidden = !(stop.hidden = true);
      showAssist();
    }
    return made;
  };
  makeFromFolder = (from) => work(false, from);
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    if (go.disabled) return;
    const check = event.submitter === null && form.dataset.check;
    delete form.dataset.check;
    if (!check && !task.value.trim()) { task.focus(); return; }
    run(async () => {
      if (!aiAccount?.provider) { await showAI(); return; }
      await work(check);
    });
  });
  if (!window.webFooter) call('/api/ai').then((next) => { aiAccount = next; showAssist(); }, () => {});
}

function showAssist() {
  const a = texts.ai;
  const form = $('assist');
  form.hidden = Boolean(window.webFooter) || !aiAccount || (state.open && !choosing && mode === 'design');
  const begin = choosing || !state.open;
  form.classList.toggle('begin', begin);
  if (form.hidden || form.querySelector('.primary').disabled) return;
  const label = begin ? a.beginTask : state.fresh ? a.newTask : a.changeTask;
  form.querySelector('.primary').textContent = begin || state.fresh ? a.make : a.go;
  $('task').placeholder = label;
  $('task').style.height = 'auto'; // the width may have changed
  $('task').style.height = $('task').scrollHeight + 'px';
  $('task').setAttribute('aria-label', label);
  const note = form.querySelector('.note');
  if (begin || compare && compare.content !== JSON.stringify(state.content)) compare = undefined; // somebody went on
  if (compare) {
    const which = (before, text) => {
      const node = button({ type: 'button', textContent: text }, () => run(async () => {
        if (compare?.before === before) return;
        const loaded = mode === 'full' && await compare.untouched; // waits for the editor
        if (mode === 'full' && await editorText() !== loaded) {
          await collect(false); // somebody went on in the H5P editor
          compare = undefined;
          showAssist();
          return;
        }
        state = await call('/api/ai/show', { before });
        Object.assign(compare, { before, content: JSON.stringify(state.content) });
        render();
        refreshPreview();
        if (mode === 'full') compare.untouched = untouched();
      }));
      node.setAttribute('aria-pressed', compare.before === before);
      return node;
    };
    note.replaceChildren(el('span', { textContent: compare.note }), ...(compare.changed
      ? [el('span', { className: 'switcher', role: 'group' }, which(true, a.before), which(false, a.after))] : []));
    return;
  }
  const sent = materialInUse().length ? (begin ? a.sentTextMaterial : a.sentMaterial) : begin ? a.sentText : a.sent;
  note.replaceChildren(el('span', { textContent: aiAccount.provider ? sent.replace('{provider}', () => aiAccount.name) : begin ? a.optionalNew : a.optional }),
    ...(aiAccount.provider && !begin && !state.fresh ? [button({ type: 'button', className: 'all', textContent: a.check }, () => { form.dataset.check = 'yes'; form.requestSubmit(); })] : []),
    ...(material.possible && !begin ? [materialButton({ className: 'all' })] : []),
    ...(material.possible && begin && !window.webFooter ? [chooseFolderButton()] : []),
    button({ type: 'button', className: 'all', textContent: aiAccount.provider ? a.account : a.connect }, () => run(showAI)));
}
