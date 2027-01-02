'use strict';
// A text field that shows headings, bold words and lists as they will look.
// It keeps the text in blocks and draws them itself, so the page never holds
// HTML from somewhere else. What it saves are the lines that slideHTML takes,
// see slides.js.
//
// A block is { type: 'p' | 'h2' | 'h3' | 'ul' | 'ol', text, bold: [true, …] },
// ul and ol being one item of a list. A position counts the characters of all
// blocks, with one for each new line, like in a textarea.

const newBlock = (type = 'p', text = '', bold = false) => ({ type, text, bold: Array(text.length).fill(bold) });
const cut = (block, from, to = block.text.length) => ({ type: block.type, text: block.text.slice(from, to), bold: block.bold.slice(from, to) });
const mergeBlocks = (a, b) => ({ type: a.type, text: a.text + b.text, bold: [...a.bold, ...b.bold] });
const isHeading = (block) => block.type === 'h2' || block.type === 'h3';
const isList = (block) => block.type === 'ul' || block.type === 'ol';

// Keeps only what can be saved: headings are never bold, a star cannot be bold
// outside of a formula, and a formula is bold as a whole or not at all.
function tidy(block) {
  if (isHeading(block)) block.bold.fill(false);
  const mask = maskFormulas(block.text);
  for (let i = 0; i < mask.length; i++) if (mask[i] === '*') block.bold[i] = false;
  for (const found of block.text.matchAll(formulaText)) {
    const end = found.index + found[0].length;
    block.bold.fill(block.bold.slice(found.index, end).every(Boolean), found.index, end);
  }
  return block;
}

function richLines(blocks) {
  let number = 0;
  const lines = blocks.map((block) => {
    number = block.type === 'ol' ? number + 1 : 0;
    if (isHeading(block)) return block.text.trim() ? `${block.type === 'h2' ? '#' : '##'} ${block.text.trim()}` : '';
    let text = '';
    for (let from = 0, to = 1; from < block.text.length; from = to++) {
      while (to < block.text.length && block.bold[to] === block.bold[from]) to++;
      const part = block.text.slice(from, to);
      text += block.bold[from] && part.trim() ? `**${part}**` : part;
    }
    return ({ ul: '- ', ol: `${number}. ` }[block.type] || '') + text.trim();
  });
  // An empty item at the end would be read as a dash or a number.
  while (lines.length && /^(- |\d+\. )?\s*$/.test(lines.at(-1))) lines.pop();
  return lines.join('\n');
}

// Turns "**words**" into bold words, except in formulas.
function boldStars(block) {
  if (isHeading(block)) return block;
  for (const found of [...maskFormulas(block.text).matchAll(/\*\*(?!\s*\*)[^*]+\*\*/g)].reverse()) {
    const end = found.index + found[0].length;
    const inner = cut(block, found.index + 2, end - 2);
    inner.bold.fill(true);
    Object.assign(block, mergeBlocks(mergeBlocks(cut(block, 0, found.index), inner), cut(block, end)));
  }
  return block;
}

