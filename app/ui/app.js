'use strict';

const texts = {
  en: {
    open: 'Open', save: 'Save', simple: 'Simple', full: 'H5P editor',
    unsaved: 'Not saved yet', saved: 'Saved',
    startTitle: 'Open an exercise and change it', start: 'Choose an .h5p file, for example one you exported from your learning platform.', startButton: 'Choose file',
    facts: ['A few fields first, the H5P editor one click away', 'What you do not change stays as it is', 'Your files stay on your computer'],
    question: 'Question', answers: 'Answers', answer: 'Answer', correct: 'Correct', add: 'Add an answer', remove: 'Remove answer',
    noCorrect: 'Tick at least one correct answer in the margin.',
    behaviour: 'While learning', enableRetry: 'Allow another try', enableSolutionsButton: 'Offer the solution', randomAnswers: 'Shuffle answers',
    all: 'All settings in the H5P editor', formatted: 'This text has formatting. You can change it in the H5P editor.',
    noSimpleTitle: 'This exercise opens in the H5P editor', noSimple: 'There is no simple editor for this type yet.', useFull: 'Open the H5P editor',
    stay: 'Please fill in the title first. The change was not taken over yet.',
    preview: 'Preview', again: 'Start again', wide: 'Computer width', phone: 'Phone width',
  },
  de: {
    open: 'Öffnen', save: 'Speichern', simple: 'Einfach', full: 'H5P-Editor',
    unsaved: 'Noch nicht gespeichert', saved: 'Gespeichert',
    startTitle: 'Öffne eine Übung und ändere sie', start: 'Wähle eine .h5p-Datei, zum Beispiel aus deiner Lernplattform exportiert.', startButton: 'Datei wählen',
    facts: ['Erst wenige Felder, der H5P-Editor ist einen Klick entfernt', 'Was du nicht änderst, bleibt, wie es ist', 'Deine Dateien bleiben auf deinem Computer'],
    question: 'Frage', answers: 'Antworten', answer: 'Antwort', correct: 'Richtig', add: 'Antwort hinzufügen', remove: 'Antwort entfernen',
    noCorrect: 'Hake am Rand mindestens eine richtige Antwort ab.',
    behaviour: 'Beim Lernen', enableRetry: 'Weiteren Versuch erlauben', enableSolutionsButton: 'Lösung anbieten', randomAnswers: 'Antworten mischen',
    all: 'Alle Einstellungen im H5P-Editor', formatted: 'Dieser Text ist formatiert. Du kannst ihn im H5P-Editor ändern.',
    noSimpleTitle: 'Diese Übung öffnest du im H5P-Editor', noSimple: 'Für diese Art gibt es noch keinen einfachen Editor.', useFull: 'H5P-Editor öffnen',
    stay: 'Bitte fülle zuerst den Titel aus. Die Änderung ist noch nicht übernommen.',
    preview: 'Vorschau', again: 'Von vorn beginnen', wide: 'Computerbreite', phone: 'Handybreite',
  },
};
const lang = navigator.language.startsWith('de') ? 'de' : 'en';
const t = texts[lang];
const $ = (id) => document.getElementById(id);

let state = { open: false };
let mode = 'simple';
let queue = Promise.resolve(); // changes reach the program in order
let previewTimer;

// Content is set as text only, never as HTML.
function el(tag, props = {}, ...children) {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children);
  return node;
}

function icon(name) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  const use = document.createElementNS(svg.namespaceURI, 'use');
  use.setAttribute('href', '#i-' + name);
  svg.append(use);
  svg.setAttribute('aria-hidden', 'true');
  return svg;
}

function button(props, onClick, ...children) {
  const node = el('button', props, ...children);
  node.addEventListener('click', onClick);
  return node;
}

function iconButton(node, name, label) {
  node.replaceChildren(icon(name));
  node.title = label;
  node.setAttribute('aria-label', label);
  return node;
}

function showError(message) {
  $('error').textContent = message || '';
  $('error').hidden = !message;
}

async function call(path, body) {
  const response = await fetch(path, body === undefined ? {} : {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-OpenCourseAuthor': '1' },
    body: JSON.stringify(body),
  });
  const result = await response.json();
  if (!response.ok) throw new Error(result.message);
  return result;
}

function run(task) {
  const next = queue.then(async () => {
    showError();
    await task();
  }).catch((error) => { showError(error.message); });
  queue = next;
  return next;
}

