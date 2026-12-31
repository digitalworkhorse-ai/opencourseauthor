'use strict';
// Simple editors for content that is a list: cards, statements, words, events.
// They are built from the same few pieces.

// Changes one value. Groups on the way that are still missing are added.
function putEdit(path, value) {
  let node = state.content;
  for (let k = 0; k < path.length - 1; k++) {
    if (node[path[k]] === undefined) {
      return { path: path.slice(0, k + 1), value: path.slice(k + 1).reduceRight((inner, step) => ({ [step]: inner }), value) };
    }
    node = node[path[k]];
  }
  return { path, value };
}
function put(path, value) {
  const whole = [...pointPath(), ...path];
  return run(async () => {
    state = await call('/api/edits', [putEdit(whole, value)]);
    showStatus();
    showAssist();
    refreshPreview();
  });
}

// Changes a list and shows it again. focus is the path of the field to go on in.
function changeList(path, change, focus) {
  const whole = [...pointPath(), ...path];
  return run(async () => {
    state = await call('/api/edits', [putEdit(whole, change([...(walk(state.content, whole) || [])]))]);
    render();
    refreshPreview();
    if (focus) document.querySelector(`[data-at="${focus.join('/')}"]`)?.focus();
  });
}

// The same inside a task, for any value. make gets the old one.
async function setNow(path, make, focus) {
  const whole = [...pointPath(), ...path];
  state = await call('/api/edits', [putEdit(whole, make(walk(state.content, whole)))]);
  render();
  refreshPreview();
  if (focus) document.querySelector(`[data-at="${focus.join('/')}"]`)?.focus();
}
// Says what to do with files that are dragged onto a part of the page, see
// drop.js.
const takers = new WeakMap();
const takes = (node, kind, use) => { takers.set(node, { ...takers.get(node), [kind]: use }); return node; };
// Shows a picture or plays a recording of the exercise. The browser edition has
// no address for them and brings its own way.
function media(tag, file, props = {}) {
  const node = el(tag, props);
  const outside = /^https?:/.test(file.path);
  const address = `${state.frames}/h5p/content/1/${file.path}`;
  if (!outside && window.webMedia) window.webMedia(node, address);
  else node.src = outside ? file.path : address;
  return node;
}

// Remembers where a field belongs. Enter goes to the next one.
const placed = (path, field) => { field.dataset.at = path.join('/'); return field; };
function formField(path, name, value, store, lines) {
  const field = plainField({ value, name, lines, save: (text) => put(path, store(text)), enter: () => {
    const next = field.closest('.last') && !fieldAfter(field)?.closest('.last');
    if (next) document.querySelector('.sheet .add button')?.click();
    else nextField(field);
  } });
  return placed(path, field);
}
const fieldAfter = (field) => {
  const fields = [...document.querySelectorAll(sheetFields)];
  return fields[fields.indexOf(field) + 1];
};

const rawField = (path, name, value) => formField(path, name, unescapeText(value || ''), (text) => escapeText(text.replace(/\s*\n\s*/g, ' ').trim()));

// HTML made of plain paragraphs. They keep their look, for example centred.
function paragraphField(path, name, html) {
  const nodes = [...new DOMParser().parseFromString(html || '', 'text/html').body.childNodes].filter((n) => n.nodeType !== Node.TEXT_NODE || n.data.trim());
  const paragraph = (n) => n.nodeType === Node.ELEMENT_NODE && /^(P|DIV)$/.test(n.tagName) && !n.children.length;
  if (!nodes.every((n) => paragraph(n) || (nodes.length === 1 && n.nodeType === Node.TEXT_NODE))) return lockedText(html);
  const first = nodes.find(paragraph) || el('p');
  return formField(path, name, nodes.map((n) => n.textContent.trim()).join('\n'), (text) => text.split('\n').filter((line, i) => i === 0 || line.trim()).map((line) => {
    const node = first.cloneNode();
    node.textContent = line.trim();
    return node.outerHTML + '\n';
  }).join(''));
}

// Longer text with headings, bold words and lists.
function longField(path, name, html) {
  const value = slideLines(html);
  if (value === null) return lockedText(html);
  const field = richField({ value, name, save: (text) => put(path, text.trim() ? slideHTML(text) : '') });
  placed(path, field.lastChild);
  return field;
}

