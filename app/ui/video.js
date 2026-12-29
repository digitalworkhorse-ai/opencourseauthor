'use strict';
// The simple editor for interactive videos: a list of points in the video. Each
// point is an exercise, which opens in its own simple editor.

let inside = null; // number of the point that is open, null: the list
let at = 0; // where the video in the preview stands, in seconds
let duration = 0;
let replacing = false; // another video is being picked

const pointPath = () => (inside === null ? [] : ['interactiveVideo', 'assets', 'interactions', inside, 'action', 'params']);
const pointsOf = (content) => content.interactiveVideo?.assets?.interactions || [];
// The content that the open editor works on: the exercise or a point in it.
const here = () => (inside === null ? state.content : pointsOf(state.content)[inside].action.params);
const kindOf = () => (inside === null ? state.library : pointsOf(state.content)[inside].action.library).split(' ')[0];
const savePoints = (points) => (state.content.interactiveVideo.assets
  ? { path: ['interactiveVideo', 'assets', 'interactions'], value: points }
  : { path: ['interactiveVideo', 'assets'], value: { interactions: points } });

function resetVideo() {
  inside = null;
  at = duration = 0;
  replacing = false;
}

function clock(seconds) {
  const s = Math.floor(seconds);
  const two = (n) => String(n).padStart(2, '0');
  return s < 3600 ? `${Math.floor(s / 60)}:${two(s % 60)}` : `${Math.floor(s / 3600)}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}`;
}

// "1:05" is 65, null if it is not a time.
function seconds(text) {
  if (!/^\s*\d+(:[0-5]?\d){0,2}\s*$/.test(text)) return null;
  return text.split(':').reduce((sum, part) => sum * 60 + Number(part), 0);
}

// Points at the very end would never be shown.
const inVideo = (time) => Math.max(0, duration ? Math.min(time, duration - 0.6) : time);

function timeField(value, onChange) {
  const v = t.video;
  const field = el('input', { className: 'time', value: clock(value), inputMode: 'numeric', title: v.at });
  field.setAttribute('aria-label', v.at);
  field.addEventListener('focus', () => field.select());
  field.addEventListener('change', () => {
    const time = seconds(field.value);
    showError(time === null ? v.badTime : '');
    if (time !== null) onChange(inVideo(time));
  });
  field.addEventListener('keydown', (event) => { if (event.key === 'Enter') field.blur(); });
  return field;
}

addEventListener('message', (event) => {
  const { type, time, duration: length } = event.data || {};
  if (event.source !== $('player').contentWindow || type !== 'time' || !Number.isFinite(time) || !Number.isFinite(length)) return;
  if (!previewReady || !state.open || inside !== null) return;
  at = Math.round(time * 10) / 10;
  duration = length;
  const field = document.querySelector('.insert .time');
  if (field && field !== document.activeElement) field.value = clock(at);
});

// A new video. The form of H5P starts with one empty entry in every list.
const startVideo = (title, points = []) => [
  { path: ['interactiveVideo', 'assets'], value: { interactions: points, bookmarks: [], endscreens: [] } },
  { path: ['interactiveVideo', 'video', 'startScreenOptions', 'title'], value: escapeText(title) },
];

const newPoint = (part, name, time) => ({
  // Questions cover the video, a note is a box at the top.
  ...(part.library.startsWith('H5P.Text ') ? { x: 5, y: 8, width: 36, height: 6 } : { x: 0, y: 0, width: 40, height: 22.5 }),
  duration: { from: time, to: Math.round((time + 0.5) * 10) / 10 },
  libraryTitle: name, pause: true, displayType: 'poster', buttonOnMobile: false, label: '',
  adaptivity: {
    correct: { allowOptOut: false, message: '' }, wrong: { allowOptOut: false, message: '' }, requireCompletion: false,
  },
  action: {
    ...part, subContentId: crypto.randomUUID(),
    metadata: { contentType: name, license: 'U', title: name, authors: [], changes: [] },
  },
});

