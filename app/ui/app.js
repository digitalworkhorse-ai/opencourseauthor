'use strict';

// Set by start, before anything is shown.
let lang; // language of the program
let texts; // all texts, see lang/en.json
let t; // the texts of this page
let setup; // languages to choose from
const $ = (id) => document.getElementById(id);

let state = { open: false };
let choosing = false; // over the open exercise: the start page ('home') or the list of content types ('types')
let cameHome = false; // the list was opened from the start page
let mode = 'simple';
let queue = Promise.resolve(); // changes reach the program in order
let previewTimer;
let previewReady = false; // what the preview says is about the open content
let typing = false; // what the program was last told, see showStatus
let told = Promise.resolve(); // it hears this in order, also while a dialog holds up the queue

// Content is set as text only, never as HTML.
function el(tag, props = {}, ...children) {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children);
  if ('value' in props && 'defaultValue' in node) node.defaultValue = node.value; // see unsent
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
  if (message) note({ error: 'shown: ' + message });
  $('error').textContent = message || '';
  $('error').hidden = !message;
  $('notice').hidden = true;
}

async function call(path, body) {
  const response = await fetch(path, body === undefined ? { headers: { 'X-OpenCourseAuthor': '1' } } : {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-OpenCourseAuthor': '1' },
    body: JSON.stringify(body),
  });
  const result = await response.json();
  if (!response.ok) throw Object.assign(new Error(result.message), { reason: result.reason });
  return result;
}

function run(task) {
  const next = queue.then(async () => {
    showError();
    await told; // whether a field still holds text, see showStatus
    await task();
  }).catch((error) => { showError(error.message); });
  queue = next;
  return next;
}

// The buttons and messages in the exercise have their own language.
function showExerciseLanguage() {
  if (!state.open) return;
  const select = $('language');
  select.replaceChildren(...languageSelect(state.languages, state.language).childNodes);
  select.value = state.language;
  select.hidden = state.languages.length < 2;
}

// The field of the exercise that node belongs to, or null.
function exerciseField(node) {
  if (!state.open || choosing || mode !== 'simple') return null;
  const field = node?.closest?.('.formatted')?.querySelector('.rich') || node;
  // .insert and .source: where the next point of a video goes, and a link that
  // has its own button.
  return field?.matches?.('#work .sheet :is(textarea, .rich, input:not([type=checkbox], [type=radio], [type=search]))')
    && !field.closest('.insert, .source') ? field : null;
}

// A field sends its text when somebody leaves it. Is there text that has not
// been sent? defaultValue is what a plain field has sent, see richtext.js for
// the others.
function unsent() {
  const field = exerciseField(document.activeElement);
  return !!field && (field.unsent ? field.unsent() : field.value !== field.defaultValue);
}

function showStatus(saved) {
  const now = unsent();
  $('changes').hidden = !state.open || choosing || mode !== 'simple';
  $('undo').disabled = !state.canUndo && !now;
  $('redo').disabled = !state.canRedo || now;
  const unsaved = state.dirty || now;
  $('status').textContent = unsaved ? t.unsaved : saved ? t.saved : '';
  $('save').disabled = !state.open || !(unsaved || mode === 'full');
  // The program asks before it closes, so it has to know too.
  if (now === typing) return;
  typing = now;
  told = told.then(() => call('/api/typing', { on: now })).catch(() => {});
}

addEventListener('input', ({ target }) => { if (exerciseField(target)) showStatus(); });
// Comes after the field's own listener, which has sent the text.
addEventListener('change', ({ target }) => {
  if (!exerciseField(target)) return;
  if (target.defaultValue !== undefined) target.defaultValue = target.value;
  queue = queue.then(() => showStatus()); // also if there was nothing to send
});

function refreshPreview() {
  clearTimeout(previewTimer);
  previewReady = false;
  previewTimer = setTimeout(() => {
    const open = here();
    const wait = inside === null ? unfinished(state.library, open) : unfinished(kindOf(), open);
    $('player').hidden = wait;
    $('waiting').hidden = !wait;
    if (!wait) $('player').src = `${state.frames}/play?${previewPlace()}`;
  }, 400);
}

// Paths start at the exercise. edit starts at the open point of a video.
const editWhole = (...edits) => run(async () => {
  state = await call('/api/edits', edits);
  showStatus();
  showAssist();
  refreshPreview();
  tourProgress();
});
const edit = (...edits) => {
  const base = pointPath();
  return editWhole(...edits.map(({ path, value }) => ({ path: [...base, ...path], value })));
};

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
  if (field.tagName !== 'TEXTAREA') return; // others grow by themselves
  field.style.height = 'auto';
  field.style.height = field.scrollHeight + 'px';
}
const fitAll = () => document.querySelectorAll('textarea').forEach(fitHeight);
addEventListener('resize', fitAll);

