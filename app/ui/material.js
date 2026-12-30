'use strict';
// Folders and files that are there for every exercise. The program only
// remembers where they are. The page knows them by ids, never by paths.

let material = { collections: [], possible: false };
const loadMaterial = async () => { material = await call('/api/material'); };
const materialHas = (kind) => material.possible && material.collections.some((c) => c.count[kind] > 0);
const materialInUse = () => (material.possible ? material.collections.filter((c) => c.use && c.count.document + c.count.picture > 0) : []);
const materialButton = (props) => button({ type: 'button', textContent: t.material.title, ...props }, () => showMaterial());

function showMaterial() {
  if (!material.possible || document.querySelector('dialog.material')) return;
  const m = t.material;
  const dialog = el('dialog', { className: 'material' });
  const list = el('div');
  const problem = el('p', { className: 'warn', role: 'alert', hidden: true });
  const note = el('p', { className: 'note', role: 'status' });
  const change = async (body, check) => {
    problem.hidden = true;
    dialog.inert = true;
    try {
      material = await call('/api/material', body);
      if (check && materialInUse().length) {
        note.textContent = m.reading;
        const { silent } = await call('/api/material/read', {});
        problem.textContent = m.silent.replace('{files}', silent.join(', '));
        problem.hidden = !silent.length;
      }
    } catch (error) {
      problem.textContent = error.message;
      problem.hidden = false;
    }
    note.textContent = '';
    dialog.inert = false;
    show();
  };
  const add = (id, folder) => change({ do: 'add', id, folder }, true);
  const show = () => {
    list.replaceChildren(...material.collections.map((c) => {
      const name = el('input', { type: 'text', value: c.name, spellcheck: false });
      name.setAttribute('aria-label', m.name);
      name.addEventListener('change', () => change({ do: 'name', id: c.id, name: name.value }));
      name.addEventListener('keydown', (event) => { if (event.key === 'Enter') name.blur(); });
      const use = el('input', { type: 'checkbox', checked: c.use });
      use.addEventListener('change', () => change({ do: 'use', id: c.id, use: use.checked }, use.checked));
      const counts = [[m.documents, c.count.document], [m.pictures, c.count.picture], [m.videos, c.count.video]].filter(([, n]) => n);
      const bin = (label, act) => iconButton(button({ className: 'icon' }, act), 'remove', label);
      return el('section', { className: 'collection' },
        el('div', { className: 'named' }, name, bin(m.remove, () => change({ do: 'remove', id: c.id }))),
        el('ul', {}, ...c.sources.map((source, i) => el('li', {}, el('span', { textContent: source.name, title: source.name }),
          ...(source.missing ? [el('em', { textContent: m.missing })] : []),
          ...(c.sources.length > 1 ? [bin(m.leave, () => change({ do: 'leave', id: c.id, source: i }))] : [])))),
        el('p', { className: 'note', textContent: counts.length ? counts.map(([label, n]) => `${label}: ${n}`).join(' · ') : m.empty }),
        ...(c.count.document + c.count.picture ? [el('label', { className: 'setting' }, m.use, use)] : []),
        el('div', { className: 'links' }, button({ className: 'all', textContent: m.addFolder }, () => add(c.id, true)), button({ className: 'all', textContent: m.addFiles }, () => add(c.id, false))));
    }));
    hint.hidden = !material.collections.length;
  };
  const hint = el('p', { className: 'note', textContent: m.useHint });
  dialog.append(el('h2', { textContent: m.title }), el('p', { className: 'note', textContent: m.text }), list, problem, note, hint,
    ...(aiAccount ? [el('div', { className: 'provider' }, el('h3', { textContent: texts.ai.folder }), el('p', { className: 'note', textContent: texts.ai.folderShort }),
      button({ className: 'all', textContent: texts.ai.folderOpen }, () => { dialog.close(); run(showFolder); }))] : []),
    el('div', { className: 'buttons end' }, button({ className: 'primary', autofocus: true, textContent: m.addFolder }, () => add('', true)),
      button({ textContent: m.newOne }, async () => {
        await change({ do: 'new', name: m.newOne });
        const names = dialog.querySelectorAll('.named input');
        names[names.length - 1]?.select();
      }), button({ textContent: m.done }, () => dialog.close())));
  dialog.addEventListener('close', () => { dialog.remove(); showAssist(); });
  show();
  document.body.append(dialog);
  dialog.showModal();
  run(async () => { await loadMaterial(); show(); }); // files may have come or gone
}

// Something to take. take gets a function that adds the file, and its key.
const tile = (props, key, load, take, ...children) => {
  const node = button({ type: 'button', ...props }, () => take(load, key), ...children);
  node.dataset.key = key;
  return node;
};

// Fills list with pictures or videos of the user. take gets the added file.
async function listMaterial(list, kind, words, take) {
  const { files, more } = await call('/api/material/files', { kind, words });
  list.replaceChildren(...files.map((one) => tile({ className: kind === 'picture' ? 'one' : 'entry', title: one.name }, one.id,
    () => call('/api/material/take', { id: one.id }), take,
    ...(one.preview ? [el('img', { src: one.preview, alt: '' })] : []), el('span', { textContent: one.name }))));
  return { count: files.length, more };
}

// Lets somebody choose a video from the material. Returns nothing if they cancel.
const pickMaterialVideo = () => new Promise((resolve) => {
  const m = t.material;
  let result = null;
  const dialog = el('dialog', { className: 'pictures' });
  const problem = el('p', { className: 'warn', role: 'alert', hidden: true });
  const words = el('input', { type: 'search', placeholder: m.search, spellcheck: false });
  words.setAttribute('aria-label', m.search);
  const list = el('div', { className: 'entries' });
  const note = el('p', { className: 'note', role: 'status' });
  const guard = async (task) => {
    problem.hidden = true;
    try { await task(); } catch (error) { problem.textContent = error.message; problem.hidden = false; }
  };
  const look = () => guard(async () => {
    const { count, more } = await listMaterial(list, 'video', words.value, (load) => guard(async () => {
      list.inert = true;
      try { result = await load(); dialog.close(); } finally { list.inert = false; }
    }));
    note.textContent = !count ? m.none : more ? m.more : '';
  });
  let timer;
  words.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(look, 250); });
  dialog.append(el('h2', { textContent: m.title }), el('div', { className: 'buttons' }, words), problem, list, note,
    el('div', { className: 'buttons end' }, button({ textContent: t.cancel }, () => dialog.close())));
  dialog.addEventListener('close', () => { dialog.remove(); resolve(result); });
  document.body.append(dialog);
  dialog.showModal();
  look();
});
