'use strict';
// The simple editor for presentations: a list of slides. On a slide, texts and
// pictures are edited in place, and questions open in their own simple editor.

let slide = null; // number of the slide that is open, null: the list

const isPresentation = () => !!state.library?.startsWith('H5P.CoursePresentation ');
const slidesOf = (content) => content.presentation?.slides || [];
const slideKinds = ['Text', 'Image', 'MultiChoice', 'TrueFalse', 'Blanks', 'DragText', 'MarkTheWords'];
const slideLibrary = (kind) => (mainKind() === 'DocumentationTool' ? innerPart(kind) : partLibrary(kind === 'Text' ? 'AdvancedText' : kind));
const slideKindName = (kind) => ({ AdvancedText: t.slides.text, Text: t.slides.text, Image: t.slides.picture, TextInputField: t.paths.field })[kind] || texts.types[kind]?.[0];
const elementKind = (element) => (element.action?.library || '').split(' ')[0].replace('H5P.', '');
// What an exercise asks or says. In some types these fields hold something else.
const wordsOf = (params) => [params?.question, params?.text, params?.taskDescription, params?.title, params?.choices?.[0]?.question, params?.panels?.[0]?.title,
  params?.intro, params?.dialogs?.[0]?.text, params?.timeline?.headline].filter((html) => typeof html === 'string')
  .map((html) => new DOMParser().parseFromString(html, 'text/html').body.textContent.trim()).find(Boolean) || '';

function openSlide(number) {
  slide = number;
  inside = null;
  if (number !== null) at = number;
  render();
  refreshPreview();
}

