'use strict';
// Formulas are LaTeX between \( and \). The button appears in the text field
// that is in use, and opens a window with templates and a preview.
const formulaParts = [ // sign on the button, what it writes. The cursor goes into the first {}.
  ['a⁄b', '\\frac{}{}'], ['√', '\\sqrt{}'], ['x²', '^{}'], ['x₁', '_{}'], ['·', '\\cdot '], ['÷', '\\div '], ['±', '\\pm '], ['≤', '\\le '], ['≥', '\\ge '], ['≠', '\\ne '],
  ['π', '\\pi '], ['∑', '\\sum_{}^{}'], ['∫', '\\int_{}^{}'], ['→', '\\to '], ['H₂O', '\\ce{}'],
];

const formulaButton = el('button', { id: 'formula', type: 'button', className: 'icon', tabIndex: -1, hidden: true });
let formulaField = null;
document.body.append(formulaButton);

function placeFormula() {
  if (!formulaField?.isConnected) { formulaButton.hidden = true; return; }
  const box = formulaField.getBoundingClientRect(), work = $('work').getBoundingClientRect();
  formulaButton.style.left = `${box.right - 32}px`;
  formulaButton.style.top = `${box.top + (Math.min(box.height, 44) - 28) / 2}px`;
  formulaButton.hidden = box.top < work.top || box.top + 30 > work.bottom;
}
function leaveFormula() {
  formulaField?.classList.remove('withformula');
  if (formulaField?.isConnected) fitHeight(formulaField);
  formulaField = null;
  formulaButton.hidden = true;
}
document.addEventListener('focusin', ({ target }) => {
  if (target === formulaButton) return;
  leaveFormula();
  if (!state?.open || choosing || mode !== 'simple' || !target.matches?.('#work .sheet textarea, #work .sheet .rich')) return;
  formulaField = target;
  target.classList.add('withformula');
  fitHeight(target);
  iconButton(formulaButton, 'formula', t.formula.title);
  placeFormula();
});
document.addEventListener('focusout', () => setTimeout(() => {
  if (formulaField && document.activeElement !== formulaField && !document.querySelector('dialog.formula')) leaveFormula();
}));
document.addEventListener('input', placeFormula);
document.addEventListener('scroll', placeFormula, true);
addEventListener('resize', placeFormula);

// Returns the formula at the cursor, or the selected text.
function formulaAt(text, from, to) {
  for (const found of text.matchAll(/\\\((.+?)\\\)|\$\$(.+?)\$\$/g)) {
    const end = found.index + found[0].length;
    if (from >= found.index && to <= end) return { start: found.index, end, tex: (found[1] ?? found[2]).trim(), old: true };
  }
  return { start: from, end: to, tex: text.slice(from, to).trim() };
}

function writeFormula(field) {
  const place = formulaAt(field.value, field.selectionStart, field.selectionEnd);
  const input = el('textarea', { value: place.tex, rows: 1, spellcheck: false, placeholder: '\\frac{a}{b}' });
  input.setAttribute('aria-label', t.formula.title);
  input.setAttribute('autocapitalize', 'off');
  const frame = el('iframe', { title: t.preview, src: `${state.frames}/frame/formula.html` });
  frame.sandbox = $('player').sandbox.value;
  const wrong = el('p', { className: 'note', role: 'status' });
  const insert = button({ className: 'primary', textContent: place.old ? t.formula.change : t.formula.insert }, () => {
    const tex = input.value.replace(/\s+/g, ' ').trim();
    dialog.close();
    if (!field.isConnected) return;
    field.focus();
    field.setRangeText(tex ? `\\(${tex}\\)` : '', place.start, place.end, 'end');
    fitHeight(field);
    field.dispatchEvent(new Event('change', { bubbles: true }));
  });
  const show = () => {
    fitHeight(input);
    insert.disabled = !input.value.trim() && !place.old;
    frame.contentWindow?.postMessage({ type: 'formula', tex: input.value }, '*');
  };
  const heard = (event) => {
    if (event.source !== frame.contentWindow || event.data?.type !== 'formula') return;
    if (event.data.ready) show();
    else wrong.textContent = event.data.wrong ? t.formula.wrong : '';
  };
  addEventListener('message', heard);
  const parts = formulaParts.map(([sign, text], i) => {
    const node = button({ type: 'button', textContent: sign, title: t.formula.parts[i] }, () => {
      const { selectionStart: from, selectionEnd: to, value } = input;
      const chosen = text.includes('{}') ? text.replace('{}', () => `{${value.slice(from, to)}}`) : text;
      input.setRangeText(chosen, from, to, 'end');
      const gap = chosen.indexOf('{}');
      if (gap >= 0) input.setSelectionRange(from + gap + 1, from + gap + 1);
      input.focus();
      show();
    });
    node.setAttribute('aria-label', t.formula.parts[i]);
    return node;
  });
  const dialog = el('dialog', { className: 'formula' }, el('h2', { textContent: t.formula.title }), el('div', { className: 'parts' }, ...parts), input, frame, wrong,
    el('div', { className: 'buttons end' }, insert, button({ textContent: t.cancel }, () => dialog.close())));
  input.addEventListener('input', show);
  input.addEventListener('keydown', (event) => {
    if (event.key !== 'Enter' || event.isComposing) return;
    event.preventDefault();
    if (!insert.disabled) insert.click();
  });
  dialog.addEventListener('close', () => {
    removeEventListener('message', heard);
    dialog.remove();
    if (field.isConnected) field.focus();
  });
  document.body.append(dialog);
  dialog.showModal();
  input.focus();
  show();
}
formulaButton.addEventListener('pointerdown', (event) => event.preventDefault()); // the field keeps the cursor
formulaButton.addEventListener('click', () => { if (formulaField) writeFormula(formulaField); });
