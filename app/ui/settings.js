'use strict';
// The settings, over the start page or the exercise, and the shortcuts. What is
// behind the page is not rebuilt, so it is there as before on the way back.

let about = {}; // what this program can do, see about.go
const loadAbout = async () => { about = await call('/api/settings'); };

const inSettings = () => document.body.classList.contains('settings');
let settingsFrom; // where the keyboard was
let showSettingsState = () => {}; // what can change while the page is open

const mac = /Mac/.test(navigator.platform);

function settingsPage() {
  const s = t.settings;
  const web = window.webFooter?.(lang, t.feedback); // only in the browser
  const row = (...content) => el('div', { className: 'row' }, ...content);
  const group = (title, ...rows) => el('div', { className: 'line group' }, el('span'), el('div', {}, el('h2', { textContent: title }), ...rows));
  const act = (id, label, onClick) => button({ id, type: 'button', textContent: label }, onClick);

  const general = [row(el('span', { textContent: t.appLanguage }), programLanguage({ id: 'programlanguage' })),
    ...(about.version ? [row(el('span', { textContent: s.version }), el('span', { id: 'version', textContent: about.version }),
      ...(about.updates ? [act('updates', texts.menu.updates, () => run(() => call('/api/updates', {})))] : []))] : [])];

  const groups = [group(s.general, ...general), group(t.preferences.title, ...newExercises())];
  let showAccount = () => {};
  if (!web) { // the providers do not answer a browser
    const a = texts.ai;
    const account = el('span');
    const open = act('aiaccount', '', () => run(showAI));
    const disconnect = act('aidisconnect', a.disconnect, () => run(async () => {
      aiAccount = await call('/api/ai/disconnect', {});
      showAssist();
      showAccount();
      open.focus();
    }));
    showAccount = () => {
      const provider = aiAccount?.provider;
      account.hidden = !provider;
      account.textContent = !provider ? '' : provider === 'chatgpt' ? a.usingPlan : a.connected.replace('{provider}', () => aiAccount.name);
      open.textContent = provider ? a.account : a.connect;
      disconnect.hidden = !provider;
    };
    groups.push(group(a.account, row(account, open, disconnect)));
  }
  if (material.possible) {
    groups.push(group(t.material.title, row(el('span', { className: 'note', textContent: t.material.text }), act('mymaterial', t.open, () => showMaterial()))));
  }
  const protocol = !web && about.protocol ? el('input', { id: 'protocol', type: 'checkbox' }) : null;
  protocol?.addEventListener('change', () => setProtocol(protocol.checked));
  groups.push(group(texts.menu.help,
    row(el('span', { textContent: texts.menu.tour }), act('starttour', t.tour.show, () => startTour())),
    ...(protocol ? [el('label', { className: 'row setting' }, el('span', { textContent: texts.menu.protocol }), protocol)] : []),
    ...(protocol && about.protocols ? [row(act('protocols', texts.menu.protocols, () => run(() => call('/api/protocols', {}))))] : []),
    // In the browser a plain link, because there is no program that could open it.
    row(web ? web.links[0] : button({ id: 'feedback', type: 'button', className: 'all', textContent: t.feedback }, () => browse('feedback')))));

  const p = t.preferences;
  groups.push(el('div', { className: 'line group' }, el('span'), el('div', {}, row(el('span', { className: 'note', textContent: p.resetAbout }), act('reset', p.reset, askReset)))));

  showSettingsState = () => {
    showAccount();
    showPreferences();
    if (protocol) protocol.checked = !!setup.protocol;
  };
  showSettingsState();
  return el('div', { className: 'sheet' }, ...groups);
}

// The rows about new exercises. Each change is saved on its own.
function newExercises() {
  const p = t.preferences;
  const change = (name, value) => run(async () => {
    try {
      preferred = await call('/api/preferences', { [name]: value });
    } finally {
      showPreferences(); // the old value again if it could not be saved
    }
    const select = $('newlanguage'); // the list behind the settings
    if (select && name === 'language') select.value = exerciseLanguage();
  });
  const field = (id, name, label, control, ...more) => {
    control.id = id;
    control.disabled = true; // until the stored value is there
    control.addEventListener('change', () => change(name, control.type === 'checkbox' ? control.checked : control.value));
    return el('label', { className: control.type === 'checkbox' ? 'row setting' : 'row' },
      el('span', {}, label, ...more), control);
  };
  const language = languageSelect(typeLanguages, '');
  language.prepend(el('option', { value: '', textContent: p.asProgram }));
  return [
    field('preferredlanguage', 'language', t.exerciseLanguage, language),
    field('preferredauthor', 'author', p.author, el('input', { type: 'text', maxLength: 200, autocomplete: 'off', spellcheck: false }),
      el('small', { className: 'note', textContent: p.authorAbout })),
    field('preferredlicense', 'license', p.license, el('select', {}, el('option', { value: '', textContent: p.none }))),
    field('preferredretry', 'retry', t.enableRetry, el('input', { type: 'checkbox' })),
    field('preferredsolution', 'solution', t.enableSolutionsButton, el('input', { type: 'checkbox' })),
  ];
}

