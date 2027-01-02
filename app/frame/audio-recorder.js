'use strict';
// Audio Recorder 1.0 focuses Download as soon as the learner presses Done.
// The worker supplies the WAV later. An empty link reloads the exercise.
(function () {
  // Audio Recorder 1.0 uses stop() for both Pause and Done. Only Done
  // requests a WAV. At that point the worker has the samples it needs.
  // Don't keep the input live until its reply, which might never arrive.
  const Recorder = H5P.AudioRecorder;
  if (typeof Recorder === 'function') {
    H5P.AudioRecorder = class extends Recorder {
      constructor(...args) {
        super(...args);
        const capture = this.recorder;
        const encode = capture?.getWavURL;
        if (typeof encode !== 'function') return;
        capture.getWavURL = function (...args) {
          const stream = this.stream;
          try {
            return encode.apply(this, args);
          } finally {
            for (const track of stream?.getAudioTracks?.() ?? []) track.stop();
          }
        };
      }
    };
  }

  const viewSelector = '.h5p-audio-recorder-view';
  const waiting = H5PIntegration.libraryConfig['H5P.AudioRecorder'].preparing;
  const labels = new WeakMap();
  const retries = new WeakMap();
  const ready = view => {
    const player = view.querySelector('.h5p-audio-recorder-player audio');
    return player?.getAttribute('src')?.trim() || player?.querySelector('source')?.getAttribute('src')?.trim();
  };

  function update(view) {
    const button = view.querySelector('.button-row .button-download');
    const pending = button && !ready(view);
    // Retry reuses the worker. Starting another take now would deliver
    // the discarded WAV to both takes. Retry alone never waits (e.g. on error).
    const retry = view.querySelector('.button-row .h5p-theme-retry');
    if (retry && pending && !retry.disabled) {
      retries.set(retry, retry.getAttribute('aria-description'));
      retry.setAttribute('aria-description', waiting);
      retry.disabled = true;
    } else if (retry && !pending && retries.has(retry)) {
      const description = retries.get(retry);
      retries.delete(retry);
      if (description === null) retry.removeAttribute('aria-description');
      else retry.setAttribute('aria-description', description);
      retry.disabled = false;
    }

    if (!button) return;
    const label = button.querySelector('.h5p-theme-label');
    if (pending) {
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
    const action = event.target.closest?.('.button-row .button-download, .button-row .h5p-theme-retry');
    const view = action?.closest(viewSelector);
    if (!view || !view.querySelector('.button-row .button-download') || ready(view)) return;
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
