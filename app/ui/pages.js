'use strict';
// Simple editors for content that is put together from other exercises: quiz,
// learning page and book. A part opens in the simple editor of its type.

const isBook = () => mainKind() === 'InteractiveBook';
const chaptersOf = (content) => content.chapters || [];
// What opens like a slide: chapters, stations on a map, pages of a document.
const sectionList = () => ({ InteractiveBook: ['chapters'], GameMap: mapPath, DocumentationTool: ['pagesList'] })[mainKind()] || ['presentation', 'slides'];
const sectionsOf = (content) => walk(content, sectionList()) || [];
const sectionPath = () => [...sectionList(), slide];

const quizKinds = ['MultiChoice', 'TrueFalse', 'Blanks', 'DragText', 'MarkTheWords', 'DragQuestion', 'Essay'];
const pageKinds = ['Text', 'Image', 'MultiChoice', 'TrueFalse', 'Blanks', 'DragText', 'MarkTheWords', 'SingleChoiceSet', 'Essay', 'Summary', 'Dialogcards', 'Accordion'];
const morePageKinds = ['ImageHotspots', 'ImageHotspotQuestion', 'DragQuestion', 'MemoryGame', 'ImageSlider', 'Agamotto', 'GuessTheAnswer', 'Chart', 'Audio'];
let moreKinds = false; // all kinds are on the screen

// What stands in the list for one part. Texts and pictures are edited there.
function partBody(part, path, number, setPicture) {
  const s = t.slides;
  const kind = part.library.split(' ')[0].replace('H5P.', '');
  const params = part.params || {};
  const name = slideKindName(kind) || part.metadata?.contentType || kind;
  if (kind === 'TextInputField') return inputField(params, path);
  if (kind === 'AdvancedText' || kind === 'Text') {
    const value = slideLines(params.text);
    return value === null ? lockedText(params.text)
      : plainField({ value, name: s.text, lines: true, save: (text) => editWhole({ path: [...path, 'text'], value: slideHTML(text) }) });
  }
  if (kind === 'Image') {
    const alt = plainField({ value: unescapeText(params.alt || ''), name: s.alt, enter: () => {}, save: (text) => editWhole(
      { path: [...path, 'alt'], value: escapeText(text.trim()) }, { path: [...path, 'decorative'], value: !text.trim() }) });
    const replace = button({ textContent: s.replace }, () => run(async () => {
      const file = await pickPicture();
      if (file) await setPicture(file);
    }));
    return el('div', { className: 'words' }, alt, el('div', { className: 'mark' }, replace));
  }
  const known = opensInside(kind);
  const words = wordsOf(params);
  return button({ className: 'point' }, () => (known ? openPoint(number) : setMode('full')),
    el('strong', { textContent: words || name }), el('span', { textContent: known ? (words ? name : ready[kind] || ['Chart', 'Audio'].includes(kind) ? '' : t.video.untitled) : words ? `${name}, ${t.full}` : t.full }));
}

