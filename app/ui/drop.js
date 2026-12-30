'use strict';
// Files that are dragged into the window. An .h5p file opens. Pictures, videos
// and recordings go to the place under the pointer that takes them, otherwise
// to the first one on the page. See takes.

const dropKinds = { png: 'image', jpg: 'image', jpeg: 'image', gif: 'image', mp4: 'video', webm: 'video', mp3: 'audio', m4a: 'audio', ogg: 'audio', wav: 'audio', h5p: 'h5p' };
const dropKind = (name) => dropKinds[name.split('.').pop().toLowerCase()];

const sendFile = async (path, file) => {
  const response = await fetch(`${path}?name=${encodeURIComponent(file.name)}`, { method: 'POST', headers: { 'X-OpenCourseAuthor': '1' }, body: await file.arrayBuffer() });
  const result = await response.json();
  if (!response.ok) throw new Error(result.message);
  return result;
};

const takerOf = (node, kind) => {
  for (; node; node = node.parentElement) if (takers.get(node)?.[kind]) return node;
  return null;
};

async function dropFiles(files, target) {
  const d = t.drop;
  const known = files.filter((file) => dropKind(file.name));
  const dialog = document.querySelector('dialog[open]');
  if (!known.length) throw new Error(d.unknown);
  const exercise = known.find((file) => dropKind(file.name) === 'h5p');
  if (exercise) {
    if (dialog) return;
    if (mode === 'full' && state.open && !choosing) await collect(false);
    const before = JSON.stringify(state);
    const next = await sendFile('/api/drop/open', exercise);
    if (next.open && JSON.stringify(next) !== before) load(next);
    return;
  }
  if (!state.open || choosing) throw new Error(d.openFirst);
  const kind = dropKind(known[0].name);
  const same = known.filter((file) => dropKind(file.name) === kind);
  let node;
  if (dialog) {
    if (!dialog.matches('.pictures.taking') || kind !== 'image') return;
  } else {
    node = takerOf(target, kind) || [...document.querySelectorAll('#work *')].find((one) => takers.get(one)?.[kind]);
    if (!node) throw new Error(d.noPlace);
  }
  const added = [];
  for (const file of same) added.push({ ...await sendFile('/api/drop', file), copyright: { license: 'U' } });
  if (dialog) dialog.dispatchEvent(new CustomEvent('files', { detail: added }));
  else await takers.get(node)[kind](added);
}

// The preview and the H5P editor would keep the files for themselves.
let dragEnd;
const dragging = () => {
  document.body.classList.add('dragging');
  clearTimeout(dragEnd);
  dragEnd = setTimeout(stopDragging, 400); // dragover comes all the time
};
function stopDragging() {
  clearTimeout(dragEnd);
  document.body.classList.remove('dragging');
  document.querySelector('.dropping')?.classList.remove('dropping');
}
addEventListener('message', (event) => {
  if (event.data?.type === 'drag' && event.source === $('player').contentWindow) dragging();
});
const withFiles = (event) => event.dataTransfer?.types.includes('Files');
addEventListener('dragenter', (event) => { if (withFiles(event)) { event.preventDefault(); dragging(); } });
addEventListener('dragover', (event) => {
  if (!withFiles(event)) return;
  event.preventDefault();
  event.dataTransfer.dropEffect = 'copy';
  dragging();
  const place = ['image', 'audio', 'video'].map((kind) => takerOf(event.target, kind)).find(Boolean);
  const old = document.querySelector('.dropping');
  if (old !== place) { old?.classList.remove('dropping'); place?.classList.add('dropping'); }
});
addEventListener('drop', (event) => {
  if (!withFiles(event)) return;
  event.preventDefault();
  stopDragging();
  const files = [...event.dataTransfer.files];
  const target = event.target;
  document.activeElement?.blur(); // takes over the text
  run(async () => {
    tell(t.drop.adding);
    try { await dropFiles(files, target); } finally { $('notice').hidden = true; }
  });
});
