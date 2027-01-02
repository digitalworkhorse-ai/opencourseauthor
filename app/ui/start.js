'use strict';
// The start page, the list of content types and the examples.

const exampleTypes = ['MultiChoice', 'TrueFalse', 'Blanks', 'DragText', 'MarkTheWords', 'InteractiveVideo', 'CoursePresentation'];
const firstTypes = ['MultiChoice', 'QuestionSet', 'Blanks', 'Column', 'InteractiveVideo', 'CoursePresentation']; // on the start page
// What people need most, the easiest way to begin.
const easyTypes = [...exampleTypes, 'QuestionSet', 'Column', 'Dialogcards'];
let allTypes = false; // the long list is open

function drawing(width, height, shapes) {
  const make = (tag, attributes) => {
    const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
    for (const [name, value] of Object.entries(attributes)) node.setAttribute(name, value);
    return node;
  };
  const svg = make('svg', { viewBox: `0 0 ${width} ${height}`, class: 'pic', 'aria-hidden': 'true' });
  svg.append(...shapes.map(([tag, attributes]) => make(tag, attributes)));
  return svg;
}
const stroke = (d, name = '') => ['path', { d, class: name, pathLength: 1 }];
const bar = (x, y, width, height, name = '') => ['rect', { x, y, width, height, rx: 2, class: name }];

// What learners do in an exercise. The pictures move when they appear and when
// the pointer is on them, see style.css.
const pictures = {
  MultiChoice: () => [bar(8, 7, 9, 9), bar(8, 25, 9, 9), bar(8, 43, 9, 9), stroke('M25 11.5h44'), stroke('M25 29.5h32'), stroke('M25 47.5h39'),
    stroke('M8.5 29l4 4 8-10', 'tick draw')],
  TrueFalse: () => [['circle', { cx: 24, cy: 30, r: 14 }], ['circle', { cx: 60, cy: 30, r: 14 }], stroke('M17.5 30.5l4.5 4.5 9-11', 'tick draw'), stroke('M55 25l10 10M65 25l-10 10')],
  Blanks: () => [stroke('M8 16h64'), stroke('M8 32h14'), stroke('M54 32h18'), stroke('M27 37h22'), bar(28, 26, 20, 8, 'solid type-in'), stroke('M8 48h44')],
  DragText: () => [stroke('M8 14h64'), stroke('M8 28h14'), stroke('M54 28h18'), bar(27, 22, 22, 12), bar(27, 22, 22, 12, 'solid drop'), stroke('M8 50h12'), stroke('M60 50h12')],
  MarkTheWords: () => [bar(26, 24, 28, 12, 'wash type-in'), stroke('M8 14h26'), stroke('M42 14h30'), stroke('M8 30h12'), stroke('M30 30h20'), stroke('M60 30h12'), stroke('M8 46h40')],
  InteractiveVideo: () => [bar(8, 6, 64, 46), stroke('M15 44h50'), ['circle', { cx: 46, cy: 44, r: 3, class: 'solid travel' }],
    stroke('M41 18.5c0-6.5 10-6.5 10 0 0 4-5 4-5 8.5M46 33v.4', 'tick pop')],
  QuestionSet: () => [stroke('M8 9h40', 'bold'), bar(8, 18, 64, 28), bar(14, 24, 8, 8), stroke('M28 28h34'), stroke('M28 38h22'), stroke('M15 28l2.5 2.5 5-6.5', 'tick draw'), stroke('M32 54h.1M40 54h.1M48 54h.1', 'tick')],
  Column: () => [stroke('M8 9h34', 'bold'), stroke('M8 19h64'), stroke('M8 26h52'), bar(8, 34, 28, 20, 'wash drop'), stroke('M44 39h28'), stroke('M44 48h20')],
  Dialogcards: () => [bar(20, 8, 48, 32), bar(12, 18, 48, 32, 'card'), stroke('M22 34h28', 'tick draw')],
  CoursePresentation: () => [bar(8, 6, 64, 40), stroke('M16 16h28', 'bold'), stroke('M16 26h20'), stroke('M16 34h20'), bar(44, 24, 20, 14, 'solid drop'), stroke('M30 54h.1M40 54h.1M50 54h.1', 'tick')],
};

let recent = []; // the last files, as the program names them
let allRecent = false;
const loadRecent = async () => { recent = (await call('/api/recent')).files; };
const openRecent = (id) => run(async () => {
  const before = JSON.stringify(state);
  const next = await call('/api/recent', { id });
  if (next.cancelled) return;
  if (JSON.stringify(next) !== before) load(next);
  else { choosing = false; render(); } // it was open already
});