const topLine = (field) => el('div', { className: 'line question' }, el('span'), field);
const plainLine = (field) => el('div', { className: 'line answer' }, el('span'), field);
const pair = (...fields) => el('div', { className: 'pair' }, ...fields);
// The headings stand over the two fields, so they leave the same room for tools.
const pairHeads = (left, right, icons) => el('div', { className: 'line heads' }, el('span'), pair(el('span', { textContent: left }), el('span', { textContent: right })),
  tools(...Array.from({ length: icons }, () => iconButton(button({ className: 'icon', disabled: true }), 'remove', ''))));
const addLine = (label, onClick) => el('div', { className: 'line add' }, button({}, onClick, icon('add'), el('span', { textContent: label })));

// Buttons at the end of an entry. order: entries can be moved.
function entryTools(path, i, { count, min = 1, order }) {
  const swap = () => changeList(path, (all) => all.with(i - 1, all[i]).with(i, all[i - 1]));
  return tools(
    ...(order ? [iconButton(button({ className: 'icon', disabled: i === 0 }, swap), 'up', `${t.slides.up}: ${i + 1}`)] : []),
    iconButton(button({ className: 'icon', disabled: count <= min }, () => changeList(path, (all) => all.filter((_, n) => n !== i))), 'remove', `${t.forms.remove}: ${i + 1}`));
}

// A list with one numbered line for each entry.
function entries({ path, items, body, make, first = [], label, min, order = true }) {
  const rows = items.map((item, i) => el('div', { className: 'line answer' + (i + 1 === items.length ? ' last' : '') },
    el('span', { className: 'number', textContent: i + 1 }), body(item, [...path, i], i), entryTools(path, i, { count: items.length, min, order })));
  const add = () => changeList(path, (all) => [...all, make()], [...path, items.length, ...first]);
  return [...rows, addLine(label, add)];
}

// Settings: [text, path, value if it is missing]. A number is a percentage.
function options(content, list) {
  const rows = list.map(([key, path, normal, turned]) => {
    const value = walk(content, path) ?? normal;
    if (typeof normal === 'number') {
      const field = el('input', { className: 'time', value, inputMode: 'numeric' });
      field.addEventListener('focus', () => field.select());
      field.addEventListener('change', () => {
        const number = Math.round(Number(field.value.replace('%', '').replace(',', '.')));
        field.value = Number.isFinite(number) ? Math.min(100, Math.max(0, number)) : value;
        put(path, Number(field.value));
      });
      return el('label', { className: 'setting' }, t.forms[key] || t[key], field);
    }
    const box = el('input', { type: 'checkbox', checked: turned ? !value : value });
    box.addEventListener('change', () => put(path, turned ? !box.checked : box.checked));
    return el('label', { className: 'setting' }, t.forms[key] || t[key], box);
  });
  return el('div', { className: 'line behaviour' }, el('span'), el('div', {},
    ...(rows.length ? [el('h2', { textContent: t.behaviour }), ...rows] : []),
    el('div', { className: 'links' }, button({ className: 'all', textContent: t.all }, () => setMode('full')), ...turnLink())));
}
const behaviour = (key, normal = true, name = key) => [name, ['behaviour', key], normal];

/* Pictures */