// Text with one line for each paragraph, list item or heading, or null if
// there is other formatting. Bold words stand between two stars on each side.
// Inside formulas stars are only stars.
const marker = /^\s*([-•*]|##?|1[.)])\s/;
const formulaText = /\\\(.*?\\\)|\$\$.*?\$\$/g;
const maskFormulas = (text) => text.replace(formulaText, (formula) => '.'.repeat(formula.length));
function inlineText(node) {
  if (node.attributes.length) return null;
  let text = '';
  const bold = [];
  const flat = (part) => part.replace(/\s*\n\s*/g, ' ');
  for (const n of node.childNodes) {
    if (n.nodeType === Node.TEXT_NODE) text += n.data;
    else if (n.nodeName === 'STRONG' && !n.attributes.length && !n.children.length && n.textContent.trim() && !maskFormulas(n.textContent).includes('*')) {
      text += `**${n.textContent}**`;
      bold.push(flat(n.textContent));
    } else return null;
  }
  text = flat(text).trim();
  // Stars in the text must not be read as bold words later.
  const read = inlineNodes(text).filter((part) => typeof part !== 'string').map((part) => part.textContent);
  return JSON.stringify(read) === JSON.stringify(bold) ? text : null;
}
function inlineNodes(text) {
  const nodes = [];
  let done = 0;
  for (const found of maskFormulas(text).matchAll(/\*\*(?!\s*\*)[^*]+\*\*/g)) {
    const end = found.index + found[0].length;
    if (found.index > done) nodes.push(text.slice(done, found.index));
    nodes.push(el('strong', { textContent: text.slice(found.index + 2, end - 2) }));
    done = end;
  }
  if (done < text.length) nodes.push(text.slice(done));
  return nodes;
}

function slideLines(html) {
  const body = new DOMParser().parseFromString(html || '', 'text/html').body;
  const lines = [];
  let last;
  for (const node of body.childNodes) {
    if (node.nodeType === Node.TEXT_NODE && !node.data.trim()) continue;
    if (node.nodeType !== Node.ELEMENT_NODE) return null;
    if (/^(P|DIV)$/.test(node.tagName)) {
      const text = inlineText(node);
      if (text === null || marker.test(text)) return null; // would become a list
      lines.push(text);
    } else if (/^[UO]L$/.test(node.tagName) && !node.attributes.length && last !== node.tagName) {
      const items = [...node.children].map((li) => (li.tagName === 'LI' ? inlineText(li) : null));
      if (items.includes(null)) return null;
      lines.push(...items.map((text, i) => (node.tagName === 'UL' ? '- ' : `${i + 1}. `) + text));
    } else if (/^H[23]$/.test(node.tagName) && !node.attributes.length && !node.children.length) {
      lines.push((node.tagName === 'H2' ? '# ' : '## ') + node.textContent.trim());
    } else return null;
    last = node.tagName;
  }
  return lines.join('\n');
}

function slideHTML(text) {
  let html = '';
  let list = null;
  const close = () => {
    if (list) html += list.outerHTML + '\n';
    list = null;
  };
  for (const line of text.trimEnd().split('\n')) {
    const item = line.match(/^\s*[-•*]\s+(.*)/);
    const number = line.match(/^\s*(\d+)[.)]\s+(.*)/);
    // "3. Oktober" is no list, so numbers have to start at one.
    const numbered = number && (Number(number[1]) === 1 || (list?.tagName === 'OL' && Number(number[1]) === list.children.length + 1));
    if (item || numbered) {
      const tag = item ? 'UL' : 'OL';
      if (list?.tagName !== tag) close();
      list ??= el(tag);
      list.append(el('li', {}, ...inlineNodes(item ? item[1] : number[2])));
      continue;
    }
    close();
    const top = line.match(/^\s*(##?)\s+(.*)/);
    html += (top ? el(top[1] === '#' ? 'h2' : 'h3', { textContent: top[2].trim() }) : el('p', {}, ...inlineNodes(line.trim() || '\u00a0'))).outerHTML + '\n';
  }
  close();
  return html;
}

// The heading keeps its look, for example when it is centred.
function headingNode(element) {
  if (elementKind(element) !== 'AdvancedText') return null;
  const body = new DOMParser().parseFromString(element.action.params?.text || '', 'text/html').body;
  const nodes = [...body.childNodes].filter((n) => n.nodeType !== Node.TEXT_NODE || n.data.trim());
  return nodes.length === 1 && /^H[1-4]$/.test(nodes[0].tagName) && !nodes[0].children.length ? nodes[0] : null;
}

// Where everything goes, in percent: the heading at the top, below it one thing
// in full width or two in each row.
function arrange(elements) {
  const top = elements.findIndex(headingNode);
  const rest = elements.filter((_, i) => i !== top);
  const from = top < 0 ? 6 : 22;
  const rows = Math.ceil(rest.length / 2);
  const height = (94 - from - 3 * (rows - 1)) / rows;
  const round = (box) => Object.fromEntries(Object.entries(box).map(([key, n]) => [key, Math.round(n * 1000) / 1000]));
  return elements.map((element, i) => {
    if (i === top) return rest.length ? { x: 4, y: 6, width: 92, height: 14 } : { x: 8, y: 40, width: 84, height: 20 };
    const n = rest.indexOf(element);
    const box = rest.length === 1 ? { x: 4, y: from, width: 92, height }
      : { x: n % 2 ? 51.5 : 4, y: from + Math.floor(n / 2) * (height + 3), width: 44.5, height };
    const file = elementKind(element) === 'Image' && element.action.params?.file;
    if (!file?.width) return round(box);
    // A picture keeps its shape. Slides are about twice as wide as high.
    const shape = file.width / file.height / slideShape;
    const width = Math.min(box.width, box.height * shape);
    return round({ x: box.x + (box.width - width) / 2, y: box.y, width, height: width / shape });
  });
}
const slideShape = 2;

const boxOf = ({ x, y, width, height }) => ({ x, y, width, height });
const isArranged = (elements) => arrange(elements).every((box, i) => Object.keys(box).every((key) => Math.abs(box[key] - elements[i][key]) < 0.1));
const arranged = (elements) => arrange(elements).map((box, i) => ({ ...elements[i], ...box }));

// On a slide that somebody laid out by hand, new things go where there is room.
function freeBox(elements) {
  const taken = elements.map(boxOf);
  for (const [width, height] of [[92, 60], [44, 60], [92, 30], [44, 40], [30, 30], [20, 20]]) {
    for (let y = 4; y + height <= 96; y += 4) {
      for (let x = 4; x + width <= 96; x += 4) {
        if (!taken.some((b) => x < b.x + b.width && b.x < x + width && y < b.y + b.height && b.y < y + height)) return { x, y, width, height };
      }
    }
  }
  return { x: 28, y: 28, width: 44, height: 44 };
}

const newElement = (part, name) => ({
  x: 4, y: 6, width: 40, height: 40,
  action: newPart(part, name),
  alwaysDisplayComments: false, backgroundOpacity: 0, displayAsButton: false, buttonSize: 'big',
  goToSlideType: 'specified', invisible: false, solution: '',
});
const newSlide = (elements = []) => ({ elements, keywords: [], slideBackgroundSelector: {} });
const headingHTML = (text) => toHTML(text, 'h2');
const textElement = async (html) => {
  const part = await call('/api/part', { library: slideLibrary('Text') });
  part.params.text = html;
  return newElement(part, t.slides.text);
};

const slideEdit = (number, elements) => {
  const old = slidesOf(state.content)[number];
  return old.elements ? { path: ['presentation', 'slides', number, 'elements'], value: elements }
    : { path: ['presentation', 'slides', number], value: { ...old, elements } };
};

// change gets the elements and returns the new ones.
async function changeElements(change) {
  const before = pointsOf(state.content);
  const tidy = isArranged(before);
  const after = await change([...before]);
  state = await call('/api/edits', [slideEdit(slide, tidy ? arranged(after) : after)]);
  render();
  refreshPreview();
}

// A new presentation has one slide with the title.
const newPresentation = (slides) => [
  { path: ['presentation', 'slides'], value: slides },
  { path: ['presentation', 'keywordListEnabled'], value: false },
  { path: ['presentation', 'globalBackgroundSelector'], value: { fillGlobalBackground: '#ffffff' } },
];
const titleSlide = async (title) => newSlide(arranged([await textElement(headingHTML(title).replace('<h2>', '<h2 style="font-size:2.6em">'))]));
const startSlides = async (title) => newPresentation([await titleSlide(title)]);

// Links on slides name the number of another slide.
const relink = (slides, moved) => slides.map((one) => (!one.elements?.some((e) => e.goToSlide) ? one : {
  ...one, elements: one.elements.map((e) => (e.goToSlide ? { ...e, goToSlide: moved(Number(e.goToSlide) - 1) + 1 } : e)),
}));

const changeSlides = (order, focus) => run(async () => {
  const old = slidesOf(state.content);
  const moved = (n) => { const now = order.indexOf(n); return now < 0 ? Math.min(n, order.length - 1) : now; };
  state = await call('/api/edits', [{ path: ['presentation', 'slides'], value: relink(order.map((n) => old[n]), moved) }]);
  at = focus;
  render();
  refreshPreview();
  document.querySelectorAll('.answer .point')[focus]?.focus();
});

const tools = (...buttons) => el('div', { className: 'tools' }, ...buttons);

function presentation(content) {
  if (slide !== null) return slideEditor(slidesOf(content)[slide]);
  const s = t.slides;
  const slides = slidesOf(content);
  const numbers = slides.map((_, i) => i);
  const rows = slides.map((one, i) => {
    const elements = (one.elements || []).filter((e) => e.action?.library);
    const top = elements.find(headingNode);
    const words = [...(top ? [top] : []), ...elements].map((e) => wordsOf(e.action.params)).find(Boolean) || (elements.length ? '' : s.empty);
    const kinds = [...new Set(elements.filter((e) => e !== top).map((e) => slideKindName(elementKind(e)) || e.action.metadata?.contentType || elementKind(e)))];
    const name = s.count.replace('{number}', i + 1).replace('{total}', slides.length);
    const open = button({ className: 'point' }, () => openSlide(i),
      el('strong', { textContent: words || kinds.join(', ') }), el('span', { textContent: words ? kinds.join(', ') : '' }));
    open.setAttribute('aria-label', `${name}: ${words || kinds.join(', ')}`);
    const swap = (other) => { const order = [...numbers]; [order[i], order[other]] = [order[other], order[i]]; return changeSlides(order, other); };
    return el('div', { className: 'line answer' }, el('span', { className: 'number', textContent: i + 1 }), open, tools(
      iconButton(button({ className: 'icon', disabled: i === 0 }, () => swap(i - 1)), 'up', `${s.up}: ${i + 1}`),
      iconButton(button({ className: 'icon', disabled: i + 1 === slides.length }, () => swap(i + 1)), 'more', `${s.down}: ${i + 1}`),
      iconButton(button({ className: 'icon', disabled: slides.length < 2 }, () => changeSlides(numbers.filter((n) => n !== i), Math.max(0, i - 1))), 'remove', `${s.remove}: ${i + 1}`)));
  });
  const add = () => run(async () => {
    const number = slidesOf(state.content).length;
    state = await call('/api/edits', [{ path: ['presentation', 'slides'], value: [...slidesOf(state.content), newSlide()] }]);
    openSlide(number);
    document.querySelector('.question textarea')?.focus();
  });
  return el('div', { className: 'sheet slides' }, heading(s.all), ...rows,
    el('div', { className: 'line add' }, button({}, add, icon('add'), el('span', { textContent: s.add }))),
    el('div', { className: 'line behaviour' }, el('span'), el('div', { className: 'links' },
      button({ className: 'all', textContent: t.all }, () => setMode('full')))));
}

// The heading is a field of its own. It comes and goes with its text.
function headingLine(elements) {
  const number = elements.findIndex(headingNode);
  if (number < 0 && !isArranged(elements)) return [];
  const node = number < 0 ? null : headingNode(elements[number]);
  return [el('div', { className: 'line question' }, el('span'), plainField({
    value: node?.textContent.trim() || '', name: t.slides.heading, enter: () => {},
    save: (text) => {
      const value = text.replace(/\s*\n\s*/g, ' ').trim();
      if (node && value) {
        node.textContent = value;
        editWhole({ path: [...listPath(), number, 'action', 'params', 'text'], value: node.outerHTML + '\n' });
      } else if (node || value) {
        const open = slide;
        run(async () => {
          if (slide === open) await changeElements(async (all) => (node ? all.filter((_, i) => i !== number) : [await textElement(headingHTML(value)), ...all]));
        });
      }
    },
  }))];
}

function slideEditor(one) {
  const s = t.slides;
  const elements = one.elements || [];
  const total = slidesOf(state.content).length;
  const go = (number) => { document.activeElement?.blur(); run(() => openSlide(number)); };
  const top = elements.findIndex(headingNode);
  const orderly = isArranged(elements);
  const others = elements.map((element, i) => ({ element, i })).filter(({ element, i }) => i !== top && element.action?.library);
  const rows = others.map(({ element, i }, n) => {
    const kind = elementKind(element);
    const path = [...listPath(), i, 'action', 'params'];
    const name = slideKindName(kind) || element.action.metadata?.contentType || kind;
    const body = partBody(element.action, path, i, (file) => changeElements((all) => all.with(i, { ...all[i], action: { ...all[i].action, params: { ...all[i].action.params, file } } })));
    const remove = button({ className: 'icon' }, () => run(() => changeElements((all) => all.filter((_, m) => m !== i))));
    const up = button({ className: 'icon', disabled: n === 0 }, () => run(() => changeElements((all) => {
      const before = others[n - 1].i;
      return all.with(before, all[i]).with(i, all[before]);
    })));
    return el('div', { className: 'line answer' }, el('span'), body,
      tools(...(orderly ? [iconButton(up, 'up', `${s.up}: ${name}`)] : []), iconButton(remove, 'remove', `${s.take}: ${name}`)));
  });

  const insert = (kind) => run(async () => {
    const library = slideLibrary(kind);
    const file = kind === 'Image' ? await pickPicture() : null;
    if (kind === 'Image' && !file) return; // cancelled
    const part = await call('/api/part', { library });
    if (file) Object.assign(part.params, pictureParams(file));
    if (kind === 'Text') part.params.text = '';
    const number = pointsOf(state.content).length;
    await changeElements((all) => [...all, { ...newElement(part, slideKindName(kind)), ...freeBox(all) }]);
    if (kind !== 'Text' && kind !== 'Image') openPoint(number);
    const fields = document.querySelectorAll(sheetFields);
    (kind === 'Text' || kind === 'Image' ? fields[fields.length - 1] : fields[0])?.focus();
  });
  const step = (name, label, number) => iconButton(button({ className: 'icon', disabled: number < 0 || number >= total }, () => go(number)), name, label);
  return el('div', { className: 'sheet slides' },
    el('div', { className: 'line pointbar' }, el('span'), el('div', {},
      button({}, () => go(null), icon('back'), s.back),
      el('div', { className: 'steps' }, step('back', s.previous, slide - 1), el('span', { textContent: s.count.replace('{number}', slide + 1).replace('{total}', total) }), step('next', s.next, slide + 1)))),
    ...headingLine(elements), ...rows,
    heading(s.insert),
    takes(el('div', { className: 'line insert' }, el('span'), el('div', { className: 'kinds' },
      ...slideKinds.filter(slideLibrary).map((kind) => button({}, () => insert(kind), slideKindName(kind))))), 'image', async (files) => {
      for (const file of files) {
        const part = await call('/api/part', { library: slideLibrary('Image') });
        Object.assign(part.params, pictureParams(file));
        await changeElements((all) => [...all, { ...newElement(part, slideKindName('Image')), ...freeBox(all) }]);
      }
    }),
    el('div', { className: 'line behaviour' }, el('span'), el('div', { className: 'links' },
      button({ className: 'all', textContent: s.place }, () => setMode('full')))));
}