// A draft is nowhere else, so ask first.
function removeDraft(file, name) {
  const dialog = el('dialog', {}, el('h2', { textContent: t.removeDraft }), el('p', { textContent: t.removeDraftText.replace('{file}', () => name) }),
    el('div', { className: 'buttons end' }, button({ className: 'primary', textContent: t.removeDraft }, () => {
      dialog.close();
      run(async () => {
        state = await call('/api/recent', { id: file.id, remove: true });
        await loadRecent();
        render();
      });
    }), button({ textContent: t.cancel, autofocus: true }, () => dialog.close())));
  dialog.addEventListener('close', () => dialog.remove());
  document.body.append(dialog);
  dialog.showModal();
}

const typeLibrary = (name) => types.find((full) => full.split(' ')[0] === 'H5P.' + name);
const allTypesText = () => t.allTypes.replace('{count}', Object.values(typeGroups).flat().filter(typeLibrary).length);
const typeButton = (name, onClick, label, about) => button({ className: pictures[name] ? 'type pictured' : 'type' }, onClick,
  ...(pictures[name] ? [drawing(80, 60, pictures[name]())] : []),
  el('div', {}, el('strong', { textContent: label }), el('span', { textContent: about })));
const typeGroup = (label, buttons) => el('div', { className: 'line group' }, el('span'), el('div', {},
  el('h2', { textContent: label }), el('div', { className: 'types' }, ...buttons)));

// The field for the AI is above. New exercises come second, then everything else.
function startPage() {
  const all = button({ className: 'all', textContent: allTypesText() }, () => { allTypes = true; newFile(); });
  const fresh = el('div', { className: 'line group new' }, icon('new'), el('div', {}, el('div', { className: 'top' }, el('h2', { textContent: t.startNew }), all),
    el('div', { className: 'types' }, ...firstTypes.filter(typeLibrary).map((name) => {
      const [label, about] = texts.types[name];
      return button({ className: 'type', title: about }, () => createFile(typeLibrary(name), label), drawing(80, 60, pictures[name]()), el('strong', { textContent: label }));
    }))));
  const page = el('div', { className: 'sheet chooser first' }, fresh);
  if (recent.length) {
    const forget = button({ className: 'all', textContent: t.forget }, () => run(async () => { recent = (await call('/api/recent', { forget: true })).files; render(); }));
    const twice = (file) => recent.some((other) => other !== file && other.name === file.name);
    const entry = (file) => {
      const name = file.name.replace(/[.]h5p$/i, '');
      const about = file.draft ? t.draft : twice(file) ? file.folder : '';
      const node = button({ title: file.name }, () => openRecent(file.id), el('strong', { textContent: name }), ...(about ? [el('span', { textContent: about })] : []));
      return file.draft ? el('div', {}, node, iconButton(button({ className: 'icon' }, () => removeDraft(file, name)), 'remove', `${t.removeDraft}: ${name}`)) : el('div', {}, node);
    };
    const shown = allRecent ? recent : recent.slice(0, 6);
    page.append(el('div', { className: 'line group recent' }, icon('recent'), el('div', {}, el('div', { className: 'top' }, el('h2', { textContent: t.recent }), ...(recent.some((file) => !file.draft) ? [forget] : [])),
      el('div', { className: 'files' }, ...shown.map(entry)),
      ...(shown.length < recent.length ? [button({ className: 'all', textContent: t.forms.moreKinds }, () => { allRecent = true; render(); })] : []))));
  }
  if (state.open && !state.fresh) {
    page.prepend(el('div', { className: 'line goon' }, icon('next'), el('div', { className: 'buttons' },
      button({ className: 'primary', textContent: t.goOn.replace('{file}', () => state.file) }, () => { choosing = false; render(); }))));
  }
  const way = (name, label, title, onClick) => button({ title }, onClick, icon(name), el('span', { textContent: label }));
  const examples = way('examples', t.exampleList, t.examples.title, () => {
    if (ways.nextSibling.matches('.group')) { ways.nextSibling.remove(); return; }
    const group = typeGroup(t.examples.title, exampleTypes.map((name) => typeButton(name, () => openExample(name), t.examples[name].title, texts.types[name][0])));
    group.classList.add('enter');
    ways.after(group);
    group.querySelector('.type').focus();
  });
  const ways = el('div', { className: 'line ways' }, el('span'), el('div', {}, way('open', t.startOpen, t.start, openFile),
    ...(material.possible ? [way('material', t.material.title, t.material.text, () => showMaterial())] : []), examples,
    way('tour', t.tour.show, '', () => startTour())));
  page.append(ways);
  // Quiet, because people need it once at most. It is also in the settings.
  const choice = programLanguage({ className: 'quiet' });
  const web = window.webFooter?.(lang, t.feedback); // only in the browser
  if (web) page.append(el('div', { className: 'line' }, el('span'), el('p', { className: 'note offline', textContent: t.offline + ' ' + web.note })));
  // In the browser a plain link, because there is no program that could open it.
  const feedback = web ? [] : [button({ className: 'all', textContent: t.feedback }, () => browse('feedback'))];
  page.append(el('div', { className: 'line foot' }, el('span'), el('div', { className: 'weblinks' }, el('label', {}, icon('world'), choice), ...feedback, ...(web?.links || []))));
  return page;
}