// Lets somebody search free pictures or pick files. Returns a list, which is
// empty if they cancel. many: more than one, in the order of the clicks.
const pickPictures = (many = true) => new Promise((resolve) => {
  const p = t.pictures;
  let result = [];
  const chosen = new Map(); // how to load what is marked
  const dialog = el('dialog', { className: 'pictures taking' });
  const problem = el('p', { className: 'warn', role: 'alert', hidden: true });
  const say = (text) => { problem.textContent = text; problem.hidden = !text; };
  const done = (files) => {
    if (!files.length) return; // the file dialog was cancelled
    result = files.map((file) => ({ ...file, copyright: file.copyright || { license: 'U' } }));
    dialog.close();
  };
  dialog.addEventListener('files', (event) => done(event.detail)); // dragged into the window
  const words = el('input', { type: 'search', placeholder: p.words, spellcheck: false });
  words.setAttribute('aria-label', p.words);
  const go = el('button', { textContent: p.search, className: many ? '' : 'primary' });
  let mine = materialHas('picture'); // shows the material of the user
  const about = () => (mine ? t.material.mine : p.sent);
  const list = el('div', { className: 'found' });
  const note = el('p', { className: 'note', role: 'status', textContent: about() });
  const busy = async (label, task) => {
    say('');
    go.disabled = words.readOnly = list.inert = own.disabled = use.disabled = true;
    note.textContent = label;
    let after;
    try {
      after = await task();
    } catch (error) {
      say(error.message);
    }
    go.disabled = words.readOnly = list.inert = own.disabled = false;
    note.textContent = after || about();
    showChosen();
  };
  const own = button({ textContent: many ? p.ownMany : p.own }, () => busy('', async () => done((await call('/api/media', { kind: 'image', many })).files)));
  const use = button({ className: 'primary', hidden: !many }, () => busy(p.loading, async () => {
    const files = [];
    for (const load of chosen.values()) files.push(await load());
    done(files);
  }));
  const showChosen = () => {
    use.disabled = !chosen.size;
    use.textContent = chosen.size ? p.useMany.replace('{count}', chosen.size) : p.use;
    const order = [...chosen.keys()];
    for (const node of list.children) {
      const place = order.indexOf(node.dataset.key);
      if (many) node.setAttribute('aria-pressed', place >= 0);
      if (place < 0) delete node.dataset.place; else node.dataset.place = place + 1;
    }
  };
  const take = (load, key) => {
    if (!many) { busy(p.loading, async () => done([await load()])); return; }
    if (!chosen.delete(key)) chosen.set(key, load);
    showChosen();
  };
  // Says in the language of the program why Wikimedia did not help.
  const why = (error) => { throw new Error(p[error.reason] || error.message); };
  const lookMine = () => busy('', async () => {
    const { count, more } = await listMaterial(list, 'picture', words.value, take);
    if (!count) say(t.material.none);
    return more ? t.material.more : '';
  });
  const places = [[true, t.material.title], [false, 'Wikimedia Commons']].map(([own, textContent]) => button({ type: 'button', textContent }, () => {
    if (mine === own) return;
    mine = own;
    say('');
    list.replaceChildren();
    showPlace();
    if (mine) lookMine(); else if (words.value.trim()) form.requestSubmit();
    words.focus();
  }));
  const showPlace = () => {
    places.forEach((place, i) => place.setAttribute('aria-pressed', mine === !i));
    note.textContent = about();
  };
  const form = el('form', { className: 'buttons' }, words, go);
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    if (mine) { lookMine(); return; }
    if (!words.value.trim()) { words.focus(); return; }
    busy(p.searching, async () => {
      const { pictures } = await call('/api/pictures/search', { words: words.value }).catch(why);
      list.replaceChildren(...pictures.map((one) => tile({ className: 'one', title: one.title }, 'commons' + one.id,
        () => call('/api/pictures/use', { id: one.id }).catch(why), take,
        el('img', { src: one.preview, alt: one.title }), el('span', { textContent: [one.author, one.license].filter(Boolean).join(', ') }))));
      if (!pictures.length) say(p.none);
    });
  });
  dialog.append(el('h2', { textContent: many ? p.titleMany : p.title }), ...(mine ? [el('div', { className: 'switcher', role: 'group' }, ...places)] : []), form, problem, list, note,
    el('div', { className: 'buttons end' }, use, own, button({ textContent: t.cancel }, () => dialog.close())));
  dialog.addEventListener('close', () => { dialog.remove(); resolve(result); });
  document.body.append(dialog);
  dialog.showModal();
  showPlace();
  showChosen();
  if (mine) lookMine();
  words.focus();
});
const pickPicture = async () => (await pickPictures(false))[0] || null;
const pictureParams = (file) => ({ file, alt: '', decorative: true });

