'use strict';

const texts = {
  en: {
    create: 'New', open: 'Open', save: 'Save', simple: 'Simple', full: 'H5P editor',
    unsaved: 'Not saved yet', saved: 'Saved',
    startTitle: 'Make a new exercise or open one', start: 'You can also open .h5p files that you exported from your learning platform.', startNew: 'New exercise', startOpen: 'Open file',
    newTitle: 'Title of the new exercise', cancel: 'Cancel',
    description: 'Task', sentences: 'Sentences with gaps', sentence: 'Sentence', addSentence: 'Add a sentence', removeSentence: 'Remove sentence', wordText: 'Text',
    makeGap: 'Make a gap', makeDrag: 'Make it draggable', makeMark: 'Mark as correct',
    gapHint: 'Select a word, then “Make a gap”. The word gets a star on both sides.',
    dragHint: 'Select a word, then “Make it draggable”. The word gets a star on both sides.',
    markHint: 'Select a word that learners should find, then “Mark as correct”. It gets a star on both sides.',
    noWords: 'There is no word with stars yet.', caseSensitive: 'Upper and lower case must match',
    facts: ['A few fields first, the H5P editor one click away', 'What you do not change stays as it is', 'Your files stay on your computer'],
    question: 'Question', answers: 'Answers', answer: 'Answer', correct: 'Correct', add: 'Add an answer', remove: 'Remove answer',
    noCorrect: 'Tick at least one correct answer in the margin.',
    behaviour: 'While learning', enableRetry: 'Allow another try', enableSolutionsButton: 'Offer the solution', randomAnswers: 'Shuffle answers',
    all: 'All settings in the H5P editor', formatted: 'This text has formatting. You can change it in the H5P editor.',
    noSimpleTitle: 'This exercise opens in the H5P editor', noSimple: 'There is no simple editor for this type yet.', useFull: 'Open the H5P editor',
    stay: 'Please fill in the title first. The change was not taken over yet.',
    noAnswer: 'The H5P editor does not answer. Please try again.',
    preview: 'Preview', again: 'Start again', wide: 'Computer width', phone: 'Phone width',
  },
  de: {
    create: 'Neu', open: 'Öffnen', save: 'Speichern', simple: 'Einfach', full: 'H5P-Editor',
    unsaved: 'Noch nicht gespeichert', saved: 'Gespeichert',
    startTitle: 'Erstelle eine Übung oder öffne eine', start: 'Du kannst auch .h5p-Dateien öffnen, die du aus deiner Lernplattform exportiert hast.', startNew: 'Neue Übung', startOpen: 'Datei öffnen',
    newTitle: 'Titel der neuen Übung', cancel: 'Abbrechen',
    description: 'Aufgabe', sentences: 'Sätze mit Lücken', sentence: 'Satz', addSentence: 'Satz hinzufügen', removeSentence: 'Satz entfernen', wordText: 'Text',
    makeGap: 'Zur Lücke machen', makeDrag: 'Ziehbar machen', makeMark: 'Als richtig markieren',
    gapHint: 'Wähle ein Wort aus, dann „Zur Lücke machen“. Das Wort bekommt links und rechts einen Stern.',
    dragHint: 'Wähle ein Wort aus, dann „Ziehbar machen“. Das Wort bekommt links und rechts einen Stern.',
    markHint: 'Wähle ein Wort aus, das gefunden werden soll, dann „Als richtig markieren“. Es bekommt links und rechts einen Stern.',
    noWords: 'Es gibt noch kein Wort mit Sternen.', caseSensitive: 'Groß- und Kleinschreibung muss stimmen',
    facts: ['Erst wenige Felder, der H5P-Editor ist einen Klick entfernt', 'Was du nicht änderst, bleibt, wie es ist', 'Deine Dateien bleiben auf deinem Computer'],
    question: 'Frage', answers: 'Antworten', answer: 'Antwort', correct: 'Richtig', add: 'Antwort hinzufügen', remove: 'Antwort entfernen',
    noCorrect: 'Hake am Rand mindestens eine richtige Antwort ab.',
    behaviour: 'Beim Lernen', enableRetry: 'Weiteren Versuch erlauben', enableSolutionsButton: 'Lösung anbieten', randomAnswers: 'Antworten mischen',
    all: 'Alle Einstellungen im H5P-Editor', formatted: 'Dieser Text ist formatiert. Du kannst ihn im H5P-Editor ändern.',
    noSimpleTitle: 'Diese Übung öffnest du im H5P-Editor', noSimple: 'Für diese Art gibt es noch keinen einfachen Editor.', useFull: 'H5P-Editor öffnen',
    stay: 'Bitte fülle zuerst den Titel aus. Die Änderung ist noch nicht übernommen.',
    noAnswer: 'Der H5P-Editor antwortet nicht. Bitte versuche es noch einmal.',
    preview: 'Vorschau', again: 'Von vorn beginnen', wide: 'Computerbreite', phone: 'Handybreite',
  },
};
const lang = navigator.language.startsWith('de') ? 'de' : 'en';
const t = texts[lang];
const $ = (id) => document.getElementById(id);

