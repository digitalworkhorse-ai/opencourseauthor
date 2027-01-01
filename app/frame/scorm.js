'use strict';
// Runs last in an exercise that was saved as a SCORM package. It reports to the
// learning platform (SCORM 1.2, or 2004 if the package says so): the score in percent, whether the exercise is
// done, and where the learner was. Without a platform it does nothing.
(function () {
  const modern = !!window.scorm2004;
  const name = modern ? 'API_1484_11' : 'API';
  const search = (start) => {
    try {
      for (let win = start, i = 0; win && i < 20; win = win.parent, i++) {
        if (win[name]) return win[name];
        if (win.parent === win) return null;
      }
    } catch { /* a page from another address */ }
    return null;
  };
  let opener = null;
  try { opener = window.opener || window.top.opener; } catch { /* another address */ }
  const api = search(window) || (opener && search(opener));
  const ask = (method, ...values) => String(api[(modern ? '' : 'LMS') + method](...values) ?? '');
  if (!api || ask('Initialize', '') !== 'true') return;

  // Long states repeat themselves a lot, so they are stored as LZW: two
  // characters for each code of 12 bits.
  const letters = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
  const table = () => Array.from({ length: 256 }, (_, i) => String.fromCharCode(i));
  const pack = (text) => {
    const bytes = Array.from(new TextEncoder().encode(text), (n) => String.fromCharCode(n));
    const codes = new Map(table().map((part, i) => [part, i]));
    let out = '~', part = '';
    const write = () => { const n = codes.get(part); out += letters[n >> 6] + letters[n & 63]; };
    for (const next of bytes) {
      if (codes.has(part + next)) { part += next; continue; }
      write();
      if (codes.size < 4096) codes.set(part + next, codes.size);
      part = next;
    }
    if (part) write();
    return out;
  };
  const unpack = (text) => {
    if (text[0] !== '~') return text;
    const parts = table();
    let out = '', last = '';
    for (let i = 1; i < text.length; i += 2) {
      const n = letters.indexOf(text[i]) << 6 | letters.indexOf(text[i + 1]);
      const part = parts[n] ?? last + last[0];
      if (last && parts.length < 4096) parts.push(last + part[0]);
      out += last = part;
    }
    return new TextDecoder().decode(Uint8Array.from(out, (c) => c.charCodeAt(0)));
  };

  // The names in SCORM 2004 of the values that are used here.
  const names = { 'cmi.core.lesson_mode': 'cmi.mode', 'cmi.core.lesson_status': 'cmi.completion_status' };
  const named = (key) => (modern ? names[key] || key.replace('cmi.core.', 'cmi.') : key);
  const get = (key) => ask('GetValue', named(key));
  const mode = get('cmi.core.lesson_mode');
  const readOnly = mode === 'browse' || mode === 'review';
  const set = (key, value) => { if (!readOnly) ask('SetValue', named(key), String(value)); };
  const started = Date.now();
  let status = get('cmi.core.lesson_status');
  let done = ['completed', 'passed', 'failed'].includes(status);
  let best = parseFloat(get('cmi.core.score.raw')); // a second try never costs points
  if (!done) set('cmi.core.lesson_status', status = 'incomplete');

  const report = (score, max) => {
    if (!(max > 0) || !(score >= 0)) return;
    const percent = Math.round(Math.min(score / max, 1) * 10000) / 100;
    if (percent <= best) return;
    best = percent;
    set('cmi.core.score.min', 0);
    set('cmi.core.score.max', 100);
    set('cmi.core.score.raw', percent);
    if (modern) set('cmi.score.scaled', percent / 100);
  };
  const finish = () => {
    if (!done) set('cmi.core.lesson_status', status = 'completed');
    done = true;
  };

  // Safari sends nothing while a page closes, so time and exit go along each time.
  const commit = () => {
    if (readOnly) return;
    const seconds = Math.round((Date.now() - started) / 1000);
    const two = (n) => String(Math.floor(n)).padStart(2, '0');
    set('cmi.core.session_time', modern ? `PT${seconds}S` : `${two(seconds / 3600).padStart(4, '0')}:${two(seconds / 60 % 60)}:${two(seconds % 60)}`);
    // SCORM 2004 would forget the state and the score of a finished exercise.
    set('cmi.core.exit', done && !modern ? '' : 'suspend');
    ask('Commit', '');
  };

  // H5P saves the state by itself. It ends up here instead of on a server.
  const state = unpack(get('cmi.suspend_data'));
  const content = H5PIntegration.contents['cid-1'];
  try {
    if (state) { JSON.parse(state); content.contentUserData[0].state = state; }
  } catch { /* from another program */ }
  H5PIntegration.saveFreq = 5;
  let last = state;
  H5P.setUserData = (id, type, value, options) => {
    if (type !== 'state' || options?.subContentId) return;
    const text = JSON.stringify(value) ?? '';
    if (text === last) return;
    reportTotal();
    last = text;
    // SCORM 1.2 has room for 4096 characters, 2004 for 64000. An older state is better than none.
    const room = modern ? 64000 : 4096;
    const small = text.length > room ? pack(text) : text;
    if (small.length <= room) set('cmi.suspend_data', small);
    commit();
  };

  const total = () => {
    let score = 0, max = 0;
    for (const instance of H5P.instances) {
      try {
        max += instance.getMaxScore?.() || 0;
        score += instance.getScore?.() || 0;
      } catch { /* not ready for that */ }
    }
    return [score, max];
  };
  // Some types report "completed" only once, so a better second try would be lost.
  const reportTotal = () => {
    const [score, max] = total();
    if (score > 0) report(score, max); // no zero for a short look
  };
  const save = () => {
    let state;
    try { state = H5P.instances[0]?.getCurrentState?.(); } catch { /* not ready for that */ }
    if (state !== undefined) H5P.setUserData(0, 'state', state);
  };
  let soon;
  const saveSoon = () => {
    clearTimeout(soon);
    soon = setTimeout(save, 300);
  };
  H5P.externalDispatcher.on('initialized', () => {
    // With nothing to solve, reading it is enough. These two have an end.
    if (total()[1] === 0 && !/^H5P\.(BranchingScenario|PersonalityQuiz) /.test(content.library)) finish();
    // A book is done when all its chapters are, also if nobody hands it in.
    H5P.instances[0]?.on?.('bookCompleted', ({ data }) => {
      if (!data?.completed) return;
      report(...total());
      finish();
      commit();
    });
    // A personality quiz has no points. It is done when it shows its result.
    H5P.instances[0]?.on?.('personality-quiz-answer', () => setTimeout(() => {
      const [quiz] = H5P.instances;
      if (quiz.answered < quiz.numQuestions) return;
      finish();
      commit();
    }));
    // A video without a page for the answers reports nothing at its end.
    for (const { video } of H5P.instances) {
      video?.on?.('stateChange', ({ data }) => {
        if (data === H5P.Video.PAUSED) saveSoon();
        if (data !== H5P.Video.ENDED) return;
        report(...total());
        finish();
        commit();
      });
    }
    commit();
  });
  H5P.externalDispatcher.on('xAPI', (event) => {
    saveSoon();
    const { verb, object, context } = event.data.statement;
    // Parts of an exercise report too. Only the whole exercise counts. The
    // chapters of a book do not name it as their parent.
    if (context?.contextActivities?.parent?.[0]?.id || /[?&]subContentId=/.test(object.id) || !/\/(answered|completed)$/.test(verb.id)) return;
    report(event.getScore(), event.getMaxScore());
    finish();
    commit();
  });

  const leave = () => {
    save();
    reportTotal();
    commit();
  };
  let left = false;
  addEventListener('beforeunload', () => { if (!left) leave(); }); // ILIAS can still send now, but not later
  addEventListener('pagehide', () => {
    if (left) return;
    leave();
    left = true;
    ask(modern ? 'Terminate' : 'Finish', '');
  });
})();
