'use strict';
// Audio Recorder 1.0 focuses Download as soon as the learner presses Done.
// The worker supplies the WAV later. An empty link reloads the exercise.
(function () {
  const viewSelector = '.h5p-audio-recorder-view';
  const waiting = H5PIntegration.libraryConfig['H5P.AudioRecorder'].preparing;
  const labels = new WeakMap();
  const ready = view => {
    const player = view.querySelector('.h5p-audio-recorder-player audio');
    return player?.getAttribute('src')?.trim() || player?.querySelector('source')?.getAttribute('src')?.trim();
  };

  function update(view) {
    const button = view.querySelector('.button-row .button-download');
    if (!button) return;
    const label = button.querySelector('.h5p-theme-label');
    if (!ready(view)) {
      if (labels.has(button)) return;
      labels.set(button, { text: label?.textContent, name: button.getAttribute('aria-label') });
      // Keep the focus H5P placed here so keyboard users can try again.
      button.setAttribute('aria-disabled', 'true');
      button.setAttribute('aria-busy', 'true');
      button.setAttribute('aria-label', waiting);
      if (label) label.textContent = waiting;
    } else if (labels.has(button)) {
      const { text, name } = labels.get(button);
      labels.delete(button);
      if (label && text !== undefined) label.textContent = text;
      if (name === null) button.removeAttribute('aria-label');
      else button.setAttribute('aria-label', name);
      button.removeAttribute('aria-disabled');
      button.removeAttribute('aria-busy');
    }
  }

  // A column can contain several recorders. Only the player inside the
  // same view belongs to this take. Check it at activation time as well.
  document.addEventListener('click', event => {
    const view = event.target.closest?.('.button-row .button-download')?.closest(viewSelector);
    if (!view || ready(view)) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    update(view);
  }, true);
  new MutationObserver(changes => {
    const views = new Set();
    for (const { target } of changes) {
      const view = target.closest?.(viewSelector);
      if (view) views.add(view);
    }
    views.forEach(update);
  }).observe(document.documentElement, { subtree: true, childList: true, attributeFilter: ['src'] });
})();
