'use strict';
// Simple editors for content that is made of pictures, for places in a
// picture, and for recordings, sums and charts.

const innerPart = (kind) => (state.inner || []).find((name) => name.startsWith(`H5P.${kind} `));
const madePart = async (kind, name, params) => {
  const part = newPart(await call('/api/part', { library: innerPart(kind) }), name);
  Object.assign(part.params, params);
  return part;
};
const imagePart = (file) => madePart('Image', t.slides.picture, pictureParams(file));
const oneText = (html) => madePart('Text', t.slides.text, { text: html });

// Where a type keeps a picture. Some have the file itself, others a part that
// shows it.
const fileSlot = (key, alt) => ({
  file: (item) => item?.[key], text: (item) => item?.[alt],
  make: async (file) => ({ [key]: file }),
  textEdits: (path, value) => [putEdit([...path, alt], value)],
  without: ({ [key]: _, [alt]: __, ...rest }) => rest,
});
const partSlot = (key) => ({
  file: (item) => item?.[key]?.params?.file, text: (item) => item?.[key]?.params?.alt,
  make: async (file) => ({ [key]: await imagePart(file) }),
  textEdits: (path, value) => [{ path: [...path, key, 'params', 'alt'], value }, { path: [...path, key, 'params', 'decorative'], value: !value }],
  without: ({ [key]: _, ...rest }) => rest,
});
function altText(path, slot, item) {
  const field = plainField({
    value: unescapeText(slot.text(item) || ''), name: t.slides.alt, enter: () => nextField(field),
    save: (text) => editWhole(...slot.textEdits([...pointPath(), ...path], escapeText(text.replace(/\s*\n\s*/g, ' ').trim()))),
  });
  return field;
}

// One picture with its description. fields stand under the description.
function shot(path, item, slot, { label = t.forms.addPicture, optional, fields = [] } = {}) {
  const use = async ([file]) => {
    const [[key, made]] = Object.entries(await slot.make(file));
    await setNow([...path, key], () => made);
  };
  const pick = () => run(async () => {
    const file = await pickPicture();
    if (file) await use([file]);
  });
  const file = slot.file(item);
  if (!file?.path) {
    const add = button(optional ? { className: 'all', textContent: label } : {}, pick, ...(optional ? [] : [icon('picture'), label]));
    return takes(el('div', { className: optional ? 'links picture' : 'shot' }, add, ...(fields.length ? [el('div', {}, ...fields)] : [])), 'image', use);
  }
  const image = button({ className: 'thumb', title: t.slides.replace }, pick, media('img', file, { alt: '' }));
  image.setAttribute('aria-label', t.slides.replace);
  return takes(el('div', { className: 'shot' }, image, el('div', {}, altText(path, slot, item), ...fields,
    ...(optional ? [el('div', { className: 'links' }, button({ className: 'all', textContent: t.forms.removePicture }, () => run(() => setNow(path, slot.without))))] : []))), 'image', use);
}

// A list with a picture in each entry. Several are added at once.
function pictureList(sheet, { path, items, slot, make = (made) => made, body = () => [], min = 1 }) {
  const f = t.forms;
  const filled = (item) => !!slot.file(item)?.path || Object.entries(item || {}).some(([key, value]) => key !== 'image' && typeof value === 'string' && value);
  const add = async (files) => {
    const made = [];
    for (const file of files) made.push(make(await slot.make(file)));
    await setNow(path, (old) => [...(old || []).filter(filled), ...made]);
  };
  const pick = () => run(async () => {
    const files = await pickPictures();
    if (files.length) await add(files);
  });
  const shown = items.map((item, i) => ({ item, i })).filter(({ item }) => filled(item));
  takes(sheet, 'image', add);
  sheet.append(heading(t.material.pictures), ...shown.map(({ item, i }) => el('div', { className: 'line answer' },
    el('span', { className: 'number', textContent: i + 1 }), el('div', {}, ...[body(item, [...path, i])].flat()), entryTools(path, i, { count: shown.length, order: true }))));
  if (shown.length) sheet.append(addLine(f.addPictures, pick));
  else {
    sheet.append(el('div', { className: 'line choose' }, el('span'), el('div', {}, button({ className: 'primary', textContent: f.choosePictures }, pick),
      el('p', { className: 'note', textContent: f.chooseHint }))));
  }
  if (shown.length && shown.length < min) sheet.append(hint(f.atLeast.replace('{count}', min)));
  return sheet;
}
const picturePage = (...top) => el('div', { className: 'sheet pictured-list' }, ...top);