// A picture that an entry may have, with its description.
function pictureLine(item, path) {
  const use = (file) => setNow([...path, 'image'], () => file);
  const pick = () => run(async () => {
    const file = await pickPicture();
    if (file) await use(file);
  });
  if (!item.image?.path) return takes(el('div', { className: 'links picture' }, button({ className: 'all', textContent: t.forms.addPicture }, pick)), 'image', ([file]) => use(file));
  const remove = () => {
    const whole = [...pointPath(), ...path];
    run(async () => {
      const { image, imageAltText, ...rest } = walk(state.content, whole);
      state = await call('/api/edits', [{ path: whole, value: rest }]);
      render();
      refreshPreview();
    });
  };
  return takes(el('div', { className: 'picture' }, media('img', item.image, { alt: '' }),
    rawField([...path, 'imageAltText'], t.slides.alt, item.imageAltText),
    el('div', { className: 'links' }, button({ className: 'all', textContent: t.slides.replace }, pick), button({ className: 'all', textContent: t.forms.removePicture }, remove))), 'image', ([file]) => use(file));
}

/* Cards */

function dialogCards(content) {
  const f = t.forms;
  const side = '<p style="text-align:center;"></p>';
  return el('div', { className: 'sheet' },
    topLine(paragraphField(['title'], f.title, content.title)),
    plainLine(paragraphField(['description'], t.description, content.description)),
    pairHeads(f.front, f.back, 2),
    ...entries({ path: ['dialogs'], items: content.dialogs || [], first: ['text'], label: f.addCard, make: () => ({ text: side, answer: side, tips: {} }),
      body: (card, path) => el('div', {}, pair(paragraphField([...path, 'text'], f.front, card.text), paragraphField([...path, 'answer'], f.back, card.answer)), pictureLine(card, path)) }),
    options(content, [behaviour('randomCards', false), behaviour('enableRetry')]));
}

function flashCards(content) {
  const f = t.forms;
  return el('div', { className: 'sheet' },
    topLine(rawField(['description'], t.description, content.description)),
    pairHeads(t.question, t.answer, 2),
    ...entries({ path: ['cards'], items: content.cards || [], first: ['text'], label: f.addCard, make: () => ({ text: '', answer: '' }),
      body: (card, path) => el('div', {}, pair(rawField([...path, 'text'], t.question, card.text), rawField([...path, 'answer'], t.answer, card.answer)), pictureLine(card, path)) }),
    options(content, [['randomCards', ['randomCards'], false], ['caseSensitive', ['caseSensitive'], false]]));
}

/* Questions */

// Answers of which the first is the correct one. Learners see them mixed.
function mixedAnswers(path, answers, { right, wrong, max = 99, add }) {
  const rows = answers.map((html, i) => el('div', { className: 'line answer' },
    i ? el('span') : el('span', { className: 'right', title: t.correct }, icon('tick')),
    paragraphField([...path, i], i ? wrong : right, html),
    i ? iconButton(button({ className: 'icon', disabled: answers.length < 3 }, () => changeList(path, (all) => all.filter((_, n) => n !== i))), 'remove', `${t.forms.remove}: ${wrong}`) : ''));
  return [...rows, ...(answers.length < max ? [el('div', { className: 'line more' }, el('span'),
    button({ className: 'all', textContent: add }, () => changeList(path, (all) => [...all, ''], [...path, answers.length])))] : [])];
}

function singleChoices(content) {
  const f = t.forms;
  const items = content.choices || [];
  return el('div', { className: 'sheet blocks' },
    ...items.flatMap((item, i) => [
      el('div', { className: 'line answer head' }, el('span', { className: 'number', textContent: i + 1 }),
        paragraphField(['choices', i, 'question'], t.question, item.question), entryTools(['choices'], i, { count: items.length, order: true })),
      ...mixedAnswers(['choices', i, 'answers'], item.answers || [], { right: f.right, wrong: f.wrong, max: 4, add: f.addWrong })]),
    addLine(f.addQuestion, () => changeList(['choices'], (all) => [...all, { question: '', answers: ['', ''] }], ['choices', items.length, 'question'])),
    hint(f.mixed), options(content, [behaviour('enableRetry'), behaviour('enableSolutionsButton'), behaviour('soundEffectsEnabled')]));
}

