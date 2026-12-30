'use strict';
// Simple editors for exercises in which learners find their own way: game map
// and branching scenario. Also the documentation tool, the collage, and turning
// an exercise into another type.

/* Game map. A station is open like a chapter of a book. */

const mapPath = ['gamemapSteps', 'gamemap', 'elements'];
const stationName = (station, i) => unescapeText(station.label || '') || t.paths.station.replace('{number}', i + 1);
const isStation = (one) => one.type !== 'special-stage';

// The lines on the map come from the neighbours of the stations.
const mapLines = (stations) => stations.flatMap((one, i) => (one.neighbors || []).map(Number).filter((k) => k > i).map((k) => [i, k]));
function mapEdits(stations, lines) {
  const kept = walk(state.content, ['gamemapSteps', 'gamemap', 'paths']) || [];
  const paths = mapLines(stations).map(([from, to]) => {
    const old = lines?.(from, to) ?? kept.find((one) => (one.from === from && one.to === to) || (one.from === to && one.to === from));
    return old ? { ...old, from, to } : { from, to, visualsType: 'global' };
  });
  return [putEdit(mapPath, stations), putEdit(['gamemapSteps', 'gamemap', 'paths'], paths)];
}
async function saveMap(stations, lines) {
  const [first, second] = mapEdits(stations, lines);
  state = await call('/api/edits', [first]);
  state = await call('/api/edits', [putEdit(second.path, second.value)]);
}
const joined = (stations, a, b, on) => stations.map((one, i) => {
  if (i !== a && i !== b) return one;
  const other = String(i === a ? b : a);
  const rest = (one.neighbors || []).map(String).filter((k) => k !== other);
  return { ...one, neighbors: on ? [...rest, other] : rest };
});

function gameMap(content) {
  const f = t.forms;
  const p = t.paths;
  const stations = sectionsOf(content);
  const file = content.gamemapSteps?.backgroundImageSettings?.backgroundImage;
  if (slide !== null) return station(content, stations);
  // Moving a station does not draw the sheet again, so always ask for the latest.
  const latest = () => sectionsOf(state.content);
  const add = (x, y) => run(async () => {
    const stations = latest();
    const width = 8;
    const height = round(width * ratio(file));
    const next = [...stations, { id: crypto.randomUUID(), type: 'stage', label: p.station.replace('{number}', stations.length + 1), canBeStartStage: !stations.length,
      time: {}, accessRestrictions: { allOrAnyRestrictionSet: 'all', restrictionSetList: [] }, contentsList: [{ contentType: await newText() }], neighbors: [],
      telemetry: { x: String(round(within(x - width / 2, 100 - width))), y: String(round(within(y - height / 2, 100 - height))), width: String(width), height: String(height) } }];
    // The way goes on from the last station.
    await saveMap(stations.length ? joined(next, stations.length - 1, stations.length, true) : next);
    openSlide(stations.length);
    const name = document.querySelector('.question textarea');
    name?.focus();
    name?.select();
  });
  const remove = (gone) => run(async () => {
    const stations = latest();
    const moved = (k) => (k > gone ? k - 1 : k);
    const kept = walk(state.content, ['gamemapSteps', 'gamemap', 'paths']) || [];
    const next = stations.filter((_, i) => i !== gone).map((one) => ({ ...one, neighbors: (one.neighbors || []).map(Number).filter((k) => k !== gone).map((k) => String(moved(k))) }));
    if (next.length && !next.some((one) => one.canBeStartStage)) next[0] = { ...next[0], canBeStartStage: true };
    await saveMap(next, (from, to) => kept.find((one) => one.from !== gone && one.to !== gone && [[from, to], [to, from]].some(([a, b]) => moved(one.from) === a && moved(one.to) === b)) || null);
    render();
    refreshPreview();
  });
  const rows = stations.map((one, i) => el('div', { className: 'line answer' }, el('span', { className: 'number', textContent: i + 1 }),
    isStation(one) ? button({ className: 'point' }, () => openSlide(i), el('strong', { textContent: stationName(one, i) }), el('span', { textContent: kindsIn(one.contentsList, 'contentType') || f.emptyChapter }))
      : button({ className: 'point' }, () => setMode('full'), el('strong', { textContent: stationName(one, i) }), el('span', { textContent: t.full })),
    tools(iconButton(button({ className: 'icon' }, () => remove(i)), 'remove', `${f.remove}: ${i + 1}`))));
  const place = (one) => Object.fromEntries(['x', 'y', 'width', 'height'].map((key) => [key, Number(one.telemetry?.[key]) || 0]));
  const sheet = el('div', { className: 'sheet slides pictured-list' },
    ...boardLines(file, (one) => setNow(['gamemapSteps', 'backgroundImageSettings', 'backgroundImage'], () => one), p.mapHint, () => board({ file, add,
      marks: stations.map((one) => ({ ...place(one), round: true })), select: (i) => (isStation(stations[i]) ? openSlide(i) : setMode('full')),
      move: (i, next) => put([...mapPath, i, 'telemetry'], Object.fromEntries(Object.entries(next).map(([key, value]) => [key, String(value)]))) }), add),
    ...(rows.length ? [heading(p.stations), ...rows] : []),
    options(content, [['stationNames', ['behaviour', 'map', 'showLabels'], true], ['enableRetry', ['behaviour', 'enableRetry'], true], ['enableSolutionsButton', ['behaviour', 'enableSolutionsButton'], true]]));
  return withSettings(sheet, choice(p.order, content.behaviour?.map?.roaming || 'free', [['free', p.free], ['complete', p.complete], ['success', p.success]], (value) => put(['behaviour', 'map', 'roaming'], value)));
}