function choice(label, value, list, save) {
  const select = el('select', {}, ...list.map(([key, textContent]) => el('option', { value: key, textContent, selected: key === value })));
  select.addEventListener('change', () => save(select.value));
  return el('label', { className: 'setting' }, label, select);
}
function countField(label, value, min, max, save) {
  const field = el('input', { className: 'time', value, inputMode: 'numeric' });
  field.addEventListener('focus', () => field.select());
  field.addEventListener('change', () => {
    const number = Math.round(Number(field.value));
    field.value = Number.isFinite(number) && field.value.trim() ? Math.min(max, Math.max(min, number)) : value;
    save(Number(field.value));
  });
  return el('label', { className: 'setting' }, label, field);
}
const longColor = (color) => (/^#[0-9a-f]{3}$/i.test(color || '') ? '#' + [...color.slice(1)].map((c) => c + c).join('') : /^#[0-9a-f]{6}$/i.test(color || '') ? color : '#000000');
function colorField(name, value, save) {
  const field = el('input', { type: 'color', className: 'color', value: longColor(value) });
  field.setAttribute('aria-label', name);
  field.addEventListener('change', () => save(field.value));
  return field;
}
// Puts more settings on top of the ones that options made.
function withSettings(sheet, ...rows) {
  const box = sheet.lastElementChild.lastElementChild;
  if (!box.querySelector('h2')) box.prepend(el('h2', { textContent: t.behaviour }));
  box.querySelector('h2').after(...rows);
  return sheet;
}

/* Lists of pictures */

function memoryGame(content) {
  const first = fileSlot('image', 'imageAlt');
  const sheet = pictureList(picturePage(), { path: ['cards'], items: content.cards || [], slot: first, min: 2, body: (card, path) => [
    shot(path, card, first, { fields: [rawField([...path, 'description'], t.forms.found, card.description)] }),
    shot(path, card, fileSlot('match', 'matchAlt'), { label: t.forms.addSecond, optional: true })] });
  sheet.append(hint(t.forms.pairHint), options(content, [behaviour('allowRetry', true, 'enableRetry')]));
  return sheet;
}

function imagePairs(content) {
  const first = fileSlot('image', 'imageAlt');
  const sheet = pictureList(picturePage(topLine(rawField(['taskDescription'], t.description, content.taskDescription))), { path: ['cards'], items: content.cards || [], slot: first, min: 2,
    body: (card, path) => [shot(path, card, first), shot(path, card, fileSlot('match', 'matchAlt'), { label: t.forms.addSecond, optional: true })] });
  sheet.append(hint(t.forms.pairHint), options(content, [behaviour('allowRetry', true, 'enableRetry')]));
  return sheet;
}
const toggle = (label, checked, save) => {
  const box = el('input', { type: 'checkbox', checked });
  box.addEventListener('change', () => save(box.checked));
  return el('label', { className: 'setting' }, label, box);
};

function imageSequence(content) {
  const slot = fileSlot('image', 'imageDescription');
  const sheet = pictureList(picturePage(topLine(rawField(['taskDescription'], t.description, content.taskDescription))), { path: ['sequenceImages'], items: content.sequenceImages || [], slot, min: 3,
    body: (item, path) => shot(path, item, slot) });
  sheet.append(hint(t.forms.sequenceHint), options(content, [behaviour('enableRetry'), ['enableSolutionsButton', ['behaviour', 'enableSolution'], true]]));
  return sheet;
}

function imageSlider(content) {
  const inner = partSlot('image');
  const slot = { ...inner, file: (slide) => inner.file(slide?.params) };
  const sheet = pictureList(picturePage(), { path: ['imageSlides'], items: content.imageSlides || [],
    slot: { ...slot, make: async (file) => { const image = await imagePart(file); return madePart('ImageSlide', t.slides.picture, { image }); } },
    body: (slide, path) => shot([...path, 'params'], slide.params, inner) });
  sheet.append(options(content, []));
  return sheet;
}

function juxtaposition(content) {
  const f = t.forms;
  const side = (group, key, label, title) => [heading(title), el('div', { className: 'line answer' }, el('span'),
    shot([group], content[group] || {}, partSlot(key), { fields: [rawField([group, label], f.label, content[group]?.[label])] }))];
  return withSettings(el('div', { className: 'sheet pictured-list' }, topLine(longField(['taskDescription'], t.description, content.taskDescription)),
    ...side('imageBefore', 'imageBefore', 'labelBefore', f.before), ...side('imageAfter', 'imageAfter', 'labelAfter', f.after), options(content, [])),
  choice(f.slider, content.behavior?.sliderOrientation || 'horizontal', [['horizontal', f.sideways], ['vertical', f.upDown]], (value) => put(['behavior', 'sliderOrientation'], value)));
}

function agamotto(content) {
  const slot = partSlot('image');
  const sheet = pictureList(picturePage(topLine(rawField(['title'], t.forms.title, content.title))), { path: ['items'], items: content.items || [], slot, min: 2,
    body: (item, path) => shot(path, item, slot, { fields: [rawField([...path, 'labelText'], t.forms.label, item.labelText), longField([...path, 'description'], t.forms.about, item.description)] }) });
  sheet.append(options(content, [['showLabels', ['behaviour', 'labels'], false]]));
  return sheet;
}

function guessAnswer(content) {
  const f = t.forms;
  const slot = partSlot('media'); // H5P leaves out groups with one field
  const other = content.media?.library && !content.media.library.startsWith('H5P.Image ');
  return el('div', { className: 'sheet pictured-list' }, topLine(longField(['taskDescription'], t.description, content.taskDescription)), heading(t.slides.picture),
    el('div', { className: 'line answer' }, el('span'), other ? el('p', { className: 'locked', textContent: f.otherMedia }) : shot([], content, slot)),
    heading(f.solution), plainLine(rawField(['solutionText'], f.solution, content.solutionText)),
    plainLine(rawField(['solutionLabel'], f.solutionButton, content.solutionLabel)), options(content, []));
}

// Some types stop with an error as long as their pictures are missing. Then
// the preview waits, also when they are part of something else.
const ready = {
  MemoryGame: (c) => c.cards?.some((card) => card.image?.path), ImagePair: (c) => c.cards?.some((card) => card.image?.path),
  ImageSequencing: (c) => c.sequenceImages?.some((one) => one.image?.path), ImageSlider: (c) => c.imageSlides?.some((one) => one.params?.image?.params?.file?.path),
  ImageJuxtaposition: (c) => c.imageBefore?.imageBefore?.params?.file?.path && c.imageAfter?.imageAfter?.params?.file?.path,
  Agamotto: (c) => c.items?.filter((one) => one.image?.params?.file?.path).length > 1, GuessTheAnswer: (c) => c.media?.library,
  ImageHotspots: (c) => c.image?.path, ImageHotspotQuestion: (c) => c.imageHotspotQuestion?.backgroundImageSettings?.path,
  Collage: (c) => c.collage?.clips?.some((one) => one.image?.path), GameMap: (c) => c.gamemapSteps?.gamemap?.elements?.length && c.gamemapSteps.backgroundImageSettings?.backgroundImage?.path,
  DragQuestion: (c) => c.question?.task?.elements?.every((one) => one.type) && c.question.task.dropZones?.every((zone) => zone.correctElements),
};
function unfinished(library, params) {
  const check = ready[(library || '').split(' ')[0].replace('H5P.', '')];
  if (check && !check(params || {})) return true;
  const look = (node) => !!node && typeof node === 'object' && (typeof node.library === 'string' ? unfinished(node.library, node.params) : Object.values(node).some(look));
  return Object.values(params || {}).some(look);
}

/* Places in a picture */

const round = (number) => Math.round(number * 100) / 100;
const within = (value, max) => Math.min(max, Math.max(0, value));

// A picture with marks on it. A click adds one, dragging and the arrow keys
// move it. Places are in percent. Marks with a width have their corner there,
// others their middle.
function board({ file, marks, add, move, select }) {
  const image = media('img', file, { alt: '', draggable: false });
  if (file.width && file.height) image.style.aspectRatio = `${file.width} / ${file.height}`; // before it is loaded
  const area = el('div', { className: 'board' }, image);
  const place = (node, mark) => {
    node.style.left = mark.x + '%';
    node.style.top = mark.y + '%';
    if (mark.width) { node.style.width = mark.width + '%'; node.style.height = mark.height + '%'; }
  };
  const at = (event) => {
    const box = image.getBoundingClientRect();
    return [(event.clientX - box.left) / box.width * 100, (event.clientY - box.top) / box.height * 100];
  };
  image.addEventListener('click', (event) => { const [x, y] = at(event); add(round(x), round(y)); });
  marks.forEach((start, i) => {
    let mark = { ...start };
    const node = el('button', { className: 'spot' + (mark.width ? ' zone' : '') + (mark.round ? ' round' : ''), type: 'button' }, el('span', { textContent: mark.label ?? i + 1 }));
    node.setAttribute('aria-label', t.forms.spot.replace('{number}', i + 1));
    node.title = t.forms.moveSpot;
    if (mark.width) node.append(el('i'));
    place(node, mark);
    const shift = (dx, dy, resize) => {
      if (resize) {
        const width = Math.min(100 - start.x, Math.max(3, start.width + dx));
        const height = mark.round ? width * start.height / start.width : Math.min(100 - start.y, Math.max(3, start.height + dy));
        mark = { ...start, width: round(width), height: round(height) };
      } else {
        mark = { ...start, x: round(within(start.x + dx, 100 - (start.width || 0))), y: round(within(start.y + dy, 100 - (start.height || 0))) };
      }
      place(node, mark);
    };
    const keep = () => {
      if (JSON.stringify(mark) === JSON.stringify(start)) return false;
      start = mark;
      const { label, round: _, ...position } = mark;
      move(i, position);
      return true;
    };
    node.addEventListener('pointerdown', (event) => {
      if (event.button) return;
      event.preventDefault();
      const [x, y] = at(event);
      const resize = event.target.tagName === 'I';
      node.setPointerCapture(event.pointerId);
      const go = (next) => { const [nx, ny] = at(next); if (Math.hypot(nx - x, ny - y) > 0.6) shift(nx - x, ny - y, resize); };
      const stop = () => {
        node.removeEventListener('pointermove', go);
        node.focus();
        if (!keep()) select(i);
      };
      node.addEventListener('pointermove', go);
      node.addEventListener('pointerup', stop, { once: true });
      node.addEventListener('pointercancel', stop, { once: true });
    });
    node.addEventListener('keydown', (event) => {
      const step = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[event.key];
      if (event.key === 'Enter') { event.preventDefault(); select(i); }
      if (!step) return;
      event.preventDefault();
      shift(...step, event.shiftKey && !!mark.width);
      keep();
    });
    area.append(node);
  });
  return area;
}

// The picture first. Without one there is nothing to click on.
function boardLines(file, use, about, boardOf, addSpot) {
  const pick = () => run(async () => {
    const one = await pickPicture();
    if (one) await use(one);
  });
  const taking = (node) => takes(node, 'image', ([one]) => use(one));
  if (!file?.path) {
    return [taking(el('div', { className: 'line choose' }, el('span'), el('div', {}, button({ className: 'primary', textContent: t.forms.choosePicture }, pick),
      el('p', { className: 'note', textContent: about }))))];
  }
  return [hint(about), taking(el('div', { className: 'line boardline' }, el('span'), el('div', {}, boardOf(),
    el('div', { className: 'links' }, button({ className: 'all', textContent: t.forms.addSpot }, () => addSpot(50, 50)), button({ className: 'all', textContent: t.slides.replace }, pick)))))];
}
const focusAt = (path) => document.querySelector(`[data-at="${path.join('/')}"]`)?.focus();
const ratio = (file) => (file.width && file.height ? file.width / file.height : 1.5);

function imageHotspots(content) {
  const f = t.forms;
  const file = content.image;
  const spots = (content.hotspots || []).map((spot, i) => ({ spot, i })).filter(({ spot }) => Number.isFinite(spot.position?.x) && Number.isFinite(spot.position?.y));
  const add = (x, y) => run(async () => {
    const text = await oneText('');
    const count = spots.length;
    await setNow(['hotspots'], (old) => [...(old || []).filter((spot) => Number.isFinite(spot.position?.x)),
      { position: { x, y, legacyPositioning: false }, hotspotIconType: 'default', alwaysFullscreen: false, header: '', content: [text] }], ['hotspots', count, 'header']);
  });
  const rows = spots.map(({ spot, i }, n) => el('div', { className: 'line answer' + (n + 1 === spots.length ? ' last' : '') }, el('span', { className: 'number', textContent: n + 1 }),
    el('div', { className: 'titled' }, rawField(['hotspots', i, 'header'], f.heading, spot.header),
      ...(spot.content || []).map((part, k) => {
        const path = ['hotspots', i, 'content', k];
        if (part.library?.startsWith('H5P.Text ')) return longField([...path, 'params', 'text'], t.slides.text, part.params?.text);
        if (part.library?.startsWith('H5P.Image ') && part.params?.file) {
          const slot = { ...partSlot('part'), file: () => part.params.file, text: () => part.params.alt, make: async (one) => ({ params: { ...part.params, file: one } }),
            textEdits: (at, value) => [{ path: [...at, 'params', 'alt'], value }, { path: [...at, 'params', 'decorative'], value: !value }] };
          const remove = button({ className: 'all', textContent: f.removePicture }, () => changeList(['hotspots', i, 'content'], (all) => all.filter((_, m) => m !== k)));
          return shot(path, part, slot, { fields: [el('div', { className: 'links' }, remove)] });
        }
        return el('p', { className: 'locked', textContent: f.otherMedia });
      }),
      ...((spot.content || []).some((part) => part.library?.startsWith('H5P.Image ')) ? [] : [takes(el('div', { className: 'links picture' }, button({ className: 'all', textContent: f.addPicture }, () => run(async () => {
        const one = await pickPicture();
        if (one) await addTo(i, one);
      }))), 'image', ([one]) => addTo(i, one))])),
    entryTools(['hotspots'], i, { count: spots.length })));
  const addTo = async (i, one) => {
    const part = await imagePart(one);
    await setNow(['hotspots', i, 'content'], (old) => [...(old || []), part]);
  };
  const sheet = el('div', { className: 'sheet pictured-list' },
    ...boardLines(file, (one) => setNow(['image'], () => one), f.hotspotHint, () => board({ file, add, marks: spots.map(({ spot }) => spot.position),
      select: (n) => focusAt(['hotspots', spots[n].i, 'header']), move: (n, { x, y }) => put(['hotspots', spots[n].i, 'position'], { x, y, legacyPositioning: false }) }), add),
    ...(rows.length ? [heading(f.spots), ...rows] : []), options(content, []));
  return withSettings(sheet, toggle(f.numbered, content.globalIconType === 'numbers', (on) => put(['globalIconType'], on ? 'numbers' : 'icon')),
    el('label', { className: 'setting' }, f.spotColor, colorField(f.spotColor, content.globalColor || '#981d99', (value) => put(['globalColor'], value))));
}

function findSpot(content) {
  const f = t.forms;
  const base = ['imageHotspotQuestion', 'hotspotSettings'];
  const path = [...base, 'hotspot'];
  const file = content.imageHotspotQuestion?.backgroundImageSettings; // H5P leaves out groups with one field
  const settings = content.imageHotspotQuestion?.hotspotSettings || {};
  const spots = (settings.hotspot || []).map((spot, i) => ({ spot, i })).filter(({ spot }) => spot.computedSettings?.width);
  const add = (x, y) => run(async () => {
    const width = 14;
    const height = round(width * ratio(file));
    await setNow(path, (old) => [...(old || []).filter((spot) => spot.computedSettings?.width), {
      userSettings: { correct: !spots.length, feedbackText: '' },
      computedSettings: { x: round(within(x - width / 2, 100 - width)), y: round(within(y - height / 2, 100 - height)), width, height, figure: 'circle' },
    }], [...path, spots.length, 'userSettings', 'feedbackText']);
  });
  const rows = spots.map(({ spot, i }, n) => el('div', { className: 'line answer' + (n + 1 === spots.length ? ' last' : '') }, el('span', { className: 'number', textContent: n + 1 }),
    el('div', {}, rawField([...path, i, 'userSettings', 'feedbackText'], f.feedback, spot.userSettings?.feedbackText),
      toggle(f.rightSpot, !!spot.userSettings?.correct, (on) => put([...path, i, 'userSettings', 'correct'], on))),
    entryTools(path, i, { count: spots.length })));
  return el('div', { className: 'sheet pictured-list' }, topLine(rawField([...base, 'taskDescription'], t.description, settings.taskDescription)),
    ...boardLines(file, (one) => setNow(['imageHotspotQuestion', 'backgroundImageSettings'], () => one), f.findHint, () => board({ file, add,
      marks: spots.map(({ spot: { computedSettings: { x, y, width, height, figure } } }) => ({ x, y, width, height, round: figure === 'circle' })),
      select: (n) => focusAt([...path, spots[n].i, 'userSettings', 'feedbackText']),
      move: (n, place) => put([...path, spots[n].i, 'computedSettings'], { ...spots[n].spot.computedSettings, ...place }) }), add),
    ...(rows.length ? [heading(f.spots), ...rows, heading(f.missed), plainLine(rawField([...base, 'noneSelectedFeedback'], f.missedText, settings.noneSelectedFeedback))] : []),
    options(content, []));
}

/* Drag and drop */

// H5P lays things out on a page that is so wide, in em of 16 pixels.
const pageWidth = 620;
const em = 16;
const rowHeight = 2.4; // of a word
const wordWidth = (word) => Math.min(pageWidth / em - 2, Math.max(4, word.length * 0.62 + 3));
const isType = (element, kind) => element.type?.library?.startsWith(`H5P.${kind} `);

// Reads an exercise that this editor made: a picture with places, one word for
// each, and words that belong nowhere. Returns null for everything else.
function readPlaces(question) {
  const { settings = {}, task = {} } = question || {};
  const elements = task.elements || [];
  const zones = task.dropZones || [];
  if (!elements.some((one) => one.type)) return settings.background ? null : { file: null, places: [], more: [], task: '' };
  const [picture, ...rest] = elements;
  if (settings.background || !isType(picture, 'Image') || !picture.type.params?.file || picture.x || picture.dropZones?.length || Math.abs(picture.width * em - settings.size?.width) > 1) return null;
  const about = rest[0] && isType(rest[0], 'AdvancedText') && !rest[0].dropZones?.length && !rest[0].y ? rest.shift() : null;
  const first = elements.length - rest.length;
  if (!rest.every((one) => isType(one, 'AdvancedText') && one.dropZones?.length === zones.length && plainText(one.type.params?.text) !== null)) return null;
  const height = settings.size.height;
  const top = picture.y / 100 * height;
  const tall = picture.height * em;
  const used = new Set();
  const places = [];
  for (const zone of zones) {
    const number = Number(zone.correctElements?.[0]) - first;
    if (zone.correctElements?.length !== 1 || !rest[number] || used.has(number)) return null;
    used.add(number);
    places.push({ word: plainText(rest[number].type.params.text), type: rest[number].type, zone,
      x: zone.x, y: (zone.y / 100 * height - top) / tall * 100, width: zone.width * em / settings.size.width * 100, height: zone.height * em / tall * 100 });
  }
  return { file: picture.type.params.file, picture: picture.type, about: about?.type, task: about ? plainText(about.type.params?.text) ?? '' : '',
    places, more: rest.filter((_, i) => !used.has(i)).map((one) => ({ word: plainText(one.type.params.text), type: one.type })) };
}

// Lays the page out: the task, the picture, and below it the words in
// alphabetical order, so that their order does not tell where they belong.
function placesQuestion({ picture, about, task, places, more }) {
  const file = picture.params.file;
  const wide = pageWidth / em;
  const top = task ? Math.ceil(task.length / 66) * 1.4 + 1 : 0;
  const tall = wide / ratio(file);
  const words = [...places, ...more];
  const spots = new Map();
  let x = 0.5;
  let y = top + tall + 1;
  for (const one of [...words].sort((a, b) => a.word.localeCompare(b.word, lang))) {
    const width = wordWidth(one.word);
    if (x > 0.5 && x + width > wide - 0.5) { x = 0.5; y += rowHeight + 0.6; }
    spots.set(one, { x, y, width });
    x += width + 2; // room for the handle
  }
  const height = y + rowHeight + 0.6;
  const place = (left, above) => ({ x: round(left / wide * 100), y: round(above / height * 100) });
  const all = places.map((_, i) => String(i));
  const elements = [{ type: picture, x: 0, y: round(top / height * 100), width: wide, height: tall, dropZones: [], backgroundOpacity: 0, multiple: false }];
  if (task) elements.push({ type: { ...about, params: { ...about.params, text: toHTML(task, 'p') } }, x: 0, y: 0, width: wide - 1, height: top - 0.6, dropZones: [], backgroundOpacity: 0, multiple: false });
  const first = elements.length;
  for (const one of words) {
    const spot = spots.get(one);
    elements.push({ type: { ...one.type, params: { ...one.type.params, text: toHTML(one.word, 'p') } }, ...place(spot.x, spot.y), width: round(spot.width), height: rowHeight, dropZones: all, backgroundOpacity: 100, multiple: false });
  }
  const dropZones = places.map((one, i) => {
    const width = Math.max(one.width / 100 * wide, wordWidth(one.word) + 0.4);
    const deep = Math.max(one.height / 100 * tall, rowHeight + 0.4);
    const left = within(one.x / 100 * wide, wide - width);
    const above = top + within(one.y / 100 * tall, tall - deep);
    return { label: toHTML(String(i + 1), 'div'), showLabel: false, backgroundOpacity: 70, tipsAndFeedback: { tip: '' }, single: true, autoAlign: true,
      ...one.zone, ...place(left, above), width: round(width), height: round(deep), correctElements: [String(first + i)] };
  });
  return { settings: { size: { width: pageWidth, height: Math.round(height * em) } }, task: { elements, dropZones } };
}

function dragDrop(content) {
  const f = t.forms;
  const now = readPlaces(content.question);
  if (!now) return el('div', { className: 'sheet' }, hint(f.freeLayout), options(content, []));
  const { file, places, more } = now;
  const store = async (make, focus) => {
    const next = await make(readPlaces(here().question));
    await setNow(['question'], () => placesQuestion(next), focus);
  };
  const newWord = async (word = '') => ({ word, type: await madePart('AdvancedText', t.slides.text, {}) });
  const usePicture = async (one) => {
    if (!file) await setNow(['behaviour', 'showTitle'], () => false); // the task says it
    await store(async (old) => ({ ...old, picture: await imagePart(one) }));
  };
  const add = (x, y) => run(() => store(async (old) => {
    const [width, height] = [wordWidth('') / (pageWidth / em) * 100, (rowHeight + 0.4) / (pageWidth / em / ratio(file)) * 100];
    return { ...old, places: [...old.places, { ...await newWord(), x: x - width / 2, y: y - height / 2, width, height }] };
  }, ['places', places.length]));
  const wordField = (key, i, one, name) => {
    const last = i + 1 === now[key].length;
    const field = plainField({ value: one.word, name, enter: () => { if (last && key === 'more') moreWords(); else nextField(field); },
      save: (text) => run(() => {
        const word = text.replace(/\s*\n\s*/g, ' ').trim();
        // Without redrawing the sheet: the next field may already be in use.
        const next = readPlaces(here().question);
        next[key] = next[key].with(i, { ...next[key][i], word });
        const spot = key === 'places' && document.querySelectorAll('.spot span')[i];
        if (spot) spot.textContent = word || i + 1;
        return keep(next);
      }) });
    return placed([key, i], field);
  };
  const keep = async (next) => {
    state = await call('/api/edits', [putEdit([...pointPath(), 'question'], placesQuestion(next))]);
    showStatus();
    refreshPreview();
  };
  const moreWords = () => run(() => store(async (old) => ({ ...old, more: [...old.more, await newWord()] }), ['more', more.length]));
  const without = (key, i) => run(() => store((old) => ({ ...old, [key]: old[key].filter((_, n) => n !== i) })));
  const row = (key, name) => (one, i) => el('div', { className: 'line answer' }, key === 'places' ? el('span', { className: 'number', textContent: i + 1 }) : el('span'),
    wordField(key, i, one, name), tools(iconButton(button({ className: 'icon' }, () => without(key, i)), 'remove', `${f.remove}: ${one.word || i + 1}`)));
  const task = plainField({ value: now.task, name: t.description, enter: () => nextField(task), save: (text) => run(async () => {
    const next = readPlaces(here().question);
    await keep({ ...next, task: text.replace(/\s*\n\s*/g, ' ').trim(), about: next.about || (await newWord()).type });
  }) });
  return el('div', { className: 'sheet pictured-list' }, ...(file ? [topLine(task)] : []),
    ...boardLines(file, usePicture, f.dragHint, () => board({ file, add, marks: places.map(({ x, y, width, height, word }) => ({ x, y, width, height, ...(word ? { label: word } : {}) })),
      select: (n) => focusAt(['places', n]), move: (n, place) => run(() => { const next = readPlaces(here().question); next.places = next.places.with(n, { ...next.places[n], ...place }); return keep(next); }) }), add),
    ...(places.length ? [heading(f.dragWords), ...places.map(row('places', f.dragWord)), heading(f.moreWords), ...more.map(row('more', f.dragWord)), addLine(f.addMoreWord, moreWords)] : []),
    options(content, [behaviour('enableRetry')]));
}

/* Charts and sums */

const chartColors = ['#1f6f8b', '#e0962e', '#5a8f3c', '#b8455a', '#6a5a9e', '#8a7a5c'];
const onColor = (color) => {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(longColor(color).slice(i, i + 2), 16));
  return r * 0.299 + g * 0.587 + b * 0.114 > 150 ? '#000000' : '#ffffff';
};
const chartEntry = (number) => ({ text: '', value: 1, color: chartColors[number % chartColors.length], fontColor: onColor(chartColors[number % chartColors.length]) });

