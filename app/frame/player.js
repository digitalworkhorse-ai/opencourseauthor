'use strict';
// Tells the program where a video or a presentation in the preview stands, and
// jumps to a place.
(function () {
  // Starts where the last preview was. This runs before H5P reads the content.
  const at = Math.floor(Number(new URLSearchParams(location.search).get('at')));
  const preview = H5PIntegration.contents['cid-1'];
  if (at > 0 && preview.library.startsWith('H5P.InteractiveVideo ')) {
    const content = JSON.parse(preview.jsonContent);
    content.override = { ...content.override, startVideoAt: at };
    preview.jsonContent = JSON.stringify(content);
  }

  if (at > 0 && preview.library.startsWith('H5P.CoursePresentation ')) {
    preview.contentUserData = [{ state: JSON.stringify({ progress: at }) }];
    H5PIntegration.saveFreq = 86400; // H5P ignores the state without it, nothing is saved
  }

  // The program takes files that are dragged into its window.
  addEventListener('dragenter', (event) => {
    if (event.dataTransfer?.types.includes('Files')) window.parent.postMessage({ type: 'drag' }, '*');
  });
  addEventListener('dragover', (event) => event.preventDefault());
  addEventListener('drop', (event) => { if (event.dataTransfer?.types.includes('Files')) event.preventDefault(); });

  let slide;
  setInterval(() => {
    const number = (window.H5P?.instances || []).find((i) => i.jumpToSlide)?.currentSlideIndex;
    if (number === undefined || number === slide) return;
    if (slide !== undefined) window.parent.postMessage({ type: 'slide', number }, '*');
    slide = number;
  }, 200);

  const find = () => (window.H5P?.instances || []).find((i) => i.video?.getCurrentTime && i.interactions);
  let last;
  setInterval(() => {
    const video = find()?.video;
    const duration = video?.getDuration();
    if (!duration || document.readyState !== 'complete') return;
    const time = video.getCurrentTime() || 0;
    if (last === undefined) window.parent.postMessage({ type: 'length', duration }, '*'); // nobody moved it yet
    else if (Math.abs(time - last) < 0.05) return;
    else window.parent.postMessage({ type: 'time', time, duration }, '*');
    last = time;
  }, 200);
  addEventListener('message', (event) => {
    if (event.source !== window.parent || event.data?.type !== 'jump') return;
    const player = find();
    if (!player) return;
    player.play();
    player.seek(event.data.time, { force: true });
  });

  // Ctrl+, opens the settings of the program, also while the cursor is here.
  addEventListener('keydown', (event) => {
    if (!event.ctrlKey || event.altKey || event.shiftKey || event.key !== ',') return;
    event.preventDefault();
    window.parent.postMessage({ type: 'settings' }, '*');
  });
})();