// The marker at the start of a line, as slideHTML reads it. A numbered list
// starts at one, so that "3. Oktober" stays as it is. Only pasted Markdown has
// more than two levels of headings.
function marked(line, before, pasted) {
  const found = line.match(/^\s*(?:(#{1,6})|([-•*])|(\d+)[.)])\s+/);
  if (!found || (found[1]?.length > 2 && !pasted)) return null;
  const [marker, hashes, bullet, number] = found;
  if (number && Number(number) !== 1 && !(before?.type === 'ol' && Number(number) === before.number + 1)) return null;
  return { length: marker.length, type: hashes ? (hashes.length === 1 ? 'h2' : 'h3') : bullet ? 'ul' : 'ol', number: Number(number) };
}

// Lines of plain text or Markdown as blocks. Also reads what richLines wrote.
function lineBlocks(text, pasted) {
  let before = null;
  return text.split(/\r\n?|\n/).map((line) => {
    const found = marked(line, before, pasted);
    before = found;
    const block = newBlock(found?.type, found ? line.slice(found.length) : line);
    if (pasted && isHeading(block)) Object.assign(block, newBlock(block.type, block.text.replace(/\*\*/g, '')));
    return tidy(boldStars(block));
  });
}

// HTML from the clipboard: headings, bold words and lists stay, of everything
// else only the text. The document of DOMParser runs and loads nothing.
function htmlBlocks(html) {
  const blocks = [];
  let block = null;
  const end = (keepEmpty) => {
    if (block) {
      const from = block.text.length - block.text.trimStart().length;
      const trimmed = cut(block, from, Math.max(from, block.text.trimEnd().length));
      if (trimmed.text || keepEmpty) blocks.push(trimmed);
    }
    block = null;
  };
  const add = (text, bold) => {
    block ??= newBlock();
    if (!block.text || block.text.endsWith(' ')) text = text.replace(/^ +/, '');
    block.text += text;
    block.bold.push(...Array(text.length).fill(bold));
  };
  const walk = (node, bold, type, list, row) => {
    if (node.nodeType === Node.TEXT_NODE) {
      const text = node.data.replace(/[ \t\r\n\f]+/g, ' ').replace(/\u00a0/g, ' ');
      if (text.trim() || block) add(text, bold);
      return;
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return;
    const tag = node.tagName.toUpperCase();
    const style = node.getAttribute('style') || '';
    if (/^(SCRIPT|STYLE|HEAD|TITLE|TEMPLATE|NOSCRIPT|IFRAME|OBJECT|SVG|IMG|SELECT|TEXTAREA)$/.test(tag)
      || /mso-list:\s*ignore|display:\s*none/i.test(style)) return;
    if (tag === 'BR') { // a break with nothing before it is an empty line
      block ??= newBlock(type || 'p');
      const next = block.type;
      end(true);
      block = newBlock(next);
      return;
    }
    const weight = node.style?.fontWeight;
    if (weight) bold = weight === 'bold' || weight === 'bolder' || Number(weight) >= 600;
    else if (tag === 'B' || tag === 'STRONG') bold = true;
    if (tag === 'UL' || tag === 'OL') list = tag.toLowerCase();
    // Word writes lists as paragraphs, with the bullet or number in front.
    const word = /mso-list:/i.test(style) && /^(P|H[1-6])$/.test(tag);
    let own = null;
    if (/^H[1-6]$/.test(tag)) own = Number(tag[1]) < 3 ? 'h2' : 'h3';
    else if (tag === 'LI') own = list || 'ul';
    else if (word) {
      const sign = [...node.querySelectorAll('[style]')].find((one) => /mso-list:\s*ignore/i.test(one.getAttribute('style')))?.textContent.trim() || '';
      own = /^\(?(\d+|[a-z]|[ivx]+)[.)]/i.test(sign) ? 'ol' : 'ul';
    }
    const starts = !row && (own || /^(P|DIV|UL|OL|TABLE|TR|BLOCKQUOTE|PRE|SECTION|ARTICLE|HEADER|FOOTER|NAV|ASIDE|MAIN|FIGURE|FIGCAPTION|CAPTION|DL|DT|DD|HR|ADDRESS)$/.test(tag));
    if (starts) {
      // A paragraph in a list item or table cell goes on in its line.
      if (!(block && !block.text && !own)) end();
      if (own) { block = newBlock(own); type = own; } else if (!block) block = type ? newBlock(type) : null;
    }
    if (tag === 'TD' || tag === 'TH') { if (block?.text && !block.text.endsWith(' ')) add(' ', false); }
    for (const child of node.childNodes) walk(child, bold, type, list, row || tag === 'TD' || tag === 'TH');
    // Empty paragraphs of a document are empty lines.
    if (starts) end(tag === 'P' && /\u00a0/.test(node.textContent));
  };
  walk(new DOMParser().parseFromString(html, 'text/html').body, false, null, null);
  end();
  while (blocks.length && !blocks.at(-1).text) blocks.pop();
  while (blocks.length && !blocks[0].text) blocks.shift();
  let before = null; // a numbered list goes on from line to line, as in lineBlocks
  return blocks.map((one) => {
    const found = one.type === 'p' && marked(one.text, before, true);
    before = found || null;
    return tidy(boldStars(found ? { ...cut(one, found.length), type: found.type } : one));
  });
}

// The blocks in the field and the positions of the given places in it. Also
// copes with what the browser makes of the field, for example after an input
// method.
function readField(root, places = []) {
  const blocks = [];
  let block = null;
  let before = 0; // characters before this block
  // A place between blocks or list items is at the start of the next one.
  const inner = places.map(([node, offset]) => {
    while (node === root || /^(UL|OL)$/.test(node.nodeName)) {
      const next = node.childNodes[offset];
      if (!next && !node.lastChild) break;
      [node, offset] = next ? [next, 0] : [node.lastChild, node.lastChild.childNodes.length || node.lastChild.length || 0];
    }
    return [node, offset];
  });
  const positions = places.map(() => null);
  const open = (type) => {
    if (blocks.length) before += blocks.at(-1).text.length + 1;
    block = newBlock(type);
    blocks.push(block);
  };
  const mark = (node, offset) => inner.forEach(([at, place], i) => {
    if (at === node && (offset === null || place === offset)) positions[i] ??= before + (block?.text.length || 0) + (offset === null ? place : 0);
  });
  const walk = (node, bold, list) => {
    if (node.nodeType === Node.TEXT_NODE) {
      if (!block) open('p');
      mark(node, null);
      block.text += node.data.replace(/\n/g, ' ');
      block.bold.push(...Array(node.data.length).fill(bold));
      return;
    }
    const tag = node.nodeName;
    if (tag === 'UL' || tag === 'OL') list = tag.toLowerCase();
    let own = null;
    if (node !== root) own = tag === 'LI' ? list || 'ul' : /^H[1-6]$/.test(tag) ? (tag < 'H3' ? 'h2' : 'h3') : /^(P|DIV)$/.test(tag) ? 'p' : null;
    if (own) open(own);
    bold ||= tag === 'STRONG' || tag === 'B';
    node.childNodes.forEach((child, i) => {
      mark(node, i);
      walk(child, bold, list);
    });
    mark(node, node.childNodes.length);
    if (own) block = null;
  };
  walk(root, false, null);
  if (!blocks.length) blocks.push(newBlock());
  const end = blocks.reduce((sum, one) => sum + one.text.length + 1, -1);
  return { blocks: blocks.map(tidy), positions: positions.map((position) => position ?? end) };
}

function drawBlocks(blocks) {
  const nodes = [];
  for (const block of blocks) {
    const parts = [];
    for (let from = 0, to = 1; from < block.text.length; from = to++) {
      while (to < block.text.length && block.bold[to] === block.bold[from]) to++;
      const text = block.text.slice(from, to);
      parts.push(block.bold[from] ? el('strong', { textContent: text }) : document.createTextNode(text));
    }
    if (!parts.length) parts.push(el('br')); // room for the cursor
    if (!isList(block)) nodes.push(el(block.type, {}, ...parts));
    else {
      if (nodes.at(-1)?.localName !== block.type) nodes.push(el(block.type));
      nodes.at(-1).append(el('li', {}, ...parts));
    }
  }
  return nodes;
}

const blockNodes = (root) => root.querySelectorAll(':scope > p, :scope > h2, :scope > h3, :scope > ul > li, :scope > ol > li');

const formatButtons = [['heading', 'heading'], ['bold', 'bold'], ['bullets', 'ul'], ['numbers', 'ol']];

// Returns the field with its buttons. The field itself is the last child. Like a
// textarea it has value, selectionStart, selectionEnd and setRangeText, and
// save gets the lines when somebody leaves it after a change.
function richField({ value, name, save }) {
  let blocks = lineBlocks(value);
  let saved = richLines(blocks);
  const field = el('div', { className: 'rich', contentEditable: 'true' });
  for (const [key, text] of [['role', 'textbox'], ['aria-multiline', 'true'], ['aria-label', name], ['aria-placeholder', name]]) field.setAttribute(key, text);
  field.dataset.placeholder = name;

  const length = () => blocks.reduce((sum, block) => sum + block.text.length + 1, -1);
  const plain = () => blocks.map((block) => block.text).join('\n');
  // The block at a position and the place in it.
  const at = (position) => {
    let i = 0;
    while (i + 1 < blocks.length && position > blocks[i].text.length) position -= blocks[i++].text.length + 1;
    return [i, Math.max(0, Math.min(position, blocks[i].text.length))];
  };
  const startOf = (i) => blocks.slice(0, i).reduce((sum, block) => sum + block.text.length + 1, 0);

  let selection = [length(), length()]; // kept while the field has no focus
  let pending = null; // bold or not for the next characters, after a command
  let pendingAt = 0; // where that was
  let composing = false;
  const past = [];
  const future = [];
  let lastStep = { kind: '', time: 0 };

  const select = () => {
    const nodes = blockNodes(field);
    const place = (position) => {
      let [i, offset] = at(position);
      const node = nodes[i];
      const texts = document.createTreeWalker(node, NodeFilter.SHOW_TEXT);
      for (let text = texts.nextNode(); text; text = texts.nextNode()) {
        if (offset <= text.length) return [text, offset];
        offset -= text.length;
      }
      return [node, 0];
    };
    getSelection().setBaseAndExtent(...place(selection[0]), ...place(selection[1]));
  };
  // Takes the selection from the page, if it is in the field.
  const readSelection = () => {
    const { anchorNode, anchorOffset, focusNode, focusOffset } = getSelection();
    if (!field.contains(anchorNode) || !field.contains(focusNode)) return;
    selection = readField(field, [[anchorNode, anchorOffset], [focusNode, focusOffset]]).positions;
  };
  const range = () => [Math.min(...selection), Math.max(...selection)];

  const pressed = () => {
    const [from, to] = range();
    const [first] = at(from);
    const type = blocks[first].type;
    const bold = pending ?? (from === to ? boldAt(from) : allBold(from, to));
    bar.querySelectorAll('button').forEach((node) => node.setAttribute('aria-pressed',
      { heading: isHeading(blocks[first]), bold, ul: type === 'ul', ol: type === 'ol' }[node.dataset.format]));
  };
  const show = () => {
    field.classList.toggle('empty', blocks.length === 1 && blocks[0].type === 'p' && !blocks[0].text);
  };
  const draw = () => {
    field.replaceChildren(...drawBlocks(blocks));
    show();
    if (document.activeElement === field) select();
    field.dispatchEvent(new Event('input', { bubbles: true }));
    pressed();
  };

  // Every change can be undone. Typed words are undone as a whole.
  const state = () => ({ blocks: blocks.map((block) => ({ ...block, bold: [...block.bold] })), selection: [...selection] });
  const record = (kind = '') => {
    const now = Date.now();
    if (kind !== 'type' || lastStep.kind !== 'type' || now - lastStep.time > 1000) past.push(state());
    if (past.length > 200) past.shift();
    future.length = 0;
    lastStep = { kind, time: now };
  };
  const travel = (from, to) => {
    if (!from.length) return;
    to.push(state());
    ({ blocks, selection } = from.pop());
    lastStep = { kind: '', time: 0 };
    pending = null;
    draw();
  };

  const boldAt = (position) => {
    const [i, offset] = at(position);
    return !!blocks[i].bold[Math.max(0, offset - 1)];
  };
  const allBold = (from, to) => {
    const [a, start] = at(from);
    const [b, end] = at(to);
    const marks = blocks.slice(a, b + 1).flatMap((block, i) => {
      const mask = maskFormulas(block.text);
      return isHeading(block) ? [] : block.bold.filter((_, n) => (i || n >= start) && (a + i < b || n < end) && mask[n] !== '*');
    });
    return marks.length > 0 && marks.every(Boolean);
  };

  // Removes what is between the two positions.
  const remove = (from, to) => {
    const [a, start] = at(from);
    const [b, end] = at(to);
    const rest = mergeBlocks(cut(blocks[a], 0, start), cut(blocks[b], end));
    if (!rest.text && a === 0 && b === blocks.length - 1 && a !== b) rest.type = 'p';
    blocks.splice(a, b - a + 1, tidy(rest));
    selection = [from, from];
  };

  // Puts blocks where the selection is.
  const insert = (pasted) => {
    if (!pasted.length) return;
    const [from, to] = range();
    if (from !== to) remove(from, to);
    const [i, offset] = at(selection[0]);
    const here = blocks[i];
    if (pasted.length === 1 && (pasted[0].type === 'p' || here.text)) {
      blocks[i] = tidy(mergeBlocks(mergeBlocks(cut(here, 0, offset), pasted[0]), cut(here, offset)));
      selection = Array(2).fill(selection[0] + pasted[0].text.length);
      return;
    }
    const added = pasted.map((block) => ({ ...block, type: block.type === 'p' && isList(here) ? here.type : block.type }));
    const head = cut(here, 0, offset);
    const tail = cut(here, offset);
    if (head.text) {
      if (pasted[0].type === 'p') added[0] = mergeBlocks(head, added[0]);
      else added.unshift(head);
    }
    const last = added.at(-1);
    const end = last.text.length;
    if (tail.text) added[added.length - 1] = mergeBlocks(last, tail);
    blocks.splice(i, 1, ...added.map(tidy));
    selection = Array(2).fill(startOf(i + added.length - 1) + end);
  };

  const type = (text) => {
    const [from, to] = range();
    const bold = pending ?? boldAt(from === to ? from : from + 1);
    record(from === to && !/\s/.test(text) ? 'type' : '');
    insert([newBlock('p', text, bold)]);
    autoformat(text);
    pendingAt = selection[0];
    draw();
  };
  // "# ", "- ", "1. " at the start of a line and "**bold**" become formatting
  // at once. Undo brings the characters back.
  const autoformat = (typed) => {
    const [i, offset] = at(selection[0]);
    const block = blocks[i];
    const before = block.text.slice(0, offset);
    // The number that goes on with the list above counts too, as in slideHTML.
    let items = 0;
    while (blocks[i - items - 1]?.type === 'ol') items++;
    const found = typed === ' ' && block.type === 'p' && /^(##?|[-*•]|\d+[.)]) $/.test(before) && marked(before, items ? { type: 'ol', number: items } : null);
    if (found) {
      record('format');
      blocks[i] = tidy({ ...cut(block, offset), type: found.type });
      selection = Array(2).fill(startOf(i));
      return;
    }
    const stars = typed === '*' && !isHeading(block) && /\*\*[^*]+\*\*$/.exec(maskFormulas(before));
    // In a formula that is still being written nothing happens either.
    if (!stars || before.replace(formulaText, '').includes('\\(') || !block.text.slice(stars.index + 2, offset - 2).trim()) return;
    record('format');
    const inner = cut(block, stars.index + 2, offset - 2);
    inner.bold.fill(true);
    blocks[i] = tidy(mergeBlocks(mergeBlocks(cut(block, 0, stars.index), inner), cut(block, offset)));
    selection = Array(2).fill(selection[0] - 4);
    pending = false;
    pendingAt = selection[0];
  };

  const enter = () => {
    record();
    const [from, to] = range();
    if (from !== to) remove(from, to);
    const [i, offset] = at(selection[0]);
    const block = blocks[i];
    if (!block.text && block.type !== 'p') block.type = 'p'; // leaves the list
    else {
      const tail = cut(block, offset);
      if (isHeading(block) && !tail.text) tail.type = 'p';
      if (isHeading(block) && !offset) blocks.splice(i, 0, newBlock());
      else blocks.splice(i, 1, cut(block, 0, offset), tail);
      selection = Array(2).fill(selection[0] + 1);
    }
    draw();
  };

  // Backspace and Delete. target is what the browser would delete.
  const erase = (kind, target) => {
    let [from, to] = range();
    if (from === to) {
      const [i, offset] = at(from);
      const block = blocks[i];
      const back = /Backward/.test(kind);
      if (back && !offset) {
        if (block.type === 'p' && !i) return;
        record();
        if (block.type !== 'p') block.type = 'p';
        else if (!blocks[i - 1].text) { blocks.splice(i - 1, 1); selection = Array(2).fill(from - 1); } else remove(from - 1, from);
      } else if (!back && offset === block.text.length) {
        if (i + 1 === blocks.length) return;
        record();
        if (!block.text) blocks.splice(i, 1);
        else remove(from, from + 1);
      } else {
        if (target) [from, to] = readField(field, [[target.startContainer, target.startOffset], [target.endContainer, target.endOffset]]).positions.sort((a, b) => a - b);
        if (from === to) {
          const signs = [...new Intl.Segmenter().segment(back ? block.text.slice(0, offset) : block.text.slice(offset))];
          const size = (back ? signs.at(-1) : signs[0]).segment.length;
          [from, to] = back ? [from - size, from] : [from, from + size];
        }
        record(to - from === 1 ? 'type' : '');
        remove(from, to);
      }
    } else {
      record();
      const all = from === 0 && to === length();
      remove(from, to);
      if (all) blocks = [newBlock()]; // nothing left, so no heading or list either
    }
    draw();
  };

  const format = (what) => {
    let [from, to] = range();
    const [a] = at(from);
    const [b] = at(to);
    const chosen = blocks.slice(a, b + 1);
    if (what === 'bold') {
      if (from === to) {
        pending = !(pending ?? boldAt(from));
        pendingAt = from;
        pressed();
        return;
      }
      const bold = !allBold(from, to);
      record();
      chosen.forEach((block, i) => {
        let start = i ? 0 : from - startOf(a);
        let end = a + i < b ? block.text.length : to - startOf(b);
        // A formula is taken as a whole.
        for (const found of block.text.matchAll(formulaText)) {
          if (start > found.index && start < found.index + found[0].length) start = found.index;
          if (end > found.index && end < found.index + found[0].length) end = found.index + found[0].length;
        }
        block.bold.fill(bold, start, end);
        tidy(block);
      });
    } else {
      record();
      const next = what === 'heading' ? { h2: 'h3', h3: 'p' }[blocks[a].type] || 'h2' : chosen.every((block) => block.type === what) ? 'p' : what;
      chosen.forEach((block) => tidy(Object.assign(block, { type: next })));
    }
    draw();
  };

  const paste = (data) => {
    const html = data.getData('text/html');
    let pasted = html ? htmlBlocks(html) : [];
    if (!pasted.length) {
      const text = data.getData('text/plain').replace(/(\r?\n)+$/, '');
      pasted = text ? lineBlocks(text, true) : [];
    }
    if (!pasted.length) return;
    record();
    pending = null;
    insert(pasted);
    draw();
  };
  const copy = (event) => {
    readSelection();
    const [from, to] = range();
    event.preventDefault();
    if (from === to) return;
    const [a, start] = at(from);
    const [b, end] = at(to);
    const part = blocks.slice(a, b + 1).map((block, i) => cut(block, i ? 0 : start, a + i < b ? block.text.length : end));
    // Part of one line is just words.
    if (a === b && end - start < blocks[a].text.length) part[0].type = 'p';
    event.clipboardData.setData('text/plain', plain().slice(from, to));
    event.clipboardData.setData('text/html', slideHTML(richLines(part)));
    if (event.type !== 'cut') return;
    record();
    remove(from, to);
    draw();
  };

  field.addEventListener('beforeinput', (event) => {
    const kind = event.inputType;
    // An input method writes by itself, see compositionend.
    if (composing || event.isComposing || /Composition/.test(kind)) return;
    readSelection();
    const target = event.getTargetRanges()[0];
    if (kind === 'insertText' && event.data) {
      // The browser may type plain letters itself, so that spelling is checked.
      // Spaces it would turn into non-breaking ones.
      const { anchorNode, isCollapsed } = getSelection();
      if (isCollapsed && pending === null && anchorNode.nodeType === Node.TEXT_NODE && !/[\s*]/.test(event.data)) {
        record('type');
        return;
      }
      event.preventDefault();
      type(event.data);
      return;
    }
    event.preventDefault();
    if (kind === 'insertReplacementText' || kind === 'insertFromYank') { // spelling corrections
      const text = event.data ?? event.dataTransfer?.getData('text/plain');
      if (!text) return;
      if (target) selection = readField(field, [[target.startContainer, target.startOffset], [target.endContainer, target.endOffset]]).positions;
      type(text);
    } else if (kind === 'insertParagraph' || kind === 'insertLineBreak') enter();
    else if (kind.startsWith('delete')) erase(kind, target);
    else if (kind === 'historyUndo') travel(past, future);
    else if (kind === 'historyRedo') travel(future, past);
    else if (kind === 'formatBold') format('bold');
    // Everything else would bring in other formatting.
  });
  const takeOver = () => {
    const { anchorNode, anchorOffset, focusNode, focusOffset } = getSelection();
    const read = readField(field, field.contains(anchorNode) ? [[anchorNode, anchorOffset], [focusNode, focusOffset]] : []);
    blocks = read.blocks;
    if (read.positions.length) selection = read.positions;
  };
  field.addEventListener('input', (event) => {
    if (!event.inputType || composing || event.isComposing) return;
    takeOver();
    show();
  });
  field.addEventListener('compositionstart', () => {
    readSelection();
    record();
    composing = true;
  });
  field.addEventListener('compositionend', () => {
    composing = false;
    takeOver();
    pending = null;
    draw();
  });
  field.addEventListener('keydown', (event) => {
    if (!(event.metaKey || event.ctrlKey) || event.altKey || event.isComposing) return;
    // Other alphabets have other letters on these keys, then the key itself counts.
    const key = /^[a-z]$/i.test(event.key) ? event.key.toLowerCase() : event.code.replace('Key', '').toLowerCase();
    const task = key === 'b' ? () => format('bold') : key === 'z' ? () => (event.shiftKey ? travel(future, past) : travel(past, future))
      : key === 'y' && event.ctrlKey ? () => travel(future, past) : null;
    if (!task && key !== 'i' && key !== 'u') return;
    event.preventDefault();
    readSelection();
    task?.();
  });
  field.addEventListener('paste', (event) => {
    event.preventDefault();
    readSelection();
    paste(event.clipboardData);
  });
  field.addEventListener('copy', copy);
  field.addEventListener('cut', copy);
  let dragged = null; // the selection that is being moved within the field
  field.addEventListener('dragstart', () => { readSelection(); dragged = range(); });
  field.addEventListener('dragend', () => { dragged = null; });
  field.addEventListener('drop', (event) => {
    if (event.dataTransfer.types.includes('Files')) return; // see drop.js
    event.preventDefault();
    const { clientX: x, clientY: y } = event;
    const caret = document.caretPositionFromPoint?.(x, y);
    const found = caret ? [caret.offsetNode, caret.offset] : (({ startContainer, startOffset }) => [startContainer, startOffset])(document.caretRangeFromPoint(x, y));
    let [position] = readField(field, [found]).positions;
    const moved = dragged;
    dragged = null;
    if (moved && position >= moved[0] && position <= moved[1]) return;
    field.focus();
    if (moved && !event.altKey && !event.ctrlKey) {
      record();
      remove(...moved);
      if (position > moved[1]) position -= moved[1] - moved[0];
    }
    selection = [position, position];
    paste(event.dataTransfer);
  });

  // Saves only a real change, so a text that was only looked at stays as it is.
  const commit = () => {
    const text = richLines(blocks);
    if (text === saved) return;
    saved = text;
    // Markers or stars that are still in the text, for example after undo, are
    // saved as formatting. Then show it.
    const read = lineBlocks(text);
    if (read.some((block, i) => block.text !== blocks[i].text.trim())) {
      blocks = read;
      field.replaceChildren(...drawBlocks(blocks));
    }
    save(text);
  };
  field.addEventListener('change', commit); // the formula button
  field.unsent = () => composing || richLines(blocks) !== saved;

  const buttons = formatButtons.map(([label, what], i) => {
    const node = button({ type: 'button', className: 'icon', tabIndex: i ? -1 : 0 }, () => {
      readSelection();
      field.focus();
      format(what);
    });
    node.dataset.format = what;
    return iconButton(node, label, t.format[label]);
  });
  buttons[1].setAttribute('aria-keyshortcuts', 'Control+B Meta+B');
  const bar = el('div', { role: 'toolbar', className: 'formatbar' }, ...buttons);
  bar.setAttribute('aria-label', t.format.label);
  bar.addEventListener('mousedown', (event) => event.preventDefault()); // the field keeps the cursor
  bar.addEventListener('keydown', (event) => {
    const step = { ArrowLeft: -1, ArrowRight: 1 }[event.key];
    if (!step) return;
    event.preventDefault();
    const next = buttons[(buttons.indexOf(document.activeElement) + step + buttons.length) % buttons.length];
    buttons.forEach((node) => { node.tabIndex = node === next ? 0 : -1; });
    next.focus();
  });
  const box = el('div', { className: 'formatted' }, el('div', { className: 'formattools' }, bar), field);
  box.addEventListener('focusout', (event) => { if (!box.contains(event.relatedTarget)) commit(); });

  Object.defineProperties(field, {
    value: { get: plain },
    // The page tells about a new place of the cursor only a moment later.
    selectionStart: { get: () => (readSelection(), range()[0]) },
    selectionEnd: { get: () => (readSelection(), range()[1]) },
  });
  field.setRangeText = (text, from, to) => {
    record();
    selection = [from, to];
    if (from !== to && !text) remove(from, to);
    else insert([newBlock('p', text, boldAt(from + 1))]);
    draw();
  };
  // A call to focus keeps the place of the cursor, as in a textarea.
  field.focus = (options) => {
    const there = document.activeElement === field;
    HTMLElement.prototype.focus.call(field, options);
    if (!there) select();
  };
  field.selected = () => {
    if (composing) return;
    readSelection();
    if (pending !== null && (selection[0] !== selection[1] || selection[0] !== pendingAt)) pending = null;
    pressed();
  };

  field.replaceChildren(...drawBlocks(blocks));
  show();
  return box;
}

document.addEventListener('selectionchange', () => {
  const node = getSelection().anchorNode;
  (node?.nodeType === Node.TEXT_NODE ? node.parentElement : node)?.closest?.('.rich')?.selected();
});
