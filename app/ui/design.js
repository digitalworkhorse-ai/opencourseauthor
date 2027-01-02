'use strict';
// The look of the company. It counts for the preview and for saved web pages.

let look = { list: [], design: {}, files: {} }; // see writeDesigns in design.go

const loadDesigns = async () => { look = await call('/api/design'); };

const fontNames = ['Open Sans', 'Arial', 'Verdana', 'Tahoma', 'Trebuchet MS', 'Georgia', 'Times New Roman'];

const lookTemplates = {
  forest: { color: '#1f6b45', second: '#d9a23b', background: '#dfe9e1', header: 'color', font: 'Open Sans' },
  sea: { color: '#0b5c8a', second: '#2ba6a0', background: '#d8e9f1', header: 'plain', corners: 'round', font: 'Verdana' },
  sun: { color: '#b4480f', second: '#f2b134', background: '#ffe9a8', header: 'color', corners: 'round', font: 'Trebuchet MS' },
  berry: { color: '#8a1c4a', second: '#5b4b8a', background: '#efdbe4', header: 'plain', heading: 'Georgia' },
  slate: { color: '#2c3a47', second: '#7d8f9c', background: '#d9dee2', header: 'color', corners: 'square', font: 'Arial' },
  board: { color: '#1d4d3a', second: '#e0c65a', background: '#24382f', header: 'plain', heading: 'Georgia' },
};

// An exercise in small, in the colors of the design.
function lookPicture({ color, second, background, corners, header }) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('viewBox', '0 0 124 82');
  svg.setAttribute('aria-hidden', 'true');
  const main = color || '#006fbf';
  const round = { square: 0, round: 5 }[corners] ?? 2;
  const part = (x, y, width, height, fill, rx = round) => {
    const rect = document.createElementNS(svg.namespaceURI, 'rect');
    for (const [name, value] of Object.entries({ x, y, width, height, rx })) rect.setAttribute(name, value);
    rect.style.fill = fill;
    svg.append(rect);
  };
  const tint = `color-mix(in srgb, ${second || main} 30%, #fff)`;
  part(0, 0, 124, 82, background || '#fff', 0);
  if (header === 'color') part(10, 7, 104, 11, main);
  if (header === 'plain') part(10, 16, 104, 1.5, main, 0);
  part(10, 23, 104, 52, '#fff');
  part(17, 29, 52, 4, '#26302c', 0);
  part(17, 38, 90, 8, tint);
  part(17, 49, 90, 8, tint);
  part(17, 62, 30, 8, main);
  return svg;
}

// The strongest colors of a picture. White, grey and black do not count.
async function colorsOf(address) {
  const image = new Image();
  image.src = address;
  await image.decode();
  const canvas = el('canvas', { width: 80, height: 80 });
  const context = canvas.getContext('2d', { willReadFrequently: true });
  context.drawImage(image, 0, 0, 80, 80);
  const { data } = context.getImageData(0, 0, 80, 80);
  const groups = new Map();
  for (let i = 0; i < data.length; i += 4) {
    const [r, g, b, a] = data.slice(i, i + 4);
    const most = Math.max(r, g, b);
    const range = most - Math.min(r, g, b);
    if (a < 200 || range < 40) continue;
    const hue = most === r ? ((g - b) / range + 6) % 6 : most === g ? (b - r) / range + 2 : (r - g) / range + 4;
    const key = Math.round(hue * 2) % 12;
    const group = groups.get(key) || { count: 0, sum: [0, 0, 0] };
    group.count += 1;
    [r, g, b].forEach((value, n) => { group.sum[n] += value; });
    groups.set(key, group);
  }
  return [...groups.values()].sort((a, b) => b.count - a.count).slice(0, 2)
    .map(({ count, sum }) => '#' + sum.map((value) => Math.round(value / count).toString(16).padStart(2, '0')).join(''));
}