function station(content, stations) {
  const p = t.paths;
  const one = stations[slide];
  const others = stations.map((other, i) => ({ other, i })).filter(({ i }) => i !== slide);
  const near = (one.neighbors || []).map(Number);
  return el('div', { className: 'sheet slides' }, backLine(p.allStations), topLine(rawField([...mapPath, slide, 'label'], p.stationName, one.label)),
    ...partList({ title: p.tasks, kinds: mapKinds, more: moreMapKinds, insertTitle: p.addTask, wrap: (part) => ({ contentType: part }) }),
    ...(others.length ? [heading(p.connected), el('div', { className: 'line' }, el('span'), el('div', { className: 'checks' }, ...others.map(({ other, i }) =>
      toggle(stationName(other, i), near.includes(i), (on) => run(async () => {
        await saveMap(joined(sectionsOf(state.content), slide, i, on));
        showStatus();
        refreshPreview();
      })))))] : []),
    options(content, []));
}
const mapKinds = ['Text', 'Image', 'MultiChoice', 'TrueFalse', 'Blanks', 'DragText', 'MarkTheWords', 'SingleChoiceSet', 'Dialogcards'];
const moreMapKinds = ['Accordion', 'Agamotto', 'Audio', 'Crossword', 'DragQuestion', 'Essay', 'ImageHotspotQuestion', 'ImageHotspots', 'ImageSlider', 'MemoryGame'];

const kindsIn = (list, field) => [...new Set((list || []).map((entry) => (field ? entry?.[field] : entry)).filter((part) => part?.library)
  .map((part) => slideKindName(part.library.split(' ')[0].replace('H5P.', '')) || part.metadata?.contentType || ''))].filter(Boolean).join(', ');
const backLine = (label) => el('div', { className: 'line pointbar' }, el('span'), el('div', {}, button({}, () => { document.activeElement?.blur(); run(() => openSlide(null)); }, icon('back'), label)));

/* Branching scenario: all steps under each other, and where each one leads. */

const stepsPath = ['branchingScenario', 'content'];
const stepsOf = (content) => walk(content, stepsPath) || [];
const isDecision = (step) => !!step?.type?.library?.startsWith('H5P.BranchingQuestion ');
const waysOf = (step) => (isDecision(step) ? step.type.params?.branchingQuestion?.alternatives || [] : []);
const stepWords = (step) => (isDecision(step) ? plainText(step.type.params?.branchingQuestion?.question) ?? '' : step.type?.params?.alt || wordsOf(step.type?.params)) || '';
const stepKind = (step) => { const kind = (step.type?.library || '').split(' ')[0].replace('H5P.', ''); return kind === 'BranchingQuestion' ? t.paths.decision : slideKindName(kind) || step.type?.metadata?.contentType || kind; };

// Changes every reference to another step.
const relinked = (steps, to) => steps.map((step) => ({ ...step, ...(step.nextContentId === undefined ? {} : { nextContentId: to(step.nextContentId) }),
  ...(isDecision(step) ? { type: { ...step.type, params: { ...step.type.params, branchingQuestion: { ...step.type.params.branchingQuestion,
    alternatives: waysOf(step).map((way) => ({ ...way, nextContentId: to(way.nextContentId) })) } } } } : {}) }));