function summary(content) {
  const f = t.forms;
  const items = content.summaries || [];
  return el('div', { className: 'sheet blocks' },
    topLine(paragraphField(['intro'], t.description, content.intro)),
    ...items.flatMap((item, i) => [
      el('div', { className: 'line heads step' }, el('span'), el('span', { textContent: f.step.replace('{number}', i + 1) }), entryTools(['summaries'], i, { count: items.length, order: true })),
      ...mixedAnswers(['summaries', i, 'summary'], item.summary || [], { right: f.rightStatement, wrong: f.wrongStatement, add: f.addStatement })]),
    addLine(f.addStep, () => changeList(['summaries'], (all) => [...all, { summary: ['', ''], tip: '' }], ['summaries', items.length, 'summary', 0])),
    hint(f.mixed), options(content, []));
}

function essay(content) {
  const f = t.forms;
  const others = (path, value) => formField(path, f.also, (value || []).map(unescapeText).join(', '), (text) => text.split(',').map((word) => escapeText(word.trim())).filter(Boolean));
  return el('div', { className: 'sheet' },
    topLine(longField(['taskDescription'], t.description, content.taskDescription)),
    pairHeads(f.keywords, f.also, 1),
    ...entries({ path: ['keywords'], items: content.keywords || [], first: ['keyword'], label: f.addKeyword, order: false,
      make: () => ({ keyword: '', alternatives: [], options: { points: 1, occurrences: 1, caseSensitive: false, forgiveMistakes: true, feedbackIncludedWord: 'keyword', feedbackMissedWord: 'none' } }),
      body: (item, path) => pair(rawField([...path, 'keyword'], f.keyword, item.keyword), others([...path, 'alternatives'], item.alternatives)) }),
    hint(f.keywordHint), heading(f.sample), plainLine(longField(['solution', 'sample'], f.sample, content.solution?.sample)),
    options(content, [behaviour('enableRetry')]));
}

function sortParagraphs(content) {
  const f = t.forms;
  return el('div', { className: 'sheet' },
    topLine(longField(['taskDescription'], t.description, content.taskDescription)), heading(f.inOrder),
    ...entries({ path: ['paragraphs'], items: content.paragraphs || [], label: f.addParagraph, min: 3, make: () => '',
      body: (html, path) => paragraphField(path, f.paragraph, html) }),
    hint(f.orderHint), options(content, [behaviour('enableRetry'), behaviour('enableSolutionsButton')]));
}

/* Words */

function crossword(content) {
  const f = t.forms;
  return el('div', { className: 'sheet' },
    topLine(longField(['taskDescription'], t.description, content.taskDescription)), pairHeads(f.word, f.clue, 1),
    ...entries({ path: ['words'], items: content.words || [], first: ['answer'], label: f.addWord, min: 2, order: false,
      make: () => ({ clue: '', answer: '', fixWord: false, orientation: 'across' }),
      body: (item, path) => pair(rawField([...path, 'answer'], f.word, item.answer), rawField([...path, 'clue'], f.clue, item.clue)) }),
    options(content, [behaviour('enableRetry'), behaviour('enableSolutionsButton'), behaviour('enableInstantFeedback', false)]));
}

// Harder: words also run backwards and slanted.
const slanted = ['horizontalBack', 'verticalUp', 'diagonal', 'diagonalBack', 'diagonalUp', 'diagonalUpBack'];
function findTheWords(content) {
  const f = t.forms;
  const words = formField(['wordList'], f.words, unescapeText(content.wordList || '').split(',').map((word) => word.trim()).join('\n'),
    (text) => text.split(/[\n,;]+/).map((word) => escapeText(word.trim())).filter(Boolean).join(','), true);
  const sheet = options(content, [behaviour('showVocabulary'), behaviour('enableShowSolution', true, 'enableSolutionsButton'), behaviour('enableRetry')]);
  const ways = content.behaviour?.orientations || {};
  const box = el('input', { type: 'checkbox', checked: slanted.some((way) => ways[way] ?? true) });
  box.addEventListener('change', () => put(['behaviour', 'orientations'],
    { ...walk(state.content, [...pointPath(), 'behaviour', 'orientations']), horizontal: true, vertical: true, ...Object.fromEntries(slanted.map((way) => [way, box.checked])) }));
  sheet.querySelector('h2').after(el('label', { className: 'setting' }, f.slanted, box));
  return el('div', { className: 'sheet' }, topLine(rawField(['taskDescription'], t.description, content.taskDescription)), heading(f.words), plainLine(words), sheet);
}