let state = { open: false };
let choosing = false; // the list of content types is shown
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
  const response = await fetch(path, body === undefined ? { headers: { 'X-OpenCourseAuthor': '1' } } : {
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
  previewTimer = setTimeout(() => { $('player').src = state.frames + '/play?lang=' + lang; }, 400);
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
  return el('div', { className: 'sheet' },
    el('div', { className: 'line question' }, el('span'), textField(content.question, 'p', ['question'], t.question, () => focusAnswer(0))),
    el('div', { className: 'line heads' }, el('span', { textContent: t.correct }), el('span', { textContent: t.answers })),
    ...rows,
    el('div', { className: 'line add' }, button({}, add, icon('add'), el('span', { textContent: t.add }))),
    el('div', { className: 'line' }, el('span'), warning),
    settings(content, ['enableRetry', 'enableSolutionsButton', 'randomAnswers']));
}

function message(title, text, buttons, facts = []) {
  return el('div', { className: 'sheet' }, el('div', { className: 'line' }, el('span'), el('div', { className: 'start' },
    el('h2', { textContent: title }), el('p', { textContent: text }),
    el('div', { className: 'buttons' }, ...buttons.map(([label, onClick], i) => button({ className: i ? '' : 'primary', textContent: label }, onClick))))),
  ...facts.map((fact) => el('div', { className: 'line fact' }, icon('tick'), el('span', { textContent: fact }))));
}

function settings(content, keys) {
  const behaviour = content.behaviour;
  const change = (key, value) => edit(behaviour ? { path: ['behaviour', key], value } : { path: ['behaviour'], value: { [key]: value } });
  return el('div', { className: 'line behaviour' }, el('span'), el('div', {},
    el('h2', { textContent: t.behaviour }),
    ...keys.map((key) => {
      const box = el('input', { type: 'checkbox', checked: behaviour?.[key] ?? true });
      box.addEventListener('change', () => change(key, box.checked));
      return el('label', { className: 'setting' }, t[key], box);
    }),
    button({ className: 'all', textContent: t.all }, () => setMode('full'))));
}

const heading = (text) => el('div', { className: 'line heads' }, el('span'), el('span', { textContent: text }));
const nextField = (from) => {
  const fields = [...document.querySelectorAll('.sheet textarea')];
  fields[fields.indexOf(from) + 1]?.focus();
};
const questionLine = (html, path, name) => {
  const field = textField(html, 'p', path, name, () => nextField(field));
  return el('div', { className: 'line question' }, el('span'), field);
};

function trueFalse(content) {
  const option = (value, label) => {
    const box = el('input', { type: 'radio', name: 'correct', checked: String(content.correct ?? 'true') === value });
    box.addEventListener('change', () => edit({ path: ['correct'], value }));
    return el('label', { className: 'line answer choice' }, el('span', { className: 'tick' }, box), el('span', { textContent: label }));
  };
  return el('div', { className: 'sheet' },
    questionLine(content.question, ['question'], t.question),
    el('div', { className: 'line heads' }, el('span', { textContent: t.correct }), el('span', { textContent: t.answers })),
    option('true', content.l10n?.trueText || 'True'), option('false', content.l10n?.falseText || 'False'),
    settings(content, ['enableRetry', 'enableSolutionsButton']));
}

// Text with one paragraph per line, or null if it has other formatting.
function plainLines(html) {
  const body = new DOMParser().parseFromString(html || '', 'text/html').body;
  const nodes = [...body.childNodes].filter((n) => n.nodeType !== Node.TEXT_NODE || n.data.trim());
  if (nodes.length < 2) return plainText(html);
  const lines = nodes.map((n) => (n.nodeType === Node.ELEMENT_NODE ? plainText(n.outerHTML) : null));
  return lines.includes(null) ? null : lines.join('\n');
}

// A text in which selected words get stars, as H5P stores gaps.
function wordField({ value, name, action, save, enter }) {
  const field = el('textarea', { value, rows: 1, placeholder: name });
  field.setAttribute('aria-label', name);
  field.addEventListener('input', () => fitHeight(field));
  field.addEventListener('change', () => save(field.value));
  if (enter) {
    field.addEventListener('keydown', (event) => {
      if (event.key !== 'Enter' || event.isComposing) return;
      event.preventDefault();
      field.blur();
      enter();
    });
  }
  const mark = button({ className: 'mark', type: 'button', textContent: action }, () => {
    let [from, to] = [field.selectionStart, field.selectionEnd];
    if (from === to) { // the word at the cursor
      while (from > 0 && /[\p{L}\p{N}]/u.test(field.value[from - 1])) from--;
      while (to < field.value.length && /[\p{L}\p{N}]/u.test(field.value[to])) to++;
    }
    while (from < to && /\s/.test(field.value[from])) from++;
    while (to > from && /\s/.test(field.value[to - 1])) to--;
    const word = field.value.slice(from, to);
    if (!word || /[*\n]/.test(word) || field.value[from - 1] === '*') return;
    field.setRangeText('*' + word + '*', from, to, 'end');
    fitHeight(field);
    save(field.value);
  });
  mark.addEventListener('mousedown', (event) => event.preventDefault()); // keeps the selection
  return el('div', { className: 'words' }, field, mark);
}

const hasWords = (text) => /\*[^*\n]+\*/.test(text);
const missingWords = (texts) => texts.some((text) => plainLines(text) !== '') && !texts.some(hasWords);
const lockedText = (html) => textField(html, 'p', [], '', () => {});
const hint = (text) => el('div', { className: 'line hint' }, el('span'), el('p', { className: 'note', textContent: text }));

function blanks(content) {
  const questions = content.questions || [];
  const warning = el('p', { className: 'warn', textContent: t.noWords, hidden: !missingWords(questions) });
  const setAll = (change, focus) => queue.then(async () => {
    await edit({ path: ['questions'], value: change(state.content.questions || []) });
    render();
    document.querySelectorAll('.answer')[focus]?.querySelector('textarea')?.focus();
  });
  const add = () => setAll((all) => [...all, ''], questions.length);
  const rows = questions.map((html, i) => {
    const name = `${t.sentence} ${i + 1}`;
    const value = plainLines(html);
    const remove = button({ className: 'icon', disabled: questions.length < 2 },
      () => setAll((all) => all.filter((_, n) => n !== i), Math.max(0, i - 1)));
    return el('div', { className: 'line answer' }, el('span', { className: 'number', textContent: i + 1 }),
      value === null ? lockedText(html) : wordField({
        value, name, action: t.makeGap,
        save: (text) => edit({ path: ['questions', i], value: toParagraphs(text) }).then(() => {
          warning.hidden = !missingWords(state.content.questions || []);
        }),
        enter: () => (i + 1 < questions.length ? document.querySelectorAll('.answer')[i + 1].querySelector('textarea')?.focus() : add()),
      }),
      iconButton(remove, 'remove', `${t.removeSentence} ${i + 1}`));
  });
  return el('div', { className: 'sheet' },
    questionLine(content.text, ['text'], t.description), heading(t.sentences), ...rows,
    el('div', { className: 'line add' }, button({}, add, icon('add'), el('span', { textContent: t.addSentence }))),
    hint(t.gapHint), el('div', { className: 'line' }, el('span'), warning),
    settings(content, ['enableRetry', 'enableSolutionsButton', 'caseSensitive']));
}

const toParagraphs = (text) => text.split('\n').filter((line) => line.trim()).map((line) => toHTML(line, 'p')).join('');

// Drag the words and mark the words differ only in how the text is stored.
const wordTask = (action, note, html) => (content) => {
  const stored = content.textField || '';
  const value = html ? plainLines(stored) : stored;
  const warning = el('p', { className: 'warn', textContent: t.noWords, hidden: !missingWords([stored]) });
  return el('div', { className: 'sheet' },
    questionLine(content.taskDescription, ['taskDescription'], t.description), heading(t.wordText),
    el('div', { className: 'line answer' }, el('span'), value === null ? lockedText(stored) : wordField({
      value, name: t.wordText, action: t[action],
      save: (text) => {
        warning.hidden = !missingWords([text]);
        edit({ path: ['textField'], value: html ? toParagraphs(text) : text });
      },
    })),
    hint(t[note]), el('div', { className: 'line' }, el('span'), warning),
    settings(content, ['enableRetry', 'enableSolutionsButton']));
};

const simpleEditors = {
  'H5P.MultiChoice': multipleChoice, 'H5P.TrueFalse': trueFalse, 'H5P.Blanks': blanks,
  'H5P.DragText': wordTask('makeDrag', 'dragHint', false), 'H5P.MarkTheWords': wordTask('makeMark', 'markHint', true),
};

function chooser() {
  const title = el('textarea', { rows: 1, placeholder: t.newTitle });
  title.setAttribute('aria-label', t.newTitle);
  title.addEventListener('keydown', (event) => { if (event.key === 'Enter') { event.preventDefault(); nextType(); } });
  const nextType = () => document.querySelector('.type')?.focus();
  const known = (name) => types.find((full) => full.split(' ')[0] === 'H5P.' + name);
  const type = (name) => {
    const [label, about] = typeTexts[lang][name];
    return button({ className: 'type' }, () => createFile(known(name), title.value.trim() || label),
      el('strong', { textContent: label }), el('span', { textContent: about }));
  };
  const group = (label, names) => el('div', { className: 'line group' }, el('span'), el('div', {},
    el('h2', { textContent: label }), el('div', { className: 'types' }, ...names.filter(known).map(type))));
  return el('div', { className: 'sheet chooser' },
    el('div', { className: 'line question' }, el('span'), title),
    ...typeGroups.map(([en, de, names]) => group(lang === 'de' ? de : en, names)));
}

function render() {
  const work = $('work');
  $('modes').hidden = $('preview').hidden = $('save').hidden = !state.open || choosing;
  $('open').hidden = !state.open && !choosing;
  $('new').hidden = !state.open && !choosing;
  $('new').replaceChildren(icon(choosing ? 'back' : 'new'), choosing ? t.cancel : t.create);
  $('simple').setAttribute('aria-pressed', mode === 'simple');
  $('full').setAttribute('aria-pressed', mode === 'full');
  $('file').textContent = choosing ? t.startNew : state.open ? state.file : 'OpenCourseAuthor';
  showStatus();
  if (choosing) {
    $('status').textContent = '';
    work.replaceChildren(chooser());
    fitAll();
    work.querySelector('textarea').focus();
  } else if (!state.open) {
    work.replaceChildren(message(t.startTitle, t.start, [[t.startNew, newFile], [t.startOpen, openFile]], t.facts));
  } else if (mode === 'full') {
    const frame = el('iframe', { id: 'h5p', title: t.full, allow: 'fullscreen' });
    frame.sandbox = $('player').sandbox.value;
    frame.src = state.frames + '/edit?lang=' + lang;
    work.replaceChildren(frame);
  } else {
    const editor = simpleEditors[state.library.split(' ')[0]];
    work.replaceChildren(editor ? editor(state.content)
      : message(t.noSimpleTitle, t.noSimple, [[t.useFull, () => setMode('full')]]));
    fitAll();
  }
}

// Asks the frame with the H5P editor for its content.
const askEditor = () => new Promise((resolve, reject) => {
  const frame = $('h5p').contentWindow;
  const id = crypto.randomUUID();
  const timer = setTimeout(() => finish(reject, new Error(t.noAnswer)), 15000);
  const finish = (then, value) => {
    clearTimeout(timer);
    removeEventListener('message', receive);
    then(value);
  };
  const receive = (event) => {
    const { type, id: answered, content, error } = event.data || {};
    if (event.source !== frame || type !== 'collected' || answered !== id) return;
    if (error) finish(reject, new Error(error === 'missing-title' ? t.stay : error));
    else finish(resolve, content);
  };
  addEventListener('message', receive);
  frame.postMessage({ type: 'collect', id }, '*'); // it has no origin to name
});

// Takes over the state of the H5P editor.
async function collect(done) {
  const content = await askEditor();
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
  choosing = false;
  mode = state.open && !simpleEditors[state.library.split(' ')[0]] ? 'full' : 'simple';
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
let types = [];
const newFile = () => run(async () => {
  if (mode === 'full' && state.open && !choosing) await collect(false); // the frame goes away
  types = await call('/api/types');
  choosing = true;
  render();
});
window.newFile = newFile;
const createFile = (library, title) => run(async () => {
  const before = JSON.stringify(state);
  const next = await call('/api/new', { library, title, language: lang });
  if (next.open && JSON.stringify(next) !== before) load(next);
});
$('new').addEventListener('click', () => {
  if (!choosing) { newFile(); return; }
  choosing = false;
  render();
});
$('open').addEventListener('click', openFile);
function save() {
  if (!state.open || choosing) return;
  document.activeElement?.blur(); // takes over the field in use
  run(async () => {
    if (mode === 'full') await collect(false);
    state = await call('/api/save', {});
    $('file').textContent = state.file;
    showStatus(!state.dirty);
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
$('again').addEventListener('click', () => {
  if (mode === 'full') run(() => collect(false)); // shows what is in the H5P editor
  else refreshPreview();
});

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