function scenario(content) {
  const f = t.forms;
  const p = t.paths;
  const base = content.branchingScenario || {};
  const steps = stepsOf(content);
  const reached = new Set([0, ...steps.flatMap((step) => (isDecision(step) ? waysOf(step).map((way) => way.nextContentId) : [step.nextContentId]))]);
  const store = async (next, focus) => {
    state = await call('/api/edits', [putEdit(stepsPath, next)]);
    render();
    refreshPreview();
    if (focus) focusAt(focus);
  };
  const where = (path, value, own) => {
    const ends = (base.endScreens || []).filter((end) => end.contentId < -1);
    const name = (step, i) => `${i + 1}. ${stepWords(step).slice(0, 40) || stepKind(step)}`;
    const list = steps.map((step, i) => [String(i), name(step, i)]).filter(([i]) => Number(i) !== own);
    if (value < -1 && !ends.some((end) => end.contentId === value)) ends.push({ contentId: value });
    const known = value >= -1 && value < steps.length ? value : value < -1 ? value : -1;
    const row = choice(p.leads, String(known), [...list, ['-1', p.end], ...ends.map((end) => [String(end.contentId), `${p.end}: ${unescapeText(end.endScreenTitle || '') || end.contentId}`])],
      (next) => run(async () => { state = await call('/api/edits', [putEdit(path, Number(next))]); render(); refreshPreview(); }));
    // Typing does not draw the sheet again, so the names are looked up here.
    const select = row.querySelector('select');
    const rename = () => { for (const one of select.options) if (Number(one.value) >= 0) one.textContent = name(stepsOf(state.content)[one.value], Number(one.value)); };
    for (const event of ['pointerenter', 'focus']) select.addEventListener(event, rename);
    return row;
  };
  const remove = (gone) => run(() => store(relinked(stepsOf(state.content).filter((_, i) => i !== gone), (id) => (id === gone ? -1 : id > gone ? id - 1 : id))));
  const rows = steps.map((step, i) => {
    const path = [...stepsPath, i];
    const inner = [...path, 'type', 'params'];
    const body = isDecision(step) ? decision(step, [...inner, 'branchingQuestion'], (at, value) => where(at, value, i))
      : step.type?.library ? el('div', {}, partBody(step.type, inner, i, async (file) => {
        state = await call('/api/edits', [{ path: [...inner, 'file'], value: file }]);
        render();
        refreshPreview();
      }), where([...path, 'nextContentId'], step.nextContentId ?? -1, i)) : el('p', { className: 'locked', textContent: f.otherMedia });
    return el('div', { className: 'line answer scene' }, el('span', { className: 'number', textContent: i + 1 }),
      el('div', {}, ...(reached.has(i) ? [] : [el('p', { className: 'warn', textContent: p.unreached })]), body),
      tools(iconButton(button({ className: 'icon', disabled: steps.length < 2 }, () => remove(i)), 'remove', `${f.remove}: ${i + 1}`)));
  });
  const insert = (kind) => run(async () => {
    const file = kind === 'Image' ? await pickPicture() : null;
    if (kind === 'Image' && !file) return; // cancelled
    const step = await newStep(kind, file);
    const steps = stepsOf(state.content); // with the texts that were typed in
    // The way goes on from the last step if that was the end.
    const last = steps.length - 1;
    const before = last >= 0 && !isDecision(steps[last]) && (steps[last].nextContentId ?? -1) === -1 ? steps.with(last, { ...steps[last], nextContentId: steps.length }) : steps;
    await store([...before, step], kind === 'BranchingQuestion' ? [...stepsPath, steps.length, 'type', 'params', 'branchingQuestion', 'question'] : null);
    if (kind === 'ImageHotspots') openPoint(steps.length);
  });
  const end = (base.endScreens || []).findIndex((one) => one.contentId === -1);
  const kinds = ['BranchingQuestion', 'Text', 'Image', 'ImageHotspots'];
  const sheet = el('div', { className: 'sheet slides' }, topLine(rawField(['branchingScenario', 'startScreen', 'startScreenTitle'], f.title, base.startScreen?.startScreenTitle)),
    plainLine(rawField(['branchingScenario', 'startScreen', 'startScreenSubtitle'], f.intro, base.startScreen?.startScreenSubtitle)),
    heading(p.steps), hint(p.stepsHint), ...rows, heading(p.addStep),
    el('div', { className: 'line insert' }, el('span'), el('div', { className: 'kinds' }, ...kinds.map((kind) => button({}, () => insert(kind), kind === 'BranchingQuestion' ? p.decision : slideKindName(kind))))),
    ...(end < 0 ? [] : [heading(p.end), plainLine(rawField(['branchingScenario', 'endScreens', end, 'endScreenTitle'], p.endTitle, base.endScreens[end].endScreenTitle)),
      plainLine(rawField(['branchingScenario', 'endScreens', end, 'endScreenSubtitle'], p.endText, base.endScreens[end].endScreenSubtitle))]),
    options(content, []));
  const back = ['branchingScenario', 'behaviour', 'enableBackwardsNavigation'];
  return withSettings(sheet, toggle(p.backwards, !!walk(content, back), (on) => put(back, on)));
}