function chart(content) {
  const f = t.forms;
  const value = (path, number) => {
    const field = el('input', { className: 'time wide', value: String(number ?? '').replace('.', lang === 'en' ? '.' : ','), inputMode: 'decimal' });
    field.setAttribute('aria-label', f.value);
    field.addEventListener('focus', () => field.select());
    field.addEventListener('change', () => {
      const next = Number(field.value.replace(',', '.'));
      if (!field.value.trim() || !(next >= 0)) { showError(f.badValue); return; }
      put(path, next);
    });
    return field;
  };
  const items = content.listOfTypes || [];
  const sheet = el('div', { className: 'sheet' }, heading(f.values),
    ...entries({ path: ['listOfTypes'], items, first: ['text'], label: f.addValue, make: () => chartEntry(items.length),
      body: (item, path) => el('div', { className: 'valued' }, rawField([...path, 'text'], f.label, item.text), value([...path, 'value'], item.value),
        colorField(f.color, item.color, (color) => setAt(path, (old) => ({ ...old, color, fontColor: onColor(color) })))) }), options(content, []));
  return withSettings(sheet, choice(f.chartKind, content.graphMode || 'pieChart', [['pieChart', f.pie], ['barChart', f.bars]], (kind) => put(['graphMode'], kind)));
}
const setAt = (path, make) => run(() => setNow(path, make));

