'use strict';
// A folder with teaching material to get exercises from: one from all of it, or
// one from each document. The program reads it, this page knows the folder and
// its documents by ids and names only.

const chooseFolderButton = () => button({ type: 'button', className: 'all', id: 'choosefolder', textContent: texts.ai.chooseFolder },
  () => run(() => chooseFolder($('task').value)));

// Asks for a folder and shows what is in it. The description is kept when
// somebody chooses another one.
async function chooseFolder(description) {
  const picked = await askAI('chosen', {});
  if (picked.id) showChosen({ folder: picked.id, name: picked.name, description, each: false, off: new Set() });
}

// What the user sees and chose stays in from, so that the dialog can be shown
// again as it was after a plan is cancelled or a request has failed.
function showChosen(from, failed) {
  const a = texts.ai;
  const dialog = el('dialog', { className: 'chosen' });
  const reading = new AbortController();
  const found = el('div');
  const choice = el('div', { hidden: true });
  const facts = el('div', { className: 'facts', role: 'status' });
  const sends = el('p', { className: 'note' });
  const problem = el('p', { className: 'warn', role: 'alert', hidden: !failed, textContent: failed || '' });
  const go = el('button', { className: 'primary', type: 'button', disabled: true });
  const line = (text, className = 'note') => el('p', { className, textContent: text });
  const fill = (text, values) => text.replace(/\{(\w+)\}/g, (all, key) => values[key] ?? all);
  const say = (error) => { problem.textContent = a[error.reason] || error.message; problem.hidden = false; };
  const selected = () => (from.documents || []).filter((one) => !from.off.has(one.id));
  const selection = () => ({ folder: from.folder, files: selected().map((one) => one.id) });
  const provider = () => aiAccount?.provider;

  let asked = 0; // only the answer to the last selection counts
  let plan; // what the program says about the selection
  const show = () => {
    const count = selected().length;
    const connected = Boolean(provider());
    go.textContent = connected ? a.make : a.connect;
    go.disabled = !plan || connected && from.each && !plan.each;
    sends.textContent = connected ? fill(a.fromSends, { provider: aiAccount.name }) : a.fromSendsLater;
    // Without any document there is nothing to select; the list says why.
    if (!count) facts.replaceChildren(...(from.documents?.length ? [line(a.fromNone, 'warn')] : []));
    else if (!plan) facts.replaceChildren();
    else if (!from.each) {
      facts.replaceChildren(...(plan.partly.length ? [line(fill(a.fromPartly, { files: plan.partly.join(', ') }), 'warn')] : []),
        ...(plan.left.length ? [line(fill(a.fromLeft, { files: plan.left.join(', ') }), 'warn')] : []));
    } else {
      const free = Math.max(plan.limit - plan.count, 0);
      facts.replaceChildren(...(plan.below ? [line(fill(a.fromSubfolders, { count: plan.below }), 'warn')] : []),
        ...(plan.each ? [line(fill(a.fromCount, { count: plan.each })),
          ...(plan.cost ? [line(fill(a.fromCost, { cost: dollars(plan.cost) }))] : []),
          line(fill(a.fromSaved, { output: plan.output, folder: plan.folder })),
          ...(plan.each > free ? [line(fill(a.fromLimit, { limit: plan.limit, used: plan.count, free }), 'warn')] : []),
          ...(plan.replaces ? [line(fill(a.fromReplaces, { folder: plan.replaces }), 'warn')] : []),
          ...(plan.watched ? [line(a.fromWatched, 'warn')] : [])] : []));
    }
  };
  const look = async () => {
    const mine = ++asked;
    plan = undefined;
    show();
    if (!selected().length) return;
    try {
      const next = await askAI('chosen/check', selection());
      if (mine !== asked) return;
      plan = next;
      show();
    } catch (error) {
      if (mine === asked) say(error);
    }
  };

  const list = () => {
    const { documents, unreadable, media, cut } = from;
    found.replaceChildren(
      ...(documents.length ? [el('h3', { textContent: a.fromDocuments }), el('ul', {}, ...documents.map((one) => {
        const box = el('input', { type: 'checkbox', checked: !from.off.has(one.id) });
        box.addEventListener('change', () => {
          if (box.checked) from.off.delete(one.id); else from.off.add(one.id);
          problem.hidden = true;
          look();
        });
        return el('li', {}, el('label', {}, box, el('span', { textContent: one.name })));
      }))] : [line(unreadable.length ? a.fromOnlyUnreadable : a.fromEmpty, 'warn')]),
      ...(unreadable.length ? [el('h3', { textContent: a.fromUnreadable }), el('ul', { tabIndex: 0 }, ...unreadable.map((one) => el('li', {},
        el('span', { textContent: one.name }), el('em', { textContent: { noText: a.fromNoText, broken: a.fromBroken, type: a.fromType }[one.why] }))))] : []),
      ...(media ? [line(a.fromMedia)] : []), ...(cut ? [line(a.fromCut, 'warn')] : []));
    choice.hidden = sends.hidden = go.hidden = !documents.length;
  };

  const mode = (each, label) => {
    const radio = el('input', { type: 'radio', name: 'howmany', checked: from.each === each });
    radio.addEventListener('change', () => { from.each = each; show(); });
    return el('label', {}, radio, label);
  };
  const description = el('textarea', { rows: 2, value: from.description });
  description.addEventListener('input', () => { from.description = description.value; });
  choice.append(el('fieldset', {}, el('legend', { textContent: a.fromHow }), mode(false, a.fromOne), mode(true, a.fromEach)),
    el('label', { className: 'wishes' }, a.fromAbout, description));

  go.addEventListener('click', async () => {
    problem.hidden = true;
    if (!provider()) { // and back here afterwards, with the same selection
      await run(showAI);
      document.querySelector('dialog.ai')?.addEventListener('close', async () => { await look(); go.focus(); });
      return;
    }
    const task = from.description.trim();
    if (!from.each) {
      dialog.close();
      run(async () => {
        try {
          if (!await makeFromFolder({ ...selection(), task })) showChosen(from);
        } catch (error) {
          showChosen(from, a[error.reason] || error.message);
        }
      });
      return;
    }
    dialog.inert = true;
    try {
      await askAI('chosen/start', { ...selection(), task });
      dialog.close();
      run(showFolder);
    } catch (error) {
      say(error);
    }
    dialog.inert = false;
  });

  const other = button({ type: 'button', className: 'all', textContent: a.fromOther }, () => run(async () => {
    const picked = await askAI('chosen', {});
    if (!picked.id) return;
    dialog.close();
    showChosen({ folder: picked.id, name: picked.name, description: from.description, each: from.each, off: new Set() });
  }));
  dialog.addEventListener('close', () => { reading.abort(); asked++; dialog.remove(); showAssist(); });
  dialog.append(el('h2', { textContent: a.folder }), el('div', { className: 'place' }, el('span', { textContent: from.name }), other),
    found, choice, facts, sends, problem,
    el('div', { className: 'buttons end' }, go, button({ type: 'button', textContent: t.cancel }, () => dialog.close())));
  choice.hidden = sends.hidden = go.hidden = true;
  document.body.append(dialog);
  dialog.showModal();

  // Reading takes a moment the first time. Cancel stops it.
  const note = line(t.material.reading);
  note.setAttribute('role', 'status');
  found.append(note);
  fetch('/api/ai/chosen/read', { method: 'POST', signal: reading.signal, headers: { 'Content-Type': 'application/json', 'X-OpenCourseAuthor': '1' },
    body: JSON.stringify({ folder: from.folder }) }).then(async (response) => {
    const result = await response.json();
    if (!response.ok) throw Object.assign(new Error(result.message), { reason: result.reason });
    Object.assign(from, result);
    list();
    look();
  }).catch((error) => {
    if (error.name === 'AbortError') return;
    note.remove();
    say(error);
  });
}