function programLanguage(props) {
  const choice = el('select', { title: t.appLanguage, ...props }, el('option', { value: '', textContent: t.system }),
    ...setup.languages.map(({ code, name }) => el('option', { value: code, textContent: name, selected: code === (setup.chosen || lang) })));
  choice.addEventListener('change', () => setLanguage(choice.value));
  choice.setAttribute('aria-label', t.appLanguage);
  return choice;
}

function chooser() {
  const language = languageSelect(typeLanguages, exerciseLanguage());
  language.id = 'newlanguage';
  const title = plainField({ value: '', name: t.newTitle, save: () => {}, enter: () => document.querySelector('.type')?.focus() });
  const type = (name) => {
    const [label, about] = texts.types[name];
    return typeButton(name, () => createFile(typeLibrary(name), title.value.trim() || label, language.value), label, about);
  };
  const more = Object.entries(typeGroups).filter(([name]) => name !== 'simple').map(([name, names]) => typeGroup(texts.groups[name], names.filter((n) => typeLibrary(n) && !easyTypes.includes(n)).map(type)));
  more.forEach((group) => { group.hidden = !allTypes; });
  const showAll = button({ textContent: allTypesText() }, () => {
    allTypes = true;
    showAll.closest('.line').hidden = true;
    more.forEach((group) => { group.hidden = false; group.classList.add('enter'); });
    more[0].querySelector('.type')?.focus({ preventScroll: true });
  });
  return el('div', { className: 'sheet chooser' },
    el('div', { className: 'line question' }, el('span'), title),
    typeGroup(texts.groups.simple, easyTypes.filter(typeLibrary).map(type)),
    el('div', { className: 'line showall', hidden: allTypes }, el('span'), el('div', {}, showAll)), ...more,
    el('div', { className: 'line' }, el('span'), el('label', { className: 'setting program' }, t.exerciseLanguage, language)));
}

// Every kind says how an example becomes the content that people would type.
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

const openExample = (name) => run(async () => {
  ({ types, languages: typeLanguages } = await call('/api/types'));
  const example = t.examples[name];
  const next = await call('/api/new', { library: typeLibrary(name), title: example.title, language: lang, example: true });
  if (next.cancelled) return;
  state = next;
  resetVideo();
  let edits;
  if (name === 'InteractiveVideo') {
    const file = await call('/api/video', { example: true });
    const points = [];
    for (const { kind, at: time, ...draft } of example.points) {
      const part = await call('/api/part', { library: partLibrary(kind) });
      for (const { path, value } of fromDraft['H5P.' + kind](draft)) part.params[path[0]] = value;
      points.push(newPoint(part, kindName(kind), time));
    }
    edits = [...startVideo(example.title, points, [endPage(24)]), // so long is the example
      { path: ['interactiveVideo', 'video', 'files'], value: [{ ...file, copyright: { license: 'U' } }] }];
  } else if (name === 'CoursePresentation') {
    const slides = [];
    for (const { heading: top, text, kind, ...draft } of example.slides) {
      if (!text && !kind) {
        slides.push(await titleSlide(top));
        continue;
      }
      const elements = [await textElement(headingHTML(top))];
      if (text) elements.push(await textElement(slideHTML(text)));
      if (kind) {
        const part = await call('/api/part', { library: partLibrary(kind) });
        for (const { path, value } of fromDraft['H5P.' + kind](draft)) part.params[path[0]] = value;
        elements.push(newElement(part, slideKindName(kind)));
      }
      slides.push(newSlide(arranged(elements)));
    }
    edits = newPresentation(slides);
  } else {
    edits = fromDraft['H5P.' + name](example);
  }
  state = await call('/api/edits', edits);
  await call('/api/fresh', {});
  load(state);
});