function textField(html, tag, path, name, onEnter) {
  const plain = plainText(html);
  if (plain === null) {
    const { body } = new DOMParser().parseFromString(html, 'text/html');
    body.querySelectorAll('p, div, li, h1, h2, h3, h4, tr').forEach((block) => block.append('\n'));
    const text = body.textContent.replace(/\s*\n\s*/g, '\n').trim();
    return el('div', { className: 'locked' }, text, el('small', { textContent: t.formatted }));
  }
  return plainField({ value: plain, name, save: (text) => edit({ path, value: toHTML(text, tag) }), enter: onEnter });
}

// lines: Enter starts a new line
function plainField({ value, name, save, enter, lines }) {
  const field = el('textarea', { value, rows: 1, placeholder: name });
  field.setAttribute('aria-label', name);
  field.addEventListener('input', () => fitHeight(field));
  field.addEventListener('change', () => save(field.value));
  field.addEventListener('keydown', (event) => {
    if (lines || event.key !== 'Enter' || event.isComposing) return;
    event.preventDefault();
    field.blur(); // takes over the text
    enter();
  });
  return field;
}

function checkbox(checked, path, onChange = () => {}) {
  const box = el('input', { type: 'checkbox', checked });
  box.addEventListener('change', () => { edit({ path, value: box.checked }); onChange(); });
  return box;
}

const animateRow = (i) => document.querySelectorAll('.answer')[i]?.classList.add('enter');

const newAnswer = (text, correct) => ({
  correct, text: toHTML(text, 'div'),
  tipsAndFeedback: { tip: '', chosenFeedback: '', notChosenFeedback: '' },
});

function multipleChoice(content) {
  const answers = content.answers || [];
  const focusAnswer = (i) => {
    const field = document.querySelectorAll('.answer')[i]?.querySelector('textarea');
    field?.focus();
    field?.select();
  };
  // Earlier changes are applied by the time the queue is empty.
  const setAnswers = (change, focus) => queue.then(async () => {
    await edit({ path: ['answers'], value: change(here().answers || []) });
    render();
    focusAnswer(focus);
  });
  const add = () => setAnswers((all) => [...all, newAnswer('', false)], answers.length).then(() => animateRow(answers.length));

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
      textField(answer.text, 'div', ['answers', i, 'text'], name, () => (i + 1 < answers.length ? focusAnswer(i + 1) : tour || add())),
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

function message(title, text, buttons) {
  return el('div', { className: 'sheet' }, el('div', { className: 'line' }, el('span'), el('div', { className: 'start' },
    el('h2', { textContent: title }), el('p', { textContent: text }),
    el('div', { className: 'buttons' }, ...buttons.map(([label, onClick], i) => button({ className: i ? '' : 'primary', textContent: label }, onClick))))));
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
    el('div', { className: 'links' }, button({ className: 'all', textContent: t.all }, () => setMode('full')), ...turnLink())));
}

