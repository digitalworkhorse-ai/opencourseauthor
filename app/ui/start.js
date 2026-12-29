'use strict';
// The start page, the list of content types and the examples.

// Types with a simple editor, the easiest way to begin.
const easyTypes = ['MultiChoice', 'TrueFalse', 'Blanks', 'DragText', 'MarkTheWords', 'InteractiveVideo'];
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
};

const typeLibrary = (name) => types.find((full) => full.split(' ')[0] === 'H5P.' + name);
const typeButton = (name, onClick, label, about) => button({ className: pictures[name] ? 'type pictured' : 'type' }, onClick,
  ...(pictures[name] ? [drawing(80, 60, pictures[name]())] : []),
  el('div', {}, el('strong', { textContent: label }), el('span', { textContent: about })));
const typeGroup = (label, buttons) => el('div', { className: 'line group' }, el('span'), el('div', {},
  el('h2', { textContent: label }), el('div', { className: 'types' }, ...buttons)));

function startPage() {
  const page = message(t.startTitle, t.start, [[t.startNew, newFile], [t.startOpen, openFile], [t.tour.show, () => startTour()]]);
  page.append(typeGroup(t.examples.title, easyTypes.map((name) => typeButton(name, () => openExample(name), t.examples[name].title, texts.types[name][0]))),
    el('div', { className: 'line' }, el('span'), el('p', { className: 'note offline', textContent: t.offline })));
  // Quiet, because people need it once at most. It is also in the menu.
  const choice = el('select', { className: 'quiet', title: t.appLanguage }, el('option', { value: '', textContent: t.system }),
    ...setup.languages.map(({ code, name }) => el('option', { value: code, textContent: name, selected: code === (setup.chosen || lang) })));
  choice.addEventListener('change', () => setLanguage(choice.value));
  choice.setAttribute('aria-label', t.appLanguage);
  const web = window.webFooter?.(lang); // only in the browser
  if (web) page.querySelector('.offline').textContent += ' ' + web.note;
  page.append(el('div', { className: 'line foot' }, el('span'), el('div', web ? { className: 'weblinks' } : {}, choice, ...(web?.links || []))));
  page.classList.add('chooser', 'first');
  return page;
}

function chooser() {
  const language = languageSelect(typeLanguages, typeLanguages.includes(lang) ? lang : 'en');
  const title = plainField({ value: '', name: t.newTitle, save: () => {}, enter: () => document.querySelector('.type')?.focus() });
  const type = (name) => {
    const [label, about] = texts.types[name];
    return typeButton(name, () => createFile(typeLibrary(name), title.value.trim() || label, language.value), label, about);
  };
  const more = Object.entries(typeGroups).filter(([name]) => name !== 'simple').map(([name, names]) => typeGroup(texts.groups[name], names.filter((n) => typeLibrary(n) && !easyTypes.includes(n)).map(type)));
  more.forEach((group) => { group.hidden = !allTypes; });
  const showAll = button({ textContent: t.allTypes.replace('{count}', Object.values(typeGroups).flat().filter(typeLibrary).length) }, () => {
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

// Examples have the form of drafts, see fromDraft in ai.js.
const openExample = (name) => run(async () => {
  ({ types, languages: typeLanguages } = await call('/api/types'));
  const example = t.examples[name];
  const before = JSON.stringify(state);
  const next = await call('/api/new', { library: typeLibrary(name), title: example.title, language: lang });
  if (!next.open || JSON.stringify(next) === before) return; // cancelled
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
    edits = [...startVideo(example.title, points),
      { path: ['interactiveVideo', 'video', 'files'], value: [{ ...file, copyright: { license: 'U' } }] }];
  } else {
    edits = fromDraft['H5P.' + name](example);
  }
  state = await call('/api/edits', edits);
  await call('/api/fresh', {});
  load(state);
});