const pointKinds = ['MultiChoice', 'TrueFalse', 'Blanks', 'DragText', 'MarkTheWords', 'Text'];
const kindName = (kind) => (kind === 'Text' ? t.video.note : texts.types[kind]?.[0]);
const partLibrary = (kind) => state.parts.find((full) => full.split(' ')[0] === 'H5P.' + kind);

function openPoint(number) {
  inside = number;
  render();
  refreshPreview();
}

function videoSource(cancel) {
  const v = t.video;
  const use = async (file) => {
    state = await call('/api/edits', [{ path: ['interactiveVideo', 'video', 'files'], value: [{ ...file, copyright: { license: 'U' } }] }]);
    replacing = false;
    at = duration = 0;
    render();
    refreshPreview();
  };
  const choose = button({ className: 'primary', textContent: v.choose }, () => run(async () => {
    choose.disabled = true;
    try {
      const file = await call('/api/video', {});
      if (file.path) await use(file);
    } finally {
      choose.disabled = false;
    }
  }));
  const link = el('input', { type: 'text', placeholder: v.link, spellcheck: false });
  link.setAttribute('aria-label', v.link);
  const form = el('form', { className: 'buttons' }, link, el('button', { textContent: v.useLink }));
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    const file = videoLink(link.value.trim());
    if (!file) { showError(v.badLink); return; }
    run(() => use(file));
  });
  return el('div', { className: 'line source' }, el('span'), el('div', {},
    el('div', { className: 'buttons' }, choose, ...(cancel ? [button({ textContent: t.cancel }, cancel)] : [])),
    el('p', { className: 'note', textContent: v.chooseHint }), form, el('p', { className: 'note', textContent: v.linkHint })));
}

// The kinds of links that H5P can play.
function videoLink(link) {
  const youtube = link.match(/(?:youtu\.be\/|youtube(?:-nocookie)?\.com\/(?:watch\?(?:\S*&)?v=|embed\/|shorts\/|live\/))([\w-]{11})/i);
  if (youtube) return { path: 'https://www.youtube.com/watch?v=' + youtube[1], mime: 'video/YouTube' };
  if (/^https:\/\/(\w+\.)?vimeo\.com\/\S*\d+/i.test(link)) return { path: link, mime: 'video/Vimeo' };
  const file = link.match(/^https:\/\/\S+\.(mp4|webm)(\?\S*)?$/i);
  return file ? { path: link, mime: 'video/' + file[1].toLowerCase() } : null;
}