function decision(step, path, where) {
  const p = t.paths;
  const { question, alternatives = [] } = step.type.params?.branchingQuestion || {};
  const list = [...path, 'alternatives'];
  return el('div', { className: 'decision' }, paragraphField([...path, 'question'], t.question, question),
    ...alternatives.map((way, i) => el('div', { className: 'way' }, rawField([...list, i, 'text'], `${p.choice} ${i + 1}`, way.text), where([...list, i, 'nextContentId'], way.nextContentId ?? -1),
      iconButton(button({ className: 'icon', disabled: alternatives.length < 3 }, () => changeList(list, (all) => all.filter((_, n) => n !== i))), 'remove', `${t.forms.remove}: ${p.choice} ${i + 1}`))),
    el('div', { className: 'links' }, button({ className: 'all', textContent: p.addChoice }, () => changeList(list, (all) => [...all, newWay()], [...list, alternatives.length, 'text']))));
}
const newWay = () => ({ text: '', nextContentId: -1, feedback: {} });
async function newStep(kind, file) {
  const name = kind === 'BranchingQuestion' ? t.paths.decision : slideKindName(kind);
  const type = newPart(await call('/api/part', { library: slideLibrary(kind) }), name);
  if (kind === 'BranchingQuestion') type.params = { ...type.params, branchingQuestion: { question: '<p></p>', alternatives: [newWay(), newWay()] } };
  if (kind === 'Text') type.params.text = '';
  if (file) Object.assign(type.params, pictureParams(file));
  return { type, showContentTitle: false, proceedButtonText: t.paths.proceed, forceContentFinished: 'useBehavioural', contentBehaviour: 'useBehavioural', feedback: {}, ...(kind === 'BranchingQuestion' ? {} : { nextContentId: -1 }) };
}

/* Documentation tool. A page is open like a chapter of a book. */

const toolPages = ['StandardPage', 'GoalsPage', 'GoalsAssessmentPage', 'DocumentExportPage'];
const pageKindOf = (page) => (page?.library || '').split(' ')[0].replace('H5P.', '');

async function newToolPage(kind) {
  const page = newPart(await call('/api/part', { library: partLibrary(kind) }), t.paths[kind]);
  if (kind === 'StandardPage') page.params.elementList = [await madePart('TextInputField', t.paths.field, { taskDescription: '', inputFieldSize: '3' })];
  return page;
}

function documentation(content) {
  const p = t.paths;
  const pages = content.pagesList || [];
  if (slide !== null) return toolPage(content, pages[slide]);
  const add = (kind) => run(async () => {
    const page = await newToolPage(kind);
    const pages = sectionsOf(state.content);
    const number = pages.length;
    // The page that makes the document stays the last one.
    const last = number && pageKindOf(pages[number - 1]) === 'DocumentExportPage' && kind !== 'DocumentExportPage' ? number - 1 : number;
    state = await call('/api/edits', [putEdit(['pagesList'], pages.toSpliced(last, 0, page))]);
    openSlide(last);
    const name = document.querySelector('.question textarea');
    name?.focus();
    name?.select();
  });
  const rows = pages.map((page, i) => el('div', { className: 'line answer' }, el('span', { className: 'number', textContent: i + 1 }),
    button({ className: 'point' }, () => openSlide(i), el('strong', { textContent: page.metadata?.title || p[pageKindOf(page)] }), el('span', { textContent: p[pageKindOf(page)] || '' })),
    entryTools(['pagesList'], i, { count: pages.length, order: true })));
  return el('div', { className: 'sheet slides' }, heading(p.pages), hint(p.toolHint), ...rows, heading(p.addPage),
    el('div', { className: 'line insert' }, el('span'), el('div', { className: 'kinds' }, ...toolPages.filter(partLibrary).map((kind) => button({}, () => add(kind), p[kind])))), options(content, []));
}