// The parts of a quiz or page as a list, and the kinds that can be added.
function partList({ title, kinds, more = [], insertTitle, wrap }) {
  const s = t.slides;
  const all = pointsOf(state.content).map((entry, i) => ({ part: partOf(entry), i })).filter(({ part }) => part?.library);
  const path = listPath();
  const change = async (parts) => {
    state = await call('/api/edits', [putEdit(path, parts)]);
    render();
    refreshPreview();
  };
  const rows = all.map(({ part, i }, n) => {
    const swap = (other) => run(() => { const list = pointsOf(state.content); return change(list.with(i, list[other]).with(other, list[i])); });
    return el('div', { className: 'line answer' }, el('span', { className: 'number', textContent: n + 1 }),
      partBody(part, [...partPath(i), 'params'], i, async (file) => {
        state = await call('/api/edits', [{ path: [...partPath(i), 'params', 'file'], value: file }]);
        render();
        refreshPreview();
      }),
      tools(iconButton(button({ className: 'icon', disabled: n === 0 }, () => swap(all[n - 1].i)), 'up', `${s.up}: ${n + 1}`),
        iconButton(button({ className: 'icon', disabled: n + 1 === all.length }, () => swap(all[n + 1].i)), 'more', `${s.down}: ${n + 1}`),
        iconButton(button({ className: 'icon' }, () => run(() => change(pointsOf(state.content).filter((_, m) => m !== i)))), 'remove', `${t.forms.remove}: ${n + 1}`)));
  });
  const insert = (kind) => run(async () => {
    const file = kind === 'Image' ? await pickPicture() : null;
    if (kind === 'Image' && !file) return; // cancelled
    const part = await call('/api/part', { library: slideLibrary(kind) });
    if (file) Object.assign(part.params, pictureParams(file));
    if (kind === 'Text') part.params.text = '';
    if (kind === 'TextInputField') part.params.taskDescription = '';
    for (const { path: [name], value } of await starts[kind]?.('', state.language) || []) part.params[name] = value;
    const before = pointsOf(state.content).filter((entry) => partOf(entry)?.library);
    await change([...before, wrap(newPart(part, slideKindName(kind)))]);
    const here = ['Text', 'Image', 'TextInputField'].includes(kind);
    if (!here) openPoint(before.length);
    (here ? [...document.querySelectorAll('.sheet .answer textarea')].at(-1) : document.querySelector('.sheet textarea'))?.focus();
  });
  // Pictures that are dragged into the window come after everything else.
  const insertPictures = async (files) => {
    const parts = [];
    for (const file of files) parts.push(wrap(await imagePart(file)));
    await change([...pointsOf(state.content).filter((entry) => partOf(entry)?.library), ...parts]);
  };
  return [...(rows.length ? [heading(title), ...rows] : []),
    ...(all.some(({ part }) => part.library.startsWith('H5P.AdvancedText ')) ? [hint(s.listHint)] : []),
    heading(insertTitle),
    (kinds.includes('Image') ? (node) => takes(node, 'image', insertPictures) : (node) => node)(el('div', { className: 'line insert' }, el('span'), el('div', { className: 'kinds' },
      ...(moreKinds ? [...kinds, ...more] : kinds).filter(slideLibrary).map((kind) => button({}, () => insert(kind), slideKindName(kind))),
      ...(more.length && !moreKinds ? [button({ className: 'all', textContent: t.forms.moreKinds }, () => { moreKinds = true; render(); })] : []))))];
}

function quiz(content) {
  return el('div', { className: 'sheet slides' },
    ...partList({ title: t.forms.questions, kinds: quizKinds, insertTitle: t.forms.addQuestion, wrap: (part) => part }),
    options(content, [['passPercentage', ['passPercentage'], 50], ['randomQuestions', ['randomQuestions'], false],
      ['enableRetry', ['endGame', 'showRetryButton'], true], ['enableSolutionsButton', ['endGame', 'showSolutionButton'], true],
      ['backwards', ['disableBackwardsNavigation'], false, true]]));
}

const onPage = (part) => ({ content: part, useSeparator: 'auto' });
const pageParts = () => partList({ title: t.forms.onPage, kinds: pageKinds, more: morePageKinds, insertTitle: t.forms.addToPage, wrap: onPage });
const learningPage = (content) => el('div', { className: 'sheet slides' }, ...pageParts(), options(content, []));

const newChapter = async (title) => {
  const part = newPart(await call('/api/part', { library: partLibrary('Column') }), texts.types.Column[0]);
  part.params = { content: [onPage(await newText())] }; // H5P cannot open an empty chapter
  part.metadata.title = title;
  return part;
};
const chapterName = (number) => t.forms.chapter.replace('{number}', number + 1);