const heading = (text) => el('div', { className: 'line heads' }, el('span'), el('span', { textContent: text }));
const sheetFields = '.sheet textarea, .sheet .rich'; // .rich: see richtext.js
const nextField = (from) => {
  const fields = [...document.querySelectorAll(sheetFields)];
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
    field.defaultValue = field.value; // sent right away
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
    await edit({ path: ['questions'], value: change(here().questions || []) });
    render();
    document.querySelectorAll('.answer')[focus]?.querySelector('textarea')?.focus();
  });
  const add = () => setAll((all) => [...all, ''], questions.length).then(() => animateRow(questions.length));
  const rows = questions.map((html, i) => {
    const name = `${t.sentence} ${i + 1}`;
    const value = plainLines(html);
    const remove = button({ className: 'icon', disabled: questions.length < 2 },
      () => setAll((all) => all.filter((_, n) => n !== i), Math.max(0, i - 1)));
    return el('div', { className: 'line answer' }, el('span', { className: 'number', textContent: i + 1 }),
      value === null ? lockedText(html) : wordField({
        value, name, action: t.makeGap,
        save: (text) => edit({ path: ['questions', i], value: toParagraphs(text) }).then(() => {
          warning.hidden = !missingWords(here().questions || []);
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

// H5P stores plain text like this.
const escapeText = (text) => text.replace(/[<>'"]/g, (c) => ({ '<': '&lt;', '>': '&gt;', "'": '&#039;', '"': '&quot;' })[c]);
const unescapeText = (text) => text.replace(/&(lt|gt|#0?39|quot);/g, (_, name) => ({ lt: '<', gt: '>', quot: '"' })[name] || "'");

// Drag the words and mark the words differ only in how the text is stored.
const wordTask = (action, note, html) => (content) => {
  const stored = content.textField || '';
  const value = html ? plainLines(stored) : unescapeText(stored);
  const warning = el('p', { className: 'warn', textContent: t.noWords, hidden: !missingWords([stored]) });
  return el('div', { className: 'sheet' },
    questionLine(content.taskDescription, ['taskDescription'], t.description), heading(t.wordText),
    el('div', { className: 'line answer' }, el('span'), value === null ? lockedText(stored) : wordField({
      value, name: t.wordText, action: t[action],
      save: (text) => {
        warning.hidden = !missingWords([text]);
        edit({ path: ['textField'], value: html ? toParagraphs(text) : escapeText(text) });
      },
    })),
    hint(t[note]), el('div', { className: 'line' }, el('span'), warning),
    settings(content, ['enableRetry', 'enableSolutionsButton']));
};

const simpleEditors = {
  'H5P.MultiChoice': multipleChoice, 'H5P.TrueFalse': trueFalse, 'H5P.Blanks': blanks,
  'H5P.DragText': wordTask('makeDrag', 'dragHint', false), 'H5P.MarkTheWords': wordTask('makeMark', 'markHint', true),
  'H5P.InteractiveVideo': interactiveVideo, 'H5P.Text': noteText,
  'H5P.CoursePresentation': presentation, 'H5P.QuestionSet': quiz, 'H5P.Column': learningPage, 'H5P.InteractiveBook': book,
  ...formEditors,
};

const languageNames = {};
function languageName(code) {
  if (!languageNames[code]) {
    let name = code;
    try { name = new Intl.DisplayNames([lang], { type: 'language' }).of(code); } catch { /* not a common code */ }
    languageNames[code] = name;
  }
  return languageNames[code];
}

function languageSelect(codes, value) {
  const names = codes.map((code) => [code, languageName(code)]).sort((a, b) => a[1].localeCompare(b[1], lang));
  return el('select', {}, ...names.map(([code, name]) => el('option', { value: code, textContent: name, selected: code === value })));
}

let shown; // the view that is on the screen

function render() {
  const work = $('work');
  if (state.open && slide !== null && !sectionsOf(state.content)[slide]) slide = inside = null;
  if (state.open && inside !== null && !pointsOf(state.content)[inside]) inside = null;
  $('modes').hidden = $('preview').hidden = $('saving').hidden = !state.open || choosing;
  const list = choosing === 'types';
  $('home').hidden = $('open').hidden = $('new').hidden = choosing === 'home' || (!state.open && !list);
  $('new').replaceChildren(icon(list ? 'back' : 'new'), el('span', { textContent: list ? t.cancel : t.create }));
  $('new').title = list ? t.cancel : t.create;
  $('simple').setAttribute('aria-pressed', mode === 'simple');
  $('full').setAttribute('aria-pressed', mode === 'full');
  $('design').setAttribute('aria-pressed', mode === 'design');
  $('file').textContent = list ? t.startNew : state.open && !choosing ? state.file : 'OpenCourseAuthor';
  showStatus();
  showExerciseLanguage();
  if (choosing) $('status').textContent = '';
  if (list) {
    work.replaceChildren(chooser());
    fitAll();
    work.querySelector('textarea').focus();
  } else if (choosing || !state.open) {
    work.replaceChildren(startPage());
  } else if (mode === 'full') {
    const frame = el('iframe', { id: 'h5p', title: t.full, allow: 'fullscreen' });
    frame.sandbox = $('player').sandbox.value;
    frame.src = state.frames + '/edit';
    work.replaceChildren(frame);
  } else if (mode === 'design') {
    work.replaceChildren(designPage());
  } else {
    const editor = simpleEditors[state.library.split(' ')[0]];
    work.replaceChildren(!editor ? message(t.noSimpleTitle, t.noSimple, [[t.useFull, () => setMode('full')]])
      : inside === null ? editor(state.content) : mainKind() === 'InteractiveVideo' ? pointEditor() : partEditor());
    fitAll();
  }
  // Only a change of the view moves. While typing everything stands still.
  const view = JSON.stringify([choosing, state.open, mode, slide, inside, state.file, state.library]);
  if (view !== shown) {
    work.scrollTop = 0;
    work.querySelector('.sheet')?.classList.add('enter');
  }
  shown = view;
  showAssist();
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
  if (inside !== null) {
    if (slide === null) at = pointsOf(state.content)[inside]?.duration?.from ?? at;
    inside = null;
    refreshPreview();
  }
  if (mode === 'full') await collect(true);
  if (next === 'design') await loadDesigns();
  mode = next;
  render();
});

function load(next) {
  resetVideo();
  state = next;
  choosing = false;
  mode = state.open && !simpleEditors[state.library.split(' ')[0]] ? 'full' : 'simple';
  render();
  if (state.open) refreshPreview();
}

$('player').addEventListener('load', () => { previewReady = true; });
$('simple').addEventListener('click', () => setMode('simple'));
$('full').addEventListener('click', () => setMode('full'));
// openFile and save are also called by the menu of the program. The menu does
// not take the cursor out of a field, so what replaces the view does that first.
const openFile = () => {
  leaveSettings();
  document.activeElement?.blur(); // takes over the text
  return run(async () => {
    const next = await call('/api/open', {});
    if (!next.cancelled) load(next); // else keep the editor that is open
  });
};
window.openFile = openFile;
let types = [];
let typeLanguages = [];
const newFile = () => {
  leaveSettings();
  document.activeElement?.blur(); // takes over the text
  return run(async () => {
    if (mode === 'full' && state.open && !choosing) await collect(false); // the frame goes away
    ({ types, languages: typeLanguages } = await call('/api/types'));
    await loadPreferences();
    if (choosing !== 'types') cameHome = choosing === 'home';
    choosing = 'types';
    render();
  });
};
window.newFile = newFile;
// Shows the start page. The exercise stays open behind it.
const goHome = () => {
  leaveSettings();
  document.activeElement?.blur(); // takes over the text
  return run(async () => {
    if (!state.open && !choosing) return;
    if (mode === 'full' && state.open && !choosing) await collect(false); // the frame goes away
    await loadRecent();
    choosing = state.open && 'home';
    render();
  });
};
window.goHome = goHome;
// What the settings say about new exercises, see preferences.go. Another
// window may change it, so it is read again before it counts.
let preferred = {};
const loadPreferences = async () => { preferred = await call('/api/preferences'); };
const exerciseLanguage = () => [preferred.language, lang, 'en'].find((code) => typeLanguages.includes(code));

// Without a language, it is the one that the user prefers.
const createFile = (library, title, language) => run(async () => {
  if (!language) await loadPreferences();
  await startFile(library, title, language || exerciseLanguage());
});
// Makes a new exercise and shows it. Returns false if somebody cancelled.
async function startFile(library, title, language) {
  const next = await call('/api/new', { library, title, language });
  if (next.cancelled) return false;
  if (library.startsWith('H5P.InteractiveVideo ')) { // the title is also on the first picture
    Object.assign(next, await call('/api/edits', startVideo(title)));
    Object.assign(next, await call('/api/fresh', {}));
  }
  const start = starts[library.split(' ')[0].replace('H5P.', '')];
  if (start) {
    state = next; // the parts are looked up in it
    resetVideo();
    Object.assign(next, await call('/api/edits', await start(title, language)));
    Object.assign(next, await call('/api/fresh', {}));
  }
  load(next);
  return true;
}
$('new').addEventListener('click', () => {
  if (choosing !== 'types') { newFile(); return; }
  choosing = cameHome && state.open && 'home';
  render();
});
$('open').addEventListener('click', openFile);
$('home').addEventListener('click', goHome);
function save() {
  if (!state.open || choosing) return;
  leaveSettings(); // the header there says whether it worked
  document.activeElement?.blur(); // takes over the field in use
  run(async () => {
    if (mode === 'full') await collect(false);
    state = await call('/api/save', {});
    $('file').textContent = state.file;
    showStatus(!state.dirty);
  });
}
// The text fields and the H5P frame have their own undo. After leaving
// them, the complete change is one step in the exercise.
function moveHistory(redo) {
  if (inSettings()) return;
  document.activeElement?.blur();
  run(async () => {
    if (!state.open || mode !== 'simple' || choosing || inSettings() || !(redo ? state.canRedo : state.canUndo)) return;
    state = await call('/api/history', { redo });
    compare = undefined;
    resetVideo();
    render();
    refreshPreview();
  });
}
$('undo').addEventListener('click', () => moveHistory(false));
$('redo').addEventListener('click', () => moveHistory(true));
addEventListener('keydown', (event) => {
  if (event.defaultPrevented || event.isComposing || event.altKey || !(event.metaKey || event.ctrlKey) ||
      !state.open || choosing || inSettings() || mode !== 'simple' || document.querySelector('dialog[open]') ||
      event.target.closest?.('input, textarea, select, [contenteditable]')) return;
  const key = event.key.toLowerCase();
  if (key !== 'z' && key !== 'y') return;
  event.preventDefault();
  moveHistory(key === 'y' || event.shiftKey);
});
$('save').addEventListener('click', save);
addEventListener('keydown', (event) => {
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
    event.preventDefault();
    if (event.repeat) return;
    if (!$('save').disabled || document.activeElement?.closest('textarea, .formatted')) save();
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

$('design').addEventListener('click', () => setMode('design'));

$('language').addEventListener('change', () => run(async () => {
  const language = $('language').value;
  if (mode === 'full') await collect(true);
  state = await call('/api/translate', { language });
  render();
  refreshPreview();
}));

// Also called by the menu of the program.
const setLanguage = (language) => {
  document.activeElement?.blur(); // takes over the text
  return run(async () => {
    if (mode === 'full' && state.open && !choosing) await collect(false); // the frame goes away
    await call('/api/language', { language });
    reloadPage();
  });
};
window.setLanguage = setLanguage;

// The protocol helps to find errors. It is off until somebody turns it on in
// the settings or the menu, and the program keeps it on this computer.
const note = (event) => {
  if (!setup?.protocol) return;
  call('/api/log', { view: [state.open ? state.library : 'start', choosing ? 'new' : mode, slide, inside].join(' '), ...event }).catch(() => {});
};
addEventListener('click', (event) => {
  const node = event.target.closest?.('button, a, select, input, label, summary');
  if (node) note({ click: (node.getAttribute('aria-label') || node.title || (node.type === 'password' ? '' : node.textContent) || node.id || node.type || '').trim().slice(0, 100) });
}, true);
addEventListener('error', (event) => note({ error: `${event.message} ${event.filename}:${event.lineno}` }));
addEventListener('unhandledrejection', (event) => note({ error: String(event.reason?.stack || event.reason) }));
const setProtocol = (on) => run(async () => {
  setup.protocol = (await call('/api/protocol', { on })).on;
  tell(setup.protocol ? t.protocolOn : t.protocolOff);
  showSettingsState();
});
window.setProtocol = setProtocol;

async function start() {
  setup = await call('/api/texts?system=' + encodeURIComponent(navigator.languages.join(',')));
  ({ language: lang, texts } = setup);
  t = texts.page;
  document.documentElement.lang = lang;
  // The Mac window has no title bar of its own, so the page leaves room for the buttons.
  document.body.classList.toggle('titlebar', location.search === '?titlebar');
  iconButton($('home'), 'home', t.home);
  $('open').append(icon('open'), el('span', { textContent: t.open }));
  $('open').title = t.open;
  $('save').textContent = t.save;
  $('simple').textContent = t.simple;
  $('full').textContent = t.full;
  $('previewtitle').textContent = $('player').title = t.preview;
  $('waiting').textContent = t.forms.previewWaits;
  $('language').title = t.exerciseLanguage;
  $('language').setAttribute('aria-label', t.exerciseLanguage);
  $('design').textContent = t.design.title;
  iconButton($('undo'), 'undo', t.undo);
  iconButton($('redo'), 'redo', t.redo);
  iconButton($('more'), 'more', t.saveMore);
  $('savemenu').append(...[[save, t.saveFile, t.saveFileAbout], [savePage, t.savePage, t.savePageAbout], [saveScorm, t.saveScorm, t.saveScormAbout], [saveScorm2004, t.saveScorm2004, t.saveScorm2004About]].map(([task, label, about]) => button({}, () => { $('savemenu').hidePopover(); task(); },
    el('strong', { textContent: label }), el('span', { textContent: about }))));
  iconButton($('again'), 'again', t.again);
  iconButton($('wide'), 'wide', t.wide);
  iconButton($('phone'), 'phone', t.phone);
  setupSettings();
  await Promise.all([loadMaterial(), loadRecent(), loadAbout(), loadPreferences()]);
  ({ types, languages: typeLanguages } = await call('/api/types'));
  setupAssist();
  load(await call('/api/state'));
  reopenSettings();
  if (!setup.toured && !state.open) startTour();
}
run(start);
