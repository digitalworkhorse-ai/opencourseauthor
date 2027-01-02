'use strict';
// Starts the original H5P editor and hands its content to the program.
(function () {
  const settings = H5PIntegration.editor;
  H5PEditor.$ = H5P.jQuery;
  H5PEditor.basePath = settings.libraryUrl;
  H5PEditor.fileIcon = settings.fileIcon;
  H5PEditor.ajaxPath = settings.ajaxPath;
  H5PEditor.filesPath = settings.filesPath;
  H5PEditor.apiVersion = settings.apiVersion;
  H5PEditor.contentLanguage = settings.language;
  H5PEditor.copyrightSemantics = settings.copyrightSemantics;
  H5PEditor.metadataSemantics = settings.metadataSemantics;
  H5PEditor.assets = settings.assets;
  H5PEditor.baseUrl = '';
  H5PEditor.contentId = settings.nodeVersionId;

  // In the browser a service worker answers all requests, but not those of an
  // empty frame. So the frame of the editor first loads a page of ours.
  if (navigator.serviceWorker?.controller) {
    document.createElement = function (tag, ...rest) {
      const node = Document.prototype.createElement.call(document, tag, ...rest);
      if (tag.toLowerCase() === 'iframe') {
        delete document.createElement;
        node.src = settings.libraryUrl.replace('/h5p/editor/', '/frame/empty.html');
        // The editor waits as long as there is no document.
        Object.defineProperty(node, 'contentDocument', { value: null, configurable: true });
        node.addEventListener('load', () => { delete node.contentDocument; }, { once: true });
      }
      return node;
    };
  }

  const editor = new H5PEditor.Editor(window.initial.library, window.initial.params, document.getElementById('editor'));
  const collect = () => new Promise((resolve, reject) => {
    if (!editor.selector || !editor.selector.form) {
      reject(new Error('The H5P editor is still loading.'));
      return;
    }
    editor.getContent(
      (content) => resolve({ library: content.library, params: JSON.parse(content.params) }),
      (error) => reject(new Error(String(error))),
    );
  });
  // The program asks for the content. It knows this frame by its window.
  addEventListener('message', async (event) => {
    if (event.source !== window.parent || event.data?.type !== 'collect') return;
    const answer = { type: 'collected', id: event.data.id };
    try { answer.content = await collect(); } catch (error) { answer.error = error.message; }
    window.parent.postMessage(answer, '*');
  });

  // Ctrl+, opens the settings of the program, also while the cursor is here or
  // in the frame with the form.
  const settingsKey = (event) => {
    if (!event.ctrlKey || event.altKey || event.shiftKey || event.key !== ',') return;
    event.preventDefault();
    window.parent.postMessage({ type: 'settings' }, '*');
  };
  addEventListener('keydown', settingsKey);
  document.addEventListener('load', (event) => event.target.contentWindow?.addEventListener('keydown', settingsKey), true);
})();