const askDesign = (path, body) => run(async () => {
  try {
    look = await call(path, body);
    refreshPreview();
  } finally {
    const top = $('work').scrollTop;
    render();
    $('work').scrollTop = top;
  }
});
const changeDesign = (next, more = {}) => askDesign('/api/design', { action: 'change', id: look.design.id, design: { ...look.design, ...next }, ...more });

function designPage() {
  const d = t.design;
  const { design, files } = look;
  const card = (name, colors, pressed, onClick) => {
    const node = button({ className: 'look' }, onClick, lookPicture(colors), el('span', { textContent: name }));
    if (pressed !== undefined) node.setAttribute('aria-pressed', pressed);
    return node;
  };
  const group = (title, ...content) => el('div', { className: 'line group' }, el('span'), el('div', {}, el('h2', { textContent: title }), ...content));
  const option = (label, ...fields) => el('div', { className: 'option' }, el('span', { textContent: label }), el('div', {}, ...fields));

  const colorField = (key, label, note) => {
    const picker = el('input', { type: 'color', value: design[key] || (key === 'background' ? '#ffffff' : '#006fbf') });
    picker.setAttribute('aria-label', label);
    picker.addEventListener('change', () => changeDesign({ [key]: picker.value }));
    const code = el('input', { type: 'text', value: design[key], placeholder: d.none, spellcheck: false });
    code.setAttribute('aria-label', `${label}: ${d.code}`);
    code.addEventListener('change', () => {
      const color = code.value.trim().replace(/^#?/, '#').toLowerCase();
      if (color === '#') changeDesign({ [key]: '' });
      else if (/^#[0-9a-f]{6}$/.test(color)) changeDesign({ [key]: color });
      else showError(d.badColor);
    });
    return option(label, picker, code, ...(design[key] ? [iconButton(button({ className: 'icon' }, () => changeDesign({ [key]: '' })), 'remove', d.reset)] : []),
      ...(note ? [el('span', { className: 'note', textContent: note })] : []));
  };
  const fontField = (key, label, standard) => {
    const item = (value, text) => el('option', { value, textContent: text, selected: value === design[key] });
    const select = el('select', {}, item('', standard), ...fontNames.map((name) => item(name, name)),
      ...(files[key] ? [item('own', files[key])] : []), item('pick', d.ownFont));
    select.setAttribute('aria-label', label);
    select.addEventListener('change', () => (select.value === 'pick' ? askDesign('/api/design/pick', { kind: key }) : changeDesign({ [key]: select.value })));
    return option(label, select);
  };
  const choice = (key, label, names, values) => {
    const row = el('div', { className: 'switcher', role: 'group' }, ...values.map((value) => {
      const node = button({ textContent: names[value] }, () => changeDesign({ [key]: value === 'none' ? '' : value }));
      node.setAttribute('aria-pressed', design[key] === (value === 'none' ? '' : value));
      return node;
    }));
    row.setAttribute('aria-label', label);
    return option(label, row);
  };
  const line = (key, label) => {
    const field = el('input', { type: 'text', className: 'long', value: design[key], maxLength: 200 });
    field.setAttribute('aria-label', label);
    field.addEventListener('change', () => changeDesign({ [key]: field.value.trim() }));
    return option(label, field);
  };

  const page = el('div', { className: 'sheet designing' },
    el('div', { className: 'line' }, el('span'), el('div', { className: 'start' }, el('h2', { textContent: d.title }), el('p', { textContent: d.about }))),
    group(d.yours, el('div', { className: 'looks' },
      card(d.without, {}, !design.id, () => askDesign('/api/design', { action: 'use', id: '' })),
      ...look.list.map((one) => card(one.name || d.title, one, one.id === design.id, () => askDesign('/api/design', { action: 'use', id: one.id })))),
    ...(design.id ? [line('name', d.name)] : []),
    el('div', { className: 'links' },
      ...(design.id ? [button({ className: 'all', textContent: d.share, title: d.shareAbout }, shareDesign)] : []),
      button({ className: 'all', textContent: d.read, title: d.readAbout }, () => { tell(''); askDesign('/api/design/import', {}); }),
      ...(design.id ? [button({ className: 'all', textContent: d.remove }, confirmRemoval)] : []))));
  if (design.id) {
    const fromLogo = button({ textContent: d.fromLogo }, () => run(async () => {
      const [color, second = ''] = await colorsOf(files.picture);
      if (!color) throw new Error(d.greyLogo);
      // The background is a light tone of the same color.
      const background = '#' + [1, 3, 5].map((at) => Math.round(255 - (255 - parseInt(color.slice(at, at + 2), 16)) * 0.12).toString(16).padStart(2, '0')).join('');
      changeDesign({ color, second, background });
    }));
    page.append(
      group(d.top, option(d.logo, ...(files.logo ? [el('img', { src: files.picture, alt: files.logo }),
        iconButton(button({ className: 'icon' }, () => changeDesign({}, { removeLogo: true })), 'remove', d.removeLogo)] : []),
      button({ textContent: d.pick }, () => askDesign('/api/design/pick', { kind: 'logo' })), ...(files.logo ? [fromLogo] : [])),
      choice('header', d.header, d.headers, ['none', 'plain', 'color']), choice('place', d.place, d.places, ['none', 'center', 'right']), line('footer', d.footer)),
      group(d.colors, colorField('color', d.color, files.readable !== design.color && d.darker.replace('{color}', files.readable)),
        colorField('second', d.second), colorField('background', d.background)),
      group(d.shapes, fontField('heading', d.heading, d.sameFont), fontField('font', d.font, d.standard), choice('corners', d.corner, d.corners, ['square', 'none', 'round'])));
  }
  page.append(
    group(d.templates, el('div', { className: 'looks' }, ...Object.entries(lookTemplates).map(([key, colors]) => card(d.names[key], colors, undefined, () => {
      $('work').scrollTop = 0;
      askDesign('/api/design', { action: 'add', design: { ...colors, name: d.names[key] } });
    })))),
    el('div', { className: 'line ending' }, el('span'), el('p', { className: 'note', textContent: d.moodle })));
  return page;
}

const shareDesign = () => run(async () => {
  document.activeElement?.blur(); // takes over the field in use
  const { file } = await call('/api/design/export', {});
  tell(file && t.design.shared.replace('{file}', file));
});

function confirmRemoval() {
  const d = t.design;
  const dialog = el('dialog', {}, el('h2', { textContent: d.remove }), el('p', { textContent: d.removeText.replace('{name}', look.design.name || d.title) }),
    el('div', { className: 'buttons end' }, button({ className: 'primary', textContent: d.remove }, () => {
      dialog.close();
      askDesign('/api/design', { action: 'remove', id: look.design.id });
    }), button({ textContent: t.cancel }, () => dialog.close())));
  dialog.addEventListener('close', () => dialog.remove());
  document.body.append(dialog);
  dialog.showModal();
}

const tell = (text) => { $('notice').textContent = text; $('notice').hidden = !text; };

// Also called by the menu of the program.
const exportAs = (address, saving, done) => {
  if (!state.open || choosing) return;
  leaveSettings();
  document.activeElement?.blur(); // takes over the field in use
  run(async () => {
    if (mode === 'full') await collect(false);
    tell(saving);
    try {
      const { saved, file, youtube, packed } = await call(address, {});
      tell(saved ? done(file, youtube, packed) : '');
    } catch (error) {
      tell('');
      throw error;
    }
  });
};
const savePage = () => exportAs('/api/page', t.savingPage, (file, youtube, packed) => (packed ? t.savedPacked : t.savedPage).replace('{file}', file) + (youtube ? ' ' + t.pageYouTube : ''));
const saveScorm = () => exportAs('/api/scorm', t.savingScorm, (file) => t.savedScorm.replace('{file}', file));
const saveScorm2004 = () => exportAs('/api/scorm2004', t.savingScorm, (file) => t.savedScorm.replace('{file}', file));
Object.assign(window, { savePage, saveScorm });