/* Explaining */

const newText = async () => {
  const part = await call('/api/part', { library: partLibrary('AdvancedText') });
  part.params.text = '';
  return newPart(part, t.slides.text);
};
// H5P stops at a section without text.
const newPanel = async () => ({ title: '', content: await newText() });
function accordion(content) {
  const f = t.forms;
  const panels = content.panels || [];
  const make = () => run(async () => {
    const panel = await newPanel();
    changeList(['panels'], (all) => [...all, panel], ['panels', panels.length, 'title']);
  });
  return el('div', { className: 'sheet' }, heading(f.panels),
    ...panels.map((panel, i) => el('div', { className: 'line answer' + (i + 1 === panels.length ? ' last' : '') }, el('span', { className: 'number', textContent: i + 1 }),
      el('div', { className: 'titled' }, rawField(['panels', i, 'title'], f.heading, panel.title),
        ...(panel.content?.params ? [longField(['panels', i, 'content', 'params', 'text'], t.slides.text, panel.content.params.text)] : [])),
      entryTools(['panels'], i, { count: panels.length, order: true }))),
    addLine(f.addPanel, make), options(content, []));
}

// H5P stores dates as "1989,11,9". People write them as they are used to.
function showDate(stored) {
  const parts = /^\s*-?\d+(,\d+){0,2}\s*$/.test(stored || '') ? stored.split(',').map(Number) : null;
  if (!parts) return stored || '';
  if (lang === 'en') return parts.map((n, i) => (i ? String(n).padStart(2, '0') : n)).join('-');
  return parts.reverse().join(lang === 'de' ? '.' : '/');
}
function readDate(text) {
  const clean = text.trim();
  if (/^-?\d{1,6}$/.test(clean)) return clean;
  const iso = clean.match(/^(\d{1,4})-(\d{1,2})(?:-(\d{1,2}))?$/);
  const local = clean.match(/^(?:(\d{1,2})[./]\s*)?(\d{1,2})[./]\s*(\d{1,4})$/);
  const [year, month, day] = iso ? iso.slice(1) : local ? [local[3], local[2], local[1]] : [];
  if (!year || month < 1 || month > 12 || (day && (day < 1 || day > 31))) return null;
  return [year, month, ...(day ? [day] : [])].map(Number).join(',');
}

function timeline(content) {
  const f = t.forms;
  const line = content.timeline || {};
  const dateField = (path, value) => {
    const field = el('input', { className: 'date', value: showDate(value), placeholder: f.date });
    field.setAttribute('aria-label', f.date);
    field.addEventListener('change', () => {
      const date = readDate(field.value);
      if (date === null) { showError(f.badDate.replace('{example}', showDate('1989,11,9'))); return; }
      field.value = showDate(date);
      put(path, date);
    });
    field.addEventListener('keydown', (event) => { if (event.key === 'Enter') field.closest('.answer').querySelector('textarea')?.focus(); });
    return placed(path, field);
  };
  return el('div', { className: 'sheet' },
    topLine(rawField(['timeline', 'headline'], f.title, line.headline)), plainLine(longField(['timeline', 'text'], f.intro, line.text)), heading(f.events),
    ...entries({ path: ['timeline', 'date'], items: line.date || [], first: ['startDate'], label: f.addEvent, order: false,
      make: () => ({ startDate: '', headline: '', text: '', asset: {} }),
      body: (event, path) => el('div', { className: 'dated' }, dateField([...path, 'startDate'], event.startDate),
        el('div', { className: 'titled' }, rawField([...path, 'headline'], f.event, event.headline), longField([...path, 'text'], t.slides.text, event.text))) }),
    hint(f.dateHint.replace('{example}', showDate('1989,11,9'))), options(content, []));
}

const formEditors = {
  'H5P.Dialogcards': dialogCards, 'H5P.Flashcards': flashCards, 'H5P.SingleChoiceSet': singleChoices, 'H5P.Summary': summary,
  'H5P.Essay': essay, 'H5P.SortParagraphs': sortParagraphs, 'H5P.Crossword': crossword, 'H5P.FindTheWords': findTheWords,
  'H5P.Accordion': accordion, 'H5P.Timeline': timeline,
};