function toolPage(content, page) {
  const p = t.paths;
  const kind = pageKindOf(page);
  const base = ['pagesList', slide];
  const title = plainField({ value: page.metadata?.title || '', name: p.pageTitle, enter: () => nextField(title),
    save: (text) => put([...base, 'metadata'], { ...walk(state.content, base).metadata, title: text.replace(/\s*\n\s*/g, ' ').trim() || p[kind] }) });
  return el('div', { className: 'sheet slides' }, backLine(p.allPages), topLine(title),
    ...(kind === 'StandardPage' ? partList({ title: t.forms.onPage, kinds: ['TextInputField', 'Text', 'Image', 'Accordion'], insertTitle: t.forms.addToPage, wrap: (part) => part })
      : [plainLine(longField([...base, 'params', 'description'], t.description, page.params?.description))]), options(content, []));
}

// A question with a field in which learners write.
function inputField(params, path) {
  const p = t.paths;
  return el('div', {}, rawField([...path, 'taskDescription'], t.question, params.taskDescription),
    choice(p.fieldSize, params.inputFieldSize || '1', [['1', p.oneLine], ['3', p.fewLines], ['10', p.manyLines]], (value) => put([...path, 'inputFieldSize'], value)),
    toggle(p.required, !!params.requiredField, (on) => put([...path, 'requiredField'], on)));
}

/* Collage */

const collageRows = { 1: '1', 2: '2', 3: '2-1', 4: '2-2', 5: '2-3', 6: '3-3' };
const roomIn = (rows) => rows.split('-').reduce((sum, count) => sum + Number(count), 0);

function collage(content) {
  const f = t.forms;
  const p = t.paths;
  const base = content.collage || {};
  const clips = (base.clips || []).filter((clip) => clip?.image?.path);
  const slot = fileSlot('image', 'alt');
  const store = async (change) => {
    const now = state.content.collage || {}; // with the descriptions that were typed in
    const next = change((now.clips || []).filter((clip) => clip?.image?.path));
    const list = next.slice(0, 6);
    const rows = roomIn(now.template || '2-1') === list.length ? now.template || '2-1' : collageRows[list.length] || '1';
    state = await call('/api/edits', [putEdit(['collage'], { ...now, clips: list, template: rows })]);
    render();
    refreshPreview();
    if (next.length > 6) showError(p.collageMax);
  };
  const clip = (file) => ({ image: file, alt: '', offset: { top: 0, left: 0 }, scale: 1 });
  const add = (files) => store((all) => [...all, ...files.map(clip)]);
  const pick = () => run(async () => {
    const files = await pickPictures();
    if (files.length) await add(files);
  });
  const rows = clips.map((one, i) => el('div', { className: 'line answer' }, el('span', { className: 'number', textContent: i + 1 }),
    shot(['collage', 'clips', (base.clips || []).indexOf(one)], one, { ...slot, make: async (file) => ({ image: file }) }),
    tools(iconButton(button({ className: 'icon', disabled: i === 0 }, () => run(() => store((all) => all.with(i - 1, all[i]).with(i, all[i - 1])))), 'up', `${t.slides.up}: ${i + 1}`),
      iconButton(button({ className: 'icon' }, () => run(() => store((all) => all.filter((_, n) => n !== i)))), 'remove', `${f.remove}: ${i + 1}`))));
  const sheet = takes(picturePage(heading(t.material.pictures), ...rows, clips.length ? (clips.length < 6 ? addLine(f.addPictures, pick) : hint(p.collageMax))
    : el('div', { className: 'line choose' }, el('span'), el('div', {}, button({ className: 'primary', textContent: f.choosePictures }, pick), el('p', { className: 'note', textContent: f.chooseHint }))),
  options(content, [])), 'image', add);
  const fitting = ['1', '1-1', '2', '2-1', '1-2', '2-2', '3-1', '1-3', '2-3', '3-2', '3-3'].filter((rowsOf) => roomIn(rowsOf) === clips.length);
  const shape = String(base.options?.heightRatio ?? 0.75);
  const shapes = [['0.5625', p.wide], ['0.75', p.classic], ['1', p.square]];
  return withSettings(sheet, ...(fitting.length > 1 ? [choice(p.perRow, base.template, fitting.map((one) => [one, one.replace('-', ' + ')]), (value) => put(['collage', 'template'], value))] : []),
    ...(shapes.some(([key]) => key === shape) ? [choice(p.shape, shape, shapes, (value) => put(['collage', 'options', 'heightRatio'], Number(value)))] : []),
    toggle(p.frame, base.options?.frame ?? true, (on) => put(['collage', 'options', 'frame'], on)));
}