function arithmetic(content) {
  const f = t.forms;
  const equations = content.quizType === 'linearEquation';
  const kind = equations ? 'equations' : content.arithmeticType || 'addition';
  const names = Object.entries(f.sums);
  const save = (next) => run(async () => {
    state = await call('/api/edits', next === 'equations' ? [putEdit([...pointPath(), 'quizType'], 'linearEquation')]
      : [putEdit([...pointPath(), 'quizType'], 'arithmetic'), putEdit([...pointPath(), 'arithmeticType'], next)]);
    render();
    refreshPreview();
  });
  return withSettings(el('div', { className: 'sheet' }, topLine(rawField(['intro'], f.intro, content.intro)), options(content, [])),
    choice(f.sum, kind, names, save),
    ...(equations ? [choice(f.level, content.equationType || 'intermediate', Object.entries(f.levels), (value) => put(['equationType'], value)),
      toggle(f.fractions, !!content.useFractions, (on) => put(['useFractions'], on))] : []),
    countField(f.sumCount, content.maxQuestions ?? 20, 2, 100, (count) => put(['maxQuestions'], count)));
}

/* Recordings */

const pickSound = async (many) => (await call('/api/media', { kind: 'audio', many })).files.map((file) => ({ ...file, copyright: { license: 'U' } }));
function soundLine(path, files) {
  const use = ([file]) => setNow(path, () => [file]);
  const pick = () => run(async () => {
    const found = await pickSound(false);
    if (found.length) await use(found);
  });
  const file = files?.[0];
  const label = file ? t.forms.replaceSound : t.forms.addSound;
  return takes(el('div', { className: 'sound' }, ...(file?.path ? [media('audio', file, { controls: true, preload: 'metadata' })] : []),
    file ? button({ className: 'all', textContent: label }, pick) : button({ className: 'primary', textContent: label }, pick)), 'audio', use);
}

