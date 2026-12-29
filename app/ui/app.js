'use strict';

const texts = {
  en: {
    open: 'Open…', save: 'Save', simple: 'Simple', full: 'H5P editor',
    unsaved: 'Not saved', saved: 'Saved', start: 'Open an .h5p file to begin.',
    question: 'Question', answers: 'Answers', correct: 'Correct', add: 'Add answer', remove: 'Remove',
    more: 'More', enableRetry: 'Allow another try', enableSolutionsButton: 'Offer the solution', randomAnswers: 'Shuffle answers',
    formatted: 'This text has formatting. Change it in the H5P editor.',
    noSimple: 'There is no simple editor for this content type yet.', useFull: 'Open the H5P editor',
    stay: 'Please fill in the title first. The change was not taken over yet.', newAnswer: 'New answer',
  },
  de: {
    open: 'Öffnen …', save: 'Speichern', simple: 'Einfach', full: 'H5P-Editor',
    unsaved: 'Nicht gespeichert', saved: 'Gespeichert', start: 'Öffne eine .h5p-Datei, um zu beginnen.',
    question: 'Frage', answers: 'Antworten', correct: 'Richtig', add: 'Antwort hinzufügen', remove: 'Entfernen',
    more: 'Mehr', enableRetry: 'Weiteren Versuch erlauben', enableSolutionsButton: 'Lösung anbieten', randomAnswers: 'Antworten mischen',
    formatted: 'Dieser Text ist formatiert. Ändere ihn im H5P-Editor.',
    noSimple: 'Für diesen Inhaltstyp gibt es noch keinen einfachen Editor.', useFull: 'H5P-Editor öffnen',
    stay: 'Bitte fülle zuerst den Titel aus. Die Änderung ist noch nicht übernommen.', newAnswer: 'Neue Antwort',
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

function textField(html, tag, path, name) {
  const plain = plainText(html);
  if (plain === null) return el('p', { className: 'note', textContent: t.formatted });
  const field = el('textarea', { value: plain, rows: 1 });
  field.setAttribute('aria-label', name);
  field.addEventListener('change', () => edit({ path, value: toHTML(field.value, tag) }));
  return field;
}

function checkbox(name, checked, path) {
  const box = el('input', { type: 'checkbox', checked });
  box.addEventListener('change', () => edit({ path, value: box.checked }));
  return el('label', { className: 'check' }, box, name);
}

function multipleChoice(content) {
  const answers = content.answers || [];
  const setAnswers = async (change) => {
    await edit({ path: ['answers'], value: change(state.content.answers || []) });
    render();
  };
  const rows = answers.map((answer, i) => {
    const name = `${t.answers} ${i + 1}`;
    const remove = el('button', { textContent: t.remove, disabled: answers.length < 2 });
    remove.setAttribute('aria-label', `${t.remove}: ${name}`);
    // The queue has applied earlier changes by the time this runs.
    remove.addEventListener('click', () => queue.then(() => setAnswers((all) => all.filter((_, n) => n !== i))));
    return el('div', { className: 'answer' },
      textField(answer.text, 'div', ['answers', i, 'text'], name),
      checkbox(t.correct, !!answer.correct, ['answers', i, 'correct']), remove);
  });
  const add = el('button', { textContent: t.add });
  add.addEventListener('click', () => queue.then(() => setAnswers((all) => [...all, {
    correct: false, text: toHTML(t.newAnswer, 'div'),
    tipsAndFeedback: { tip: '', chosenFeedback: '', notChosenFeedback: '' },
  }])));
  const behaviour = content.behaviour || {};
  return [
    el('label', { textContent: t.question }),
    textField(content.question, 'p', ['question'], t.question),
    el('fieldset', {}, el('legend', { textContent: t.answers }), ...rows, add),
    el('details', {}, el('summary', { textContent: t.more }),
      ...['enableRetry', 'enableSolutionsButton', 'randomAnswers'].map((key) =>
        checkbox(t[key], behaviour[key] ?? true, ['behaviour', key]))),
  ];
}

const simpleEditors = { 'H5P.MultiChoice': multipleChoice };

function render() {
  const work = $('work');
  $('open').textContent = t.open;
  $('save').textContent = t.save;
  $('simple').textContent = t.simple;
  $('full').textContent = t.full;
  $('modes').hidden = $('preview').hidden = !state.open;
  $('simple').setAttribute('aria-pressed', mode === 'simple');
  $('full').setAttribute('aria-pressed', mode === 'full');
  $('file').textContent = state.open ? state.file : 'OpenCourseAuthor';
  showStatus();
  if (!state.open) {
    work.replaceChildren(el('p', { textContent: t.start }));
  } else if (mode === 'full') {
    work.replaceChildren(el('iframe', { id: 'h5p', src: '/edit?lang=' + lang, title: t.full }));
  } else {
    const editor = simpleEditors[state.library.split(' ')[0]];
    if (editor) {
      work.replaceChildren(...editor(state.content));
    } else {
      const button = el('button', { textContent: t.useFull });
      button.addEventListener('click', () => setMode('full'));
      work.replaceChildren(el('p', { textContent: t.noSimple }), button);
    }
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

document.documentElement.lang = lang;
$('player').title = lang === 'de' ? 'Vorschau' : 'Preview';
run(async () => load(await call('/api/state')));
