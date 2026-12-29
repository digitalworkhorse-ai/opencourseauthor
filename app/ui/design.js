'use strict';
// The look of the company. It counts for the preview and for saved web pages.

const fontNames = ['Arial', 'Verdana', 'Trebuchet MS', 'Georgia'];

const openDesign = async () => {
  const d = t.design;
  let design = await call('/api/design');
  const dialog = el('dialog', { className: 'design' });
  dialog.addEventListener('close', () => dialog.remove());
  const problem = el('p', { className: 'warn', role: 'alert', hidden: true });

  const update = async (task) => {
    problem.hidden = true;
    try {
      design = await task();
      refreshPreview();
      show();
    } catch (error) {
      show();
      problem.textContent = error.message;
      problem.hidden = false;
    }
  };
  const change = (next) => update(() => call('/api/design', { color: design.color, font: design.font, logo: !!design.logo, ...next }));
  const pick = (kind) => update(() => call('/api/design/pick', { kind }));
  const row = (label, ...fields) => el('div', { className: 'setting' }, el('span', { textContent: label }), el('div', {}, ...fields));

  const show = () => {
    const picker = el('input', { type: 'color', value: design.color || '#006fbf' });
    picker.setAttribute('aria-label', d.color);
    picker.addEventListener('change', () => change({ color: picker.value }));
    const code = el('input', { type: 'text', value: design.color, placeholder: '#', spellcheck: false });
    code.setAttribute('aria-label', d.code);
    code.addEventListener('change', () => {
      const color = code.value.trim().replace(/^#?/, '#');
      if (color === '#') change({ color: '' });
      else if (/^#[0-9a-f]{6}$/i.test(color)) change({ color });
      else { problem.textContent = d.badColor; problem.hidden = false; }
    });
    const option = (value, label) => el('option', { value, textContent: label, selected: value === design.font });
    const font = el('select', {}, option('', d.standard), ...fontNames.map((name) => option(name, name)),
      ...(design.fontFile ? [option('own', design.fontFile)] : []), option('pick', d.ownFont));
    font.setAttribute('aria-label', d.font);
    font.addEventListener('change', () => (font.value === 'pick' ? pick('font') : change({ font: font.value })));

    const done = button({ className: 'primary', textContent: d.done }, () => dialog.close());
    dialog.replaceChildren(el('h2', { textContent: d.title }), el('p', { className: 'note', textContent: d.about }),
      row(d.color, picker, code),
      ...(design.used !== design.color ? [el('p', { className: 'note', textContent: d.darker.replace('{color}', design.used) })] : []),
      row(d.font, font),
      row(d.logo, ...(design.logo ? [el('span', { className: 'name', textContent: design.logo, title: design.logo }),
        iconButton(button({ className: 'icon' }, () => change({ logo: false })), 'remove', d.removeLogo)] : []),
      button({ textContent: d.pick }, () => pick('logo'))),
      problem, el('p', { className: 'note', textContent: d.moodle }),
      el('div', { className: 'buttons end' }, done));
  };
  show();
  document.body.append(dialog);
  dialog.showModal();
};

// Also called by the menu of the program.
const savePage = () => {
  if (!state.open || choosing) return;
  document.activeElement?.blur(); // takes over the field in use
  run(async () => {
    if (mode === 'full') await collect(false);
    const status = $('pagestatus');
    status.textContent = t.savingPage;
    $('page').disabled = true;
    try {
      const { saved, file, youtube } = await call('/api/page', {});
      status.textContent = !saved ? '' : t.savedPage.replace('{file}', file) + (youtube ? ' ' + t.pageYouTube : '');
    } catch (error) {
      status.textContent = '';
      throw error;
    } finally {
      $('page').disabled = false;
    }
  });
};
window.savePage = savePage;