function interactiveVideo(content) {
  const v = t.video;
  const video = content.interactiveVideo?.video || {};
  const points = pointsOf(content);
  const titleField = plainField({
    value: unescapeText(video.startScreenOptions?.title || ''), name: v.title, enter: () => {},
    save: (text) => edit({ path: ['interactiveVideo', 'video', 'startScreenOptions', 'title'], value: escapeText(text) }),
  });
  const title = el('div', { className: 'line question' }, el('span'), titleField);
  if (!video.files?.length || replacing) {
    return el('div', { className: 'sheet' }, title, videoSource(replacing && (() => { replacing = false; render(); })));
  }

  const rows = points.map((point, i) => ({ point, i })).filter(({ point }) => point.action?.library && point.duration).sort((a, b) => a.point.duration.from - b.point.duration.from).map(({ point, i }) => {
    const kind = point.action.library.split(' ')[0].replace('H5P.', '');
    const params = point.action.params || {};
    const words = new DOMParser().parseFromString(params.question || params.text || params.taskDescription || '', 'text/html').body.textContent.trim();
    const time = clock(point.duration.from);
    const show = button({ className: 'jump', textContent: time, title: v.show }, () => {
      $('player').contentWindow.postMessage({ type: 'jump', time: Math.max(0, point.duration.from - 1.5) }, '*');
    });
    show.setAttribute('aria-label', `${v.show}: ${time}`);
    const name = kindName(kind) || point.libraryTitle || kind;
    const known = !!simpleEditors['H5P.' + kind];
    const open = button({ className: 'point' }, () => (known ? openPoint(i) : setMode('full')),
      el('strong', { textContent: words || v.untitled }), el('span', { textContent: known ? name : `${name}, ${t.full}` }));
    const remove = button({ className: 'icon' }, () => run(async () => {
      state = await call('/api/edits', [savePoints(pointsOf(state.content).filter((_, n) => n !== i))]);
      render();
      refreshPreview();
    }));
    return el('div', { className: 'line answer' }, show, open, iconButton(remove, 'remove', `${v.remove}: ${time}`));
  });

  const insert = (kind) => run(async () => {
    const part = await call('/api/part', { library: partLibrary(kind) });
    const all = [...pointsOf(state.content)];
    const time = inVideo(at);
    const later = all.findIndex((point) => point.duration?.from > time);
    const number = later < 0 ? all.length : later;
    all.splice(number, 0, newPoint(part, kindName(kind), time));
    state = await call('/api/edits', [savePoints(all)]);
    openPoint(number);
    document.querySelector('.sheet textarea')?.focus();
  });
  return el('div', { className: 'sheet' }, title,
    ...(rows.length ? [heading(v.points), ...rows] : []),
    heading(v.insert),
    el('div', { className: 'line insert' }, timeField(at, (time) => { at = time; }), el('div', {},
      el('p', { className: 'note', textContent: v.insertHint }),
      el('div', { className: 'kinds' }, ...pointKinds.filter(partLibrary).map((kind) => button({}, () => insert(kind), kindName(kind)))))),
    el('div', { className: 'line behaviour' }, el('span'), el('div', { className: 'links' },
      button({ className: 'all', textContent: v.replace }, () => { replacing = true; render(); }),
      button({ className: 'all', textContent: t.all }, () => setMode('full')))));
}

// Around the simple editor of the exercise at one point.
function pointEditor() {
  const v = t.video;
  const number = inside;
  const point = pointsOf(state.content)[number];
  const path = ['interactiveVideo', 'assets', 'interactions', number];
  const back = () => {
    document.activeElement?.blur(); // takes over the text
    run(() => { at = pointsOf(state.content)[number].duration.from; openPoint(null); });
  };
  const time = timeField(point.duration.from, (from) => {
    const length = point.duration.to - point.duration.from;
    editWhole({ path: [...path, 'duration'], value: { from, to: Math.round((from + length) * 10) / 10 } });
  });
  const sheet = simpleEditors[point.action.library.split(' ')[0]](point.action.params);
  sheet.prepend(el('div', { className: 'line pointbar' }, el('span'), el('div', {},
    button({}, back, icon('back'), v.back), el('label', {}, v.at, time))));
  const settings = sheet.querySelector('.behaviour h2');
  if (settings) {
    const must = el('input', { type: 'checkbox', checked: !!point.adaptivity?.requireCompletion });
    must.addEventListener('change', async () => {
      const now = pointsOf(state.content)[number];
      const edits = [{ path: [...path, 'adaptivity'], value: { ...now.adaptivity, requireCompletion: must.checked } }];
      // Without another try nobody would get past a wrong answer.
      if (must.checked) edits.push({ path: [...path, 'action', 'params', 'behaviour'], value: { ...now.action.params.behaviour, enableRetry: true } });
      await editWhole(...edits);
      render();
    });
    settings.after(el('label', { className: 'setting' }, v.must, must));
  }
  return sheet;
}

// A text that is shown at one point of the video.
function noteText(content) {
  const value = plainLines(content.text);
  return el('div', { className: 'sheet' }, el('div', { className: 'line question' }, el('span'),
    value === null ? lockedText(content.text) : plainField({
      value, name: t.video.noteText, lines: true, save: (text) => edit({ path: ['text'], value: toParagraphs(text) }),
    })));
}
