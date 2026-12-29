'use strict';
// Tells the program where a video in the preview stands, and jumps to a place.
(function () {
  // Starts where the last preview was. This runs before H5P reads the content.
  const at = Math.floor(Number(new URLSearchParams(location.search).get('at')));
  const preview = H5PIntegration.contents['cid-1'];
  if (at > 0 && preview.library.startsWith('H5P.InteractiveVideo ')) {
    const content = JSON.parse(preview.jsonContent);
    content.override = { ...content.override, startVideoAt: at };
    preview.jsonContent = JSON.stringify(content);
  }

  const find = () => (window.H5P?.instances || []).find((i) => i.video?.getCurrentTime && i.interactions);
  let last;
  setInterval(() => {
    const video = find()?.video;
    const duration = video?.getDuration();
    if (!duration) return;
    const time = video.getCurrentTime() || 0;
    if (last === undefined) last = time; // where it starts, nobody moved it yet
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
})();