function audio(content) {
  const f = t.forms;
  return withSettings(el('div', { className: 'sheet' }, heading(f.sound), el('div', { className: 'line answer' }, el('span'), soundLine(['files'], content.files)),
    ...(content.files?.length ? [] : [hint(f.soundHint)]), options(content, [])),
  choice(f.player, content.playerMode || 'minimalistic', [['minimalistic', f.playerButton], ['full', f.playerFull]], (kind) => put(['playerMode'], kind)));
}

function dictation(content) {
  const f = t.forms;
  const items = content.sentences || [];
  const add = async (files) => setNow(['sentences'], (old) => [...(old || []).filter((one) => one.text || one.sample?.length), ...files.map((file) => ({ text: '', sample: [file] }))], ['sentences', items.filter((one) => one.text || one.sample?.length).length, 'text']);
  const pick = () => run(async () => {
    const files = await pickSound(true);
    if (files.length) await add(files);
  });
  return takes(el('div', { className: 'sheet' }, topLine(longField(['taskDescription'], t.description, content.taskDescription)), heading(f.dictated),
    ...entries({ path: ['sentences'], items, first: ['text'], label: t.addSentence, make: () => ({ text: '' }),
      body: (item, path) => el('div', {}, rawField([...path, 'text'], t.sentence, item.text), soundLine([...path, 'sample'], item.sample)) }),
    el('div', { className: 'line more' }, el('span'), el('div', {}, button({ className: 'all', textContent: f.addSounds }, pick))), hint(f.dictationHint),
    options(content, [behaviour('enableRetry'), behaviour('enableSolutionsButton'), ['ignorePunctuation', ['behaviour', 'scoring', 'ignorePunctuation'], true]])), 'audio', add);
}

Object.assign(formEditors, {
  'H5P.MemoryGame': memoryGame, 'H5P.ImagePair': imagePairs, 'H5P.ImageSequencing': imageSequence, 'H5P.ImageSlider': imageSlider,
  'H5P.ImageJuxtaposition': juxtaposition, 'H5P.Agamotto': agamotto, 'H5P.GuessTheAnswer': guessAnswer, 'H5P.ImageHotspots': imageHotspots,
  'H5P.ImageHotspotQuestion': findSpot, 'H5P.DragQuestion': dragDrop, 'H5P.ArithmeticQuiz': arithmetic, 'H5P.Chart': chart,
  'H5P.Audio': audio, 'H5P.Dictation': dictation,
});