function showPreferences() {
  const license = $('preferredlicense');
  if (!license || !preferred.licenses) return;
  if (license.options.length === 1) license.append(...preferred.licenses.map(({ value, label }) => el('option', { value, textContent: label })));
  $('preferredlanguage').value = preferred.language;
  license.value = preferred.license;
  if (document.activeElement !== $('preferredauthor')) $('preferredauthor').value = preferred.author;
  $('preferredretry').checked = preferred.retry;
  $('preferredsolution').checked = preferred.solution;
  for (const control of $('settings').querySelectorAll('[id^=preferred]')) control.disabled = false;
}

function askReset() {
  const p = t.preferences;
  const dialog = el('dialog', {}, el('h2', { textContent: p.resetTitle }), el('p', { textContent: p.resetText }),
    el('div', { className: 'buttons end' }, button({ id: 'resetnow', className: 'primary', textContent: p.reset }, () => {
      dialog.close();
      run(async () => {
        if (mode === 'full' && state.open && !choosing) await collect(false); // the frame goes away
        await call('/api/preferences/reset', {});
        await loadPreferences();
        showPreferences(); // the browser may ask, and the page can stay
        const select = $('newlanguage'); // the list behind the settings
        if (select) select.value = exerciseLanguage();
        reloadPage(); // the language of the program may have changed
      });
    }), button({ textContent: t.cancel, autofocus: true }, () => dialog.close())));
  dialog.addEventListener('close', () => dialog.remove());
  document.body.append(dialog);
  dialog.showModal();
}

function openSettings() {
  if (!t || inSettings()) return;
  settingsFrom = document.activeElement;
  document.activeElement?.blur(); // takes over the text
  $('savemenu').hidePopover();
  $('settings').replaceChildren(settingsPage());
  document.body.classList.add('settings');
  $('settings').hidden = false;
  $('settings').scrollTop = 0;
  $('desk').inert = $('preview').inert = true;
  $('gear').setAttribute('aria-pressed', 'true');
  $('back').focus();
  loadPreferences().then(showPreferences, (error) => showError(error.message));
}

// back: somebody asked to return, so the keyboard does too.
function leaveSettings(back = false) {
  if (!inSettings()) return;
  if ($('settings').contains(document.activeElement)) document.activeElement.blur(); // saves the name
  document.body.classList.remove('settings');
  $('settings').hidden = true;
  $('settings').replaceChildren();
  showSettingsState = () => {};
  $('desk').inert = $('preview').inert = false;
  $('gear').setAttribute('aria-pressed', 'false');
  if (!back) return;
  if (settingsFrom?.isConnected && settingsFrom !== document.body) settingsFrom.focus({ preventScroll: true });
  if (!document.activeElement || document.activeElement === document.body) $('gear').focus();
}

// A reload that the page asks for returns to the settings. A file opened from
// outside loads the page too, and must be seen instead, so only reloadPage
// leaves a mark. The browser may ask first: after a no, the next beforeunload
// belongs to another load, and the count is used up.
let comeBack = 0;
const countDown = () => { if (comeBack) comeBack--; };
function reloadPage() {
  comeBack = inSettings() ? 2 : 0;
  // Only from now on: a page that listens is reloaded differently.
  addEventListener('beforeunload', countDown);
  location.reload();
}
addEventListener('pagehide', () => { if (comeBack) sessionStorage.setItem('settings', '1'); });

function reopenSettings() {
  if (!sessionStorage.getItem('settings')) return;
  sessionStorage.removeItem('settings');
  openSettings();
  $('programlanguage').focus();
}

const shortcuts = { n: () => newFile(), o: () => openFile(), ',': () => openSettings() };

// Also called by the menu of the program. A dialog is finished first.
function shortcut(key) {
  if (t && !document.querySelector('dialog[open]')) shortcuts[key]();
}

function setupSettings() {
  const s = t.settings;
  iconButton($('gear'), 'settings', s.title);
  $('back').append(icon('back'), el('span', { textContent: s.back }));
  $('settingstitle').textContent = s.title;
  $('settings').setAttribute('aria-label', s.title);
  $('gear').addEventListener('click', () => (inSettings() ? leaveSettings(true) : openSettings()));
  $('back').addEventListener('click', () => leaveSettings(true));
}

addEventListener('keydown', (event) => {
  if (event.key === 'Escape' && inSettings() && !document.querySelector('dialog[open]')) {
    event.preventDefault();
    leaveSettings(true);
    return;
  }
  // The Mac window has these in its menu. Alt is left alone: AltGr types
  // letters with it, for example ó and ń.
  if (document.body.classList.contains('titlebar')) return;
  if (!(mac ? event.metaKey : event.ctrlKey) || event.altKey || event.shiftKey) return;
  // Keyboards without Latin letters go by the place of the key.
  const key = /^[!-~]$/.test(event.key) ? event.key.toLowerCase() : { KeyN: 'n', KeyO: 'o', Comma: ',' }[event.code];
  if (!Object.hasOwn(shortcuts, key ?? '')) return;
  event.preventDefault(); // the browser has its own
  if (!event.repeat) shortcut(key);
});

// The preview and the H5P editor keep their keys, so they pass this one on.
addEventListener('message', (event) => {
  if (event.data?.type !== 'settings' || document.body.classList.contains('titlebar')) return;
  if ([$('player'), $('h5p')].some((frame) => frame && event.source === frame.contentWindow)) shortcut(',');
});