function showStatus(saved) {
  $('status').textContent = state.dirty ? t.unsaved : saved ? t.saved : '';
  $('save').disabled = !state.open || !(state.dirty || mode === 'full');
}

function refreshPreview() {
  clearTimeout(previewTimer);
  previewTimer = setTimeout(() => { $('player').src = '/play?lang=' + lang; }, 400);
}

const edit = (...edits) => run(async () => {
  state = await call('/api/edits', edits);
  showStatus();
  refreshPreview();
});

// Returns the plain text of simple HTML such as "<p>Text</p>", else null.
function plainText(html) {
  const body = new DOMParser().parseFromString(html || '', 'text/html').body;
  const nodes = [...body.childNodes].filter((n) => n.nodeType !== Node.TEXT_NODE || n.data.trim());
  if (nodes.length === 0) return '';
  if (nodes.length > 1) return null;
  const node = nodes[0];
  if (node.nodeType === Node.TEXT_NODE) return node.data.trim();
  const simple = /^(P|DIV)$/.test(node.tagName) && !node.attributes.length && !node.children.length;
  return simple ? node.textContent.trim() : null;
}

function toHTML(text, tag) {
  return el(tag, { textContent: text.replace(/\s*\n\s*/g, ' ') }).outerHTML + '\n';
}

function fitHeight(field) {
  field.style.height = 'auto';
  field.style.height = field.scrollHeight + 'px';
}
const fitAll = () => document.querySelectorAll('textarea').forEach(fitHeight);
addEventListener('resize', fitAll);

function textField(html, tag, path, name, onEnter) {
  const plain = plainText(html);
  if (plain === null) {
    const text = new DOMParser().parseFromString(html, 'text/html').body.textContent.trim();
    return el('div', { className: 'locked' }, text, el('small', { textContent: t.formatted }));
  }
  const field = el('textarea', { value: plain, rows: 1, placeholder: name });
  field.setAttribute('aria-label', name);
  field.addEventListener('input', () => fitHeight(field));
  field.addEventListener('change', () => edit({ path, value: toHTML(field.value, tag) }));
  field.addEventListener('keydown', (event) => {
    if (event.key !== 'Enter' || event.isComposing) return;
    event.preventDefault();
    field.blur(); // takes over the text
    onEnter();
  });
  return field;
}

function checkbox(checked, path, onChange = () => {}) {
  const box = el('input', { type: 'checkbox', checked });
  box.addEventListener('change', () => { edit({ path, value: box.checked }); onChange(); });
  return box;
}

function multipleChoice(content) {
  const answers = content.answers || [];
  const focusAnswer = (i) => {
    const field = document.querySelectorAll('.answer')[i]?.querySelector('textarea');
    field?.focus();
    field?.select();
  };
  // Earlier changes are applied by the time the queue is empty.
  const setAnswers = (change, focus) => queue.then(async () => {
    await edit({ path: ['answers'], value: change(state.content.answers || []) });
    render();
    focusAnswer(focus);
  });
  const add = () => setAnswers((all) => [...all, {
    correct: false, text: toHTML('', 'div'),
    tipsAndFeedback: { tip: '', chosenFeedback: '', notChosenFeedback: '' },
  }], answers.length);

  const warning = el('p', { className: 'warn', textContent: t.noCorrect });
  const check = () => { warning.hidden = !!document.querySelector('.tick input:checked'); };
  warning.hidden = answers.some((answer) => answer.correct);

  const rows = answers.map((answer, i) => {
    const name = `${t.answer} ${i + 1}`;
    const box = checkbox(!!answer.correct, ['answers', i, 'correct'], check);
    box.setAttribute('aria-label', `${name}: ${t.correct}`);
    const remove = button({ className: 'icon', disabled: answers.length < 2 },
      () => setAnswers((all) => all.filter((_, n) => n !== i), Math.max(0, i - 1)));
    return el('div', { className: 'line answer' },
      el('label', { className: 'tick' }, box),
      textField(answer.text, 'div', ['answers', i, 'text'], name, () => (i + 1 < answers.length ? focusAnswer(i + 1) : add())),
      iconButton(remove, 'remove', `${t.remove} ${i + 1}`));
  });
  const behaviour = content.behaviour || {};
  return el('div', { className: 'sheet' },
    el('div', { className: 'line question' }, el('span'), textField(content.question, 'p', ['question'], t.question, () => focusAnswer(0))),
    el('div', { className: 'line heads' }, el('span', { textContent: t.correct }), el('span', { textContent: t.answers })),
    ...rows,
    el('div', { className: 'line add' }, button({}, add, icon('add'), el('span', { textContent: t.add }))),
    el('div', { className: 'line' }, el('span'), warning),
    el('div', { className: 'line behaviour' }, el('span'), el('div', {},
      el('h2', { textContent: t.behaviour }),
      ...['enableRetry', 'enableSolutionsButton', 'randomAnswers'].map((key) =>
        el('label', { className: 'setting' }, t[key], checkbox(behaviour[key] ?? true, ['behaviour', key]))),
      button({ className: 'all', textContent: t.all }, () => setMode('full')))));
}

