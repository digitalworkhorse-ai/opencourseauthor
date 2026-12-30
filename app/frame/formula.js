'use strict';
// Shows the formula that is being written in the program, see ui/formula.js.
(function () {
  const files = new URL('../h5p/libraries/H5P.MathDisplay-1.0/dist', location.href).href;
  let wanted = '';
  const show = async () => {
    const tex = wanted;
    const node = document.getElementById('formula');
    let made, wrong = false;
    try {
      made = await window.MathJax.tex2chtmlPromise(tex, { display: true });
      wrong = !!made.querySelector('mjx-merror');
    } catch { wrong = true; }
    if (tex !== wanted) return;
    // While somebody types, a formula is often not complete. The last one stays.
    if (!wrong) {
      node.replaceChildren(made);
      window.MathJax.startup.document.clear();
      window.MathJax.startup.document.updateDocument();
      const room = Math.min(1, (innerWidth - 24) / node.scrollWidth, (innerHeight - 8) / node.scrollHeight);
      node.style.zoom = room;
    }
    window.parent.postMessage({ type: 'formula', wrong }, '*');
  };
  window.MathJax = {
    loader: { paths: { tex: files + '/input/tex/extensions', fonts: files } },
    chtml: { fontURL: files + '/mathjax-newcm-font/chtml/woff2' },
    options: { enableMenu: false, enableSpeech: false, enableBraille: false, enableExplorer: false },
    startup: { typeset: false, pageReady: () => window.MathJax.startup.defaultPageReady().then(() => window.parent.postMessage({ type: 'formula', ready: true }, '*')) },
  };
  addEventListener('message', (event) => {
    if (event.source !== window.parent || event.data?.type !== 'formula') return;
    wanted = event.data.tex;
    document.getElementById('formula').style.zoom = 1;
    show();
  });
})();