/* Another type */

const partOfPage = async (content) => ({ content, useSeparator: 'auto' });
const wholePart = () => ({ library: state.library, params: state.content, subContentId: crypto.randomUUID(),
  metadata: { contentType: texts.types[mainKind()]?.[0] || '', license: 'U', title: state.file.replace(/\.h5p$/i, ''), authors: [], changes: [] } });

// Which types an exercise can become, and the content it then has. The parts
// are looked up after the new exercise is there.
const turns = {
  QuestionSet: { from: quizKinds, make: (part) => [{ path: ['questions'], value: [part] }] },
  Column: { from: [...pageKinds.slice(2), ...morePageKinds], make: async (part) => [{ path: ['content'], value: [await partOfPage(part)] }] },
  InteractiveBook: { from: ['Column'], make: async (part) => {
    const chapter = await newChapter(part.metadata.title);
    return [{ path: ['chapters'], value: [{ ...chapter, params: part.params }] }];
  } },
  Dialogcards: { from: ['Flashcards'], make: ({ params }) => [{ path: ['dialogs'], value: (params.cards || []).map((card) => ({
    text: toHTML(unescapeText(card.text || ''), 'p'), answer: toHTML(unescapeText(card.answer || ''), 'p'), tips: {}, ...(card.image ? { image: card.image, imageAltText: card.imageAltText || '' } : {}) })) },
    ...(plainOf(params.description) ? [{ path: ['description'], value: toHTML(unescapeText(params.description), 'p') }] : [])] },
  Flashcards: { from: ['Dialogcards'], make: ({ params }) => [{ path: ['cards'], value: (params.dialogs || []).map((card) => ({
    text: escapeText(plainOf(card.text)), answer: escapeText(plainOf(card.answer)), ...(card.image ? { image: card.image, imageAltText: card.imageAltText || '' } : {}) })) },
    ...(plainOf(params.description) || plainOf(params.title) ? [{ path: ['description'], value: escapeText(plainOf(params.description) || plainOf(params.title)) }] : [])] },
};
const plainOf = (html) => new DOMParser().parseFromString(html || '', 'text/html').body.textContent.replace(/\s+/g, ' ').trim();

// Only if the other type takes exactly this version.
const turnsInto = () => (inside !== null || slide !== null || unfinished(state.library, state.content) ? [] : Object.keys(turns).filter((kind) => turns[kind].from.includes(mainKind()) && state.turns?.includes(kind)));

const turnLink = () => (turnsInto().length ? [button({ className: 'all', textContent: t.paths.turn }, showTurns)] : []);

function showTurns() {
  const p = t.paths;
  const dialog = el('dialog', { className: 'turns' });
  const go = (kind) => {
    dialog.close();
    run(async () => {
      const part = wholePart();
      const title = unescapeText(state.title || part.metadata.title);
      state = await call('/api/new', { library: typeLibrary(kind), title, language: state.language, keep: true });
      resetVideo();
      load(await call('/api/edits', await turns[kind].make(part)));
    });
  };
  dialog.append(el('h2', { textContent: p.turn }), el('p', { textContent: p.turnAbout }),
    el('div', { className: 'kinds' }, ...turnsInto().map((kind) => button({}, () => go(kind), texts.types[kind][0]))),
    el('div', { className: 'buttons end' }, button({ textContent: t.cancel }, () => dialog.close())));
  dialog.addEventListener('close', () => dialog.remove());
  document.body.append(dialog);
  dialog.showModal();
}

Object.assign(formEditors, { 'H5P.GameMap': gameMap, 'H5P.BranchingScenario': scenario, 'H5P.DocumentationTool': documentation, 'H5P.Collage': collage });