function message(title, text, label, onClick, facts = []) {
  return el('div', { className: 'sheet' }, el('div', { className: 'line' }, el('span'), el('div', { className: 'start' },
    el('h2', { textContent: title }), el('p', { textContent: text }),
    button({ className: 'primary', textContent: label }, onClick))),
  ...facts.map((fact) => el('div', { className: 'line fact' }, icon('tick'), el('span', { textContent: fact }))));
}

const simpleEditors = { 'H5P.MultiChoice': multipleChoice };

function render() {
  const work = $('work');
  $('modes').hidden = $('preview').hidden = $('save').hidden = $('open').hidden = !state.open;
  $('simple').setAttribute('aria-pressed', mode === 'simple');
  $('full').setAttribute('aria-pressed', mode === 'full');
  $('file').textContent = state.open ? state.file : 'OpenCourseAuthor';
  showStatus();
  if (!state.open) {
    work.replaceChildren(message(t.startTitle, t.start, t.startButton, openFile, t.facts));
  } else if (mode === 'full') {
    work.replaceChildren(el('iframe', { id: 'h5p', src: '/edit?lang=' + lang, title: t.full }));
  } else {
    const editor = simpleEditors[state.library.split(' ')[0]];
    work.replaceChildren(editor ? editor(state.content)
      : message(t.noSimpleTitle, t.noSimple, t.useFull, () => setMode('full')));
    fitAll();
  }
}

// Takes over the state of the H5P editor.
async function collect(done) {
  const content = await $('h5p').contentWindow.collect().catch((error) => {
    throw new Error(error.message === 'missing-title' ? t.stay : error.message);
  });
  state = await call('/api/content', { ...content, done });
  refreshPreview();
}

const setMode = (next) => run(async () => {
  if (next === mode) return;
  if (mode === 'full') await collect(true);
  mode = next;
  render();
});

function load(next) {
  state = next;
  mode = 'simple';
  render();
  if (state.open) refreshPreview();
}

$('simple').addEventListener('click', () => setMode('simple'));
$('full').addEventListener('click', () => setMode('full'));
// openFile and save are also called by the menu of the program.
const openFile = () => run(async () => {
  const before = JSON.stringify(state);
  const next = await call('/api/open', {});
  // Unchanged means cancelled: keep the editor that is open.
  if (next.open && (JSON.stringify(next) !== before)) load(next);
});
window.openFile = openFile;
$('open').addEventListener('click', openFile);
function save() {
  document.activeElement?.blur(); // takes over the field in use
  run(async () => {
    if (mode === 'full') await collect(false);
    state = await call('/api/save', {});
    showStatus(true);
  });
}
$('save').addEventListener('click', save);
addEventListener('keydown', (event) => {
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
    event.preventDefault();
    if (!$('save').disabled || document.activeElement?.tagName === 'TEXTAREA') save();
  }
});

function setWidth(phone) {
  $('preview').classList.toggle('phone', phone);
  $('wide').setAttribute('aria-pressed', !phone);
  $('phone').setAttribute('aria-pressed', phone);
}
$('wide').addEventListener('click', () => setWidth(false));
$('phone').addEventListener('click', () => setWidth(true));
$('again').addEventListener('click', refreshPreview);

document.documentElement.lang = lang;
// The Mac window has no title bar of its own, so the page leaves room for the buttons.
document.body.classList.toggle('titlebar', location.search === '?titlebar');
$('open').append(icon('open'), t.open);
$('save').textContent = t.save;
$('simple').textContent = t.simple;
$('full').textContent = t.full;
$('previewtitle').textContent = $('player').title = t.preview;
iconButton($('again'), 'again', t.again);
iconButton($('wide'), 'wide', t.wide);
iconButton($('phone'), 'phone', t.phone);
run(async () => load(await call('/api/state')));
