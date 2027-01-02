'use strict';
// The folder in which the AI makes an exercise from every document. The
// program does the work, this page only shows and changes the settings.

const dollars = (cost) => new Intl.NumberFormat(lang, { style: 'currency', currency: 'USD', minimumFractionDigits: 2 }).format(Math.max(cost, 0.01));

async function showFolder() {
  if (document.querySelector('dialog.folder')) return;
  const a = texts.ai;
  if (!aiAccount?.provider) { await showAI(); return; }
  let f = await askAI('folder');
  const dialog = el('dialog', { className: 'folder' });
  const problem = el('p', { className: 'warn', role: 'alert', hidden: true });
  const place = el('div', { className: 'place' });
  const form = el('div');
  const progress = el('div', { role: 'status' });
  const buttons = el('div', { className: 'buttons end' });
  const field = (label, control) => el('label', { className: 'setting' }, label, control);
  const option = (value, textContent, chosen) => el('option', { value, textContent, selected: value === chosen });

  const kind = el('select', {}, option('', a.folderAny, f.kind), ...f.kinds.map((name) => option(name, texts.types[name][0], f.kind)));
  const format = el('select', {}, option('h5p', 'H5P', f.format), option('scorm', 'SCORM 1.2', f.format), option('scorm2004', 'SCORM 2004', f.format), option('page', a.folderPage, f.format));
  const limit = el('input', { type: 'number', min: 1, max: 1000, value: f.limit });
  const task = el('textarea', { rows: 2, value: f.task, placeholder: a.folderTaskHint });
  task.setAttribute('aria-label', a.folderTask);
  form.append(field(a.folderKind, kind), field(a.folderFormat, format), field(a.folderLimit, limit),
    el('label', { className: 'wishes' }, a.folderTask, task));

  const change = async (more) => {
    problem.hidden = true;
    dialog.inert = true;
    try {
      f = await askAI('folder', { on: f.on, kind: kind.value, format: format.value, limit: Number(limit.value) || f.limit, task: task.value, ...more });
      limit.value = f.limit;
    } catch (error) {
      problem.textContent = error.message;
      problem.hidden = false;
    }
    dialog.inert = false;
    show();
  };
  for (const control of [kind, format, limit, task]) control.addEventListener('change', () => change());
  const intro = el('p', { className: 'note' });

  const show = () => {
    place.replaceChildren(...(f.path ? [el('span', { textContent: f.path, title: f.path })] : []),
      button({ className: f.path ? 'all' : 'primary', textContent: f.path ? a.folderOther : a.folderPick }, () => change({ pick: true })));
    form.hidden = !f.path;
    // A job for chosen documents, see chosen.js.
    intro.textContent = !f.only ? a.folderText.replace('{folder}', f.output)
      : (f.on || f.waiting || f.missing ? a.folderOnly.replace('{count}', f.only) : a.folderOnlyDone.replace('{start}', () => a.folderStart));
    const line = (text, className = 'note') => el('p', { className, textContent: text });
    const full = f.count >= f.limit;
    progress.replaceChildren(...(!f.path ? [] : f.missing ? [line(a.folderMissing, 'warn')] : [
      line([a.folderCount.replace('{count}', f.count).replace('{limit}', f.limit), a.folderWaiting.replace('{count}', f.waiting)].join(' · ')),
      ...(f.cost ? [line(a.folderCost.replace('{cost}', dollars(f.cost)))] : []),
      ...(full && f.waiting ? [line(a.folderFull, 'warn')] : []),
      ...(f.problem ? [line(a[f.problem] || a.failed, 'warn')] : []),
      ...(f.now ? [line(a.folderNow.replace('{file}', () => f.now), 'now')] : []),
      ...(f.done.length ? [el('ul', {}, ...f.done.map((one) => el('li', {}, el('span', { textContent: one.name, title: one.name }),
        one.problem ? el('em', { textContent: one.problem === 'refused' ? a.refused : one.problem === 'noText' ? a.noText : a.folderFailed })
          : el('span', { className: 'made', textContent: one.file, title: one.file }),
        ...(one.missing ? [el('em', { textContent: t.pictures[one.missing] })] : []),
        button({ className: 'all', textContent: a.folderAgain }, () => change({ again: one.name })))))] : [])]));
    buttons.replaceChildren(...(f.path ? [button({ className: f.on ? '' : 'primary', textContent: f.on ? a.folderStop : a.folderStart }, () => change({ on: !f.on, start: !f.on }))] : []),
      button({ textContent: t.material.done }, () => dialog.close()));
  };
  show();
  // It goes on by itself, so look again now and then.
  const timer = setInterval(async () => {
    if (dialog.inert) return;
    const next = await askAI('folder').catch(() => f);
    if (dialog.inert || JSON.stringify(next) === JSON.stringify(f)) return;
    f = next;
    show();
  }, 2000);
  dialog.addEventListener('close', () => { clearInterval(timer); dialog.remove(); });
  dialog.append(el('h2', { textContent: a.folder }), intro,
    place, form, progress, problem, el('p', { className: 'note', textContent: a.folderSent.replace('{provider}', () => aiAccount.name) }), buttons);
  document.body.append(dialog);
  dialog.showModal();
}
const askAI = (path, body) => call('/api/ai/' + path, body);

// The plan for a new exercise: the user strikes and adds, then the AI writes.
// Returns nothing if they cancel.
const showPlanned = (plan) => new Promise((resolve) => {
  const a = texts.ai;
  let result;
  const dialog = el('dialog', { className: 'planned' });
  const title = el('input', { type: 'text', value: plan.title });
  const kind = el('select', {}, ...Object.keys(plan.kinds).sort((x, y) => texts.types[x][0].localeCompare(texts.types[y][0], lang))
    .map((name) => el('option', { value: name, textContent: texts.types[name][0], selected: name === plan.kind })));
  const list = el('ol');
  const add = (text) => {
    const point = el('textarea', { rows: 1, value: text });
    point.setAttribute('aria-label', a.point);
    const fit = () => { point.style.height = 'auto'; point.style.height = point.scrollHeight + 'px'; };
    point.addEventListener('input', fit);
    point.addEventListener('keydown', (event) => {
      if (event.key === 'Enter' && !event.isComposing) { event.preventDefault(); add('').focus(); }
    });
    const line = el('li', {}, point, iconButton(button({ type: 'button', className: 'icon' }, () => line.remove()), 'remove', a.removePoint));
    list.append(line);
    requestAnimationFrame(fit);
    return point;
  };
  const go = el('button', { className: 'primary', textContent: a.make });
  const form = el('form', {}, el('h2', { textContent: a.outline }), el('p', { className: 'note', textContent: a.outlineText }),
    el('label', { className: 'setting' }, a.exerciseTitle, title), el('label', { className: 'setting' }, a.folderKind, kind),
    list, button({ type: 'button', className: 'all', textContent: a.addPoint }, () => add('').focus()),
    el('p', { className: 'note', textContent: plan.cost ? a.costs.replace('{cost}', dollars(plan.cost)) : a.costPlan }),
    el('div', { className: 'buttons end' }, go, button({ type: 'button', textContent: t.cancel }, () => dialog.close())));
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    const points = [...list.querySelectorAll('textarea')].map((point) => point.value.trim()).filter(Boolean);
    result = { library: plan.kinds[kind.value], title: title.value.trim() || plan.title, points };
    dialog.close();
  });
  dialog.addEventListener('close', () => { dialog.remove(); resolve(result); });
  dialog.append(form);
  document.body.append(dialog);
  dialog.showModal();
  plan.points.forEach(add);
  go.focus();
});
