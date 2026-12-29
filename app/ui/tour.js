'use strict';
// The introduction: people build a first exercise in the real program, with a
// hint next to the field that comes next.

let tour; // running introduction

const written = (html) => !!plainText(html);
const tourSteps = [
  { name: 'question', target: () => document.querySelector('.question textarea'), done: (c) => written(c.question) },
  { name: 'answers', target: () => [...document.querySelectorAll('.answer textarea')].slice(0, 2), done: (c) => (c.answers || []).filter((a) => written(a.text)).length > 1 },
  { name: 'tick', target: () => [...document.querySelectorAll('.answer .tick')].slice(0, 2), done: (c) => (c.answers || []).some((a) => a.correct) },
  { name: 'preview', target: () => $('player') },
  { name: 'save', target: () => $('save') },
];

// The moving picture on the welcome page: written on the left, there on the right.
const welcomeScene = () => drawing(400, 170, [
  bar(6, 8, 190, 154, 'paper'), stroke('M42 8v154', 'margin'),
  stroke('M56 38h110', 'bold write one'), stroke('M56 76h84', 'write two'), stroke('M56 108h66', 'write three'),
  bar(17, 69, 14, 14), bar(17, 101, 14, 14), stroke('M19 75.5l4 4.5 9-11', 'tick write four'),
  stroke('M214 85h24M230 77l8 8-8 8', 'soft'),
  bar(262, 8, 104, 154, 'paper'), stroke('M276 36h70', 'bold show one'), bar(276, 56, 76, 22, 'show two'), bar(276, 86, 76, 22, 'show three'),
  bar(276, 122, 40, 18, 'solid show four'),
]);

function startTour() {
  if (tour) return;
  const words = t.tour;
  const dialog = el('dialog', { className: 'welcome' });
  let go = false;
  dialog.addEventListener('close', () => {
    dialog.remove();
    call('/api/toured', {}).catch((error) => showError(error.message));
    if (go) runTour();
  });
  dialog.append(welcomeScene(), el('h2', { textContent: words.title }), el('p', { textContent: words.text }),
    el('div', { className: 'buttons' }, button({ className: 'primary', textContent: words.go }, () => { go = true; dialog.close(); }),
      button({ textContent: words.skip }, () => dialog.close())));
  document.body.append(dialog);
  dialog.showModal();
}
window.startTour = startTour;

const runTour = () => run(async () => {
  if (mode === 'full' && state.open && !choosing) await collect(false);
  ({ types, languages: typeLanguages } = await call('/api/types'));
  const before = JSON.stringify(state);
  const next = await call('/api/new', { library: typeLibrary('MultiChoice'), title: t.tour.exercise, language: lang });
  if (!next.open || JSON.stringify(next) === before) return;
  load(next);
  const ring = el('div', { className: 'ring' });
  const bubble = el('div', { className: 'bubble', role: 'status' });
  document.body.append(ring, bubble);
  tour = { ring, bubble, step: -1, timer: setInterval(placeTour, 120) };
  nextStep();
});

function endTour() {
  if (!tour) return;
  clearInterval(tour.timer);
  tour.ring.remove();
  tour.bubble.remove();
  tour = undefined;
}

function nextStep() {
  tour.step++;
  const step = tourSteps[tour.step];
  if (!step) { endTour(); return; }
  const [title, text] = t.tour[step.name];
  const last = tour.step === tourSteps.length - 1;
  tour.bubble.replaceChildren(
    el('p', { className: 'note', textContent: `${tour.step + 1} / ${tourSteps.length}` }),
    el('h2', { textContent: title }), el('p', { textContent: text }),
    el('div', { className: 'buttons' }, button({ className: 'primary', textContent: last ? t.tour.done : t.tour.next }, nextStep),
      ...(last ? [] : [button({ className: 'all', textContent: t.tour.stop }, endTour)])));
  tour.bubble.classList.remove('enter');
  void tour.bubble.offsetWidth; // starts the animation again
  tour.bubble.classList.add('enter');
  if (step.name === 'question' || step.name === 'answers') [step.target()].flat()[0]?.focus();
  placeTour();
}

// Goes on by itself when the user has done what the hint says.
function tourProgress() {
  if (!tour) return;
  const step = tourSteps[tour.step];
  if (step.done?.(state.content)) nextStep();
}

function placeTour() {
  if (!state.open || choosing || mode !== 'simple' || kindOf() !== 'H5P.MultiChoice') { endTour(); return; }
  const boxes = [tourSteps[tour.step].target()].flat().filter(Boolean).map((node) => node.getBoundingClientRect());
  if (!boxes.length) return;
  const left = Math.min(...boxes.map((b) => b.left)) - 6;
  const top = Math.min(...boxes.map((b) => b.top)) - 6;
  const right = Math.max(...boxes.map((b) => b.right)) + 6;
  const bottom = Math.max(...boxes.map((b) => b.bottom)) + 6;
  Object.assign(tour.ring.style, { left: `${left}px`, top: `${top}px`, width: `${right - left}px`, height: `${bottom - top}px` });
  const { offsetWidth: width, offsetHeight: height } = tour.bubble;
  const clamp = (value, max) => Math.max(12, Math.min(value, max - 12));
  const below = bottom + 14 + height < innerHeight;
  const beside = !below && left - width - 14 > 12;
  tour.bubble.style.left = `${clamp(beside ? left - width - 14 : left, innerWidth - width)}px`;
  tour.bubble.style.top = `${clamp(below ? bottom + 14 : beside ? top + 40 : top - height - 14, innerHeight - height)}px`;
}