function book(content) {
  const f = t.forms;
  const chapters = chaptersOf(content);
  if (slide !== null) {
    const chapter = chapters[slide];
    const title = plainField({ value: chapter.metadata?.title || '', name: f.chapterTitle, enter: () => {},
      save: (text) => put(['chapters', slide, 'metadata'], { ...chapter.metadata, title: text.trim() || chapterName(slide) }) });
    const back = () => { document.activeElement?.blur(); run(() => openSlide(null)); };
    return el('div', { className: 'sheet slides' }, el('div', { className: 'line pointbar' }, el('span'), el('div', {}, button({}, back, icon('back'), f.allChapters))),
      topLine(title), ...pageParts(), options(content, []));
  }
  const rows = chapters.map((chapter, i) => {
    const kinds = [...new Set((chapter.params?.content || []).filter((entry) => entry.content?.library)
      .map(({ content: part }) => slideKindName(part.library.split(' ')[0].replace('H5P.', '')) || part.metadata?.contentType))];
    return el('div', { className: 'line answer' }, el('span', { className: 'number', textContent: i + 1 }),
      button({ className: 'point' }, () => openSlide(i), el('strong', { textContent: chapter.metadata?.title || chapterName(i) }), el('span', { textContent: kinds.join(', ') || f.emptyChapter })),
      entryTools(['chapters'], i, { count: chapters.length, order: true }));
  });
  const add = () => run(async () => {
    const number = chaptersOf(state.content).length;
    state = await call('/api/edits', [{ path: ['chapters'], value: [...chaptersOf(state.content), await newChapter(chapterName(number))] }]);
    openSlide(number);
    const title = document.querySelector('.question textarea');
    title?.focus();
    title?.select();
  });
  return el('div', { className: 'sheet slides' }, heading(f.chapters), ...rows, addLine(f.addChapter, add),
    options(content, [behaviour('defaultTableOfContents'), behaviour('displaySummary')]));
}

// Around the simple editor of one part.
function partEditor() {
  const back = () => {
    document.activeElement?.blur(); // takes over the text
    run(() => openPoint(null));
  };
  const label = { CoursePresentation: t.slides.backToSlide, QuestionSet: t.forms.backToQuiz, InteractiveBook: t.forms.backToChapter, GameMap: t.paths.backToStation, BranchingScenario: t.paths.backToSteps }[mainKind()] || t.forms.backToPage;
  const { library, params } = partOf(pointsOf(state.content)[inside]);
  const sheet = simpleEditors[library.split(' ')[0]](params);
  sheet.prepend(el('div', { className: 'line pointbar' }, el('span'), el('div', {}, button({}, back, icon('back'), label))));
  return sheet;
}

// How some new exercises begin.
const starts = {
  CoursePresentation: startSlides,
  Column: () => [{ path: ['content'], value: [] }],
  InteractiveBook: async () => [{ path: ['chapters'], value: [await newChapter(chapterName(0))] }],
  FindTheWords: () => [{ path: ['taskDescription'], value: t.forms.findTask }, { path: ['wordList'], value: '' }],
  ImagePair: () => [{ path: ['taskDescription'], value: t.forms.pairTask }, { path: ['behaviour'], value: { allowRetry: true } }],
  ImageSequencing: () => [{ path: ['taskDescription'], value: t.forms.sequenceTask }],
  Dictation: () => [{ path: ['taskDescription'], value: toHTML(t.forms.dictationTask, 'p') }],
  GameMap: () => [{ path: ['showTitleScreen'], value: false }, { path: ['gamemapSteps'], value: { backgroundImageSettings: {}, gamemap: { elements: [], paths: [] } } }],
  Collage: () => [{ path: ['collage'], value: { template: '2-1', options: { heightRatio: 0.75, spacing: 0.5, frame: true }, clips: [] } }],
  BranchingScenario: async (title) => [{ path: ['branchingScenario', 'startScreen'], value: { startScreenTitle: escapeText(title), startScreenSubtitle: '' } },
    { path: ['branchingScenario', 'content'], value: [await newStep('BranchingQuestion')] },
    { path: ['branchingScenario', 'endScreens'], value: [{ endScreenTitle: escapeText(t.paths.endDefault), endScreenSubtitle: '', contentId: -1 }] }],
  DocumentationTool: async () => [{ path: ['pagesList'], value: [await newToolPage('StandardPage'), await newToolPage('DocumentExportPage')] }],
  Chart: () => [{ path: ['listOfTypes'], value: [chartEntry(0), chartEntry(1)] }],
  Accordion: async () => [{ path: ['panels'], value: [await newPanel()] }],
  Timeline: (title, language) => [{ path: ['timeline', 'headline'], value: escapeText(title) },
    ...(['cs', 'da', 'de', 'en', 'es', 'fr', 'it', 'nl', 'pl', 'pt-br', 'sv', 'tr', 'uk'].includes(language)
      ? [{ path: ['timeline', 'language'], value: language === 'cs' ? 'cz' : language }] : [])],
};
