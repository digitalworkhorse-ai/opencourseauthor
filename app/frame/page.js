'use strict';
// Runs first in an exercise that was saved as a web page. All files are in the
// page as text. H5P asks for them by address, and gets them from here.
(function () {
  const base = 'https://opencourseauthor.invalid/'; // this address never exists
  const urls = {};
  const find = (address) => {
    const name = decodeURI(address.slice(base.length)).replace(/[?#].*$/, '');
    if (!(name in urls)) {
      const node = document.querySelector(`script[data-file="${CSS.escape(name)}"]`);
      if (!node) return address;
      const text = atob(node.textContent);
      const bytes = new Uint8Array(text.length);
      for (let i = 0; i < text.length; i++) bytes[i] = text.charCodeAt(i);
      const { type } = node.dataset;
      const data = type.startsWith('text/css') ? swap(new TextDecoder().decode(bytes)) : bytes;
      urls[name] = URL.createObjectURL(new Blob([data], { type }));
      node.remove();
    }
    return urls[name];
  };
  const swap = (value) => {
    if (typeof value !== 'string' || !value.includes(base)) return value;
    const whole = value.startsWith(base) && !value.includes('<') ? find(value) : value;
    return whole !== value ? whole : value.replace(/https:\/\/opencourseauthor\.invalid\/[^"'()\s<>&]+/g, find);
  };

  const wrap = (prototype, property) => {
    const { get, set, ...rest } = Object.getOwnPropertyDescriptor(prototype, property);
    Object.defineProperty(prototype, property, { ...rest, get, set(value) { set.call(this, swap(value)); } });
  };
  for (const type of [HTMLImageElement, HTMLMediaElement, HTMLSourceElement, HTMLTrackElement, HTMLScriptElement]) wrap(type.prototype, 'src');
  wrap(HTMLVideoElement.prototype, 'poster');
  wrap(HTMLAnchorElement.prototype, 'href');
  wrap(HTMLLinkElement.prototype, 'href');
  wrap(Element.prototype, 'innerHTML');
  wrap(CSSStyleDeclaration.prototype, 'cssText');
  const { setAttribute } = Element.prototype;
  Element.prototype.setAttribute = function (name, value) { setAttribute.call(this, name, swap(value)); };
  const { insertAdjacentHTML } = Element.prototype;
  Element.prototype.insertAdjacentHTML = function (where, html) { insertAdjacentHTML.call(this, where, swap(html)); };
  const { open } = XMLHttpRequest.prototype;
  XMLHttpRequest.prototype.open = function (method, address, ...more) { return open.call(this, method, swap(String(address)), ...(more.length ? more : [true])); };
  const load = window.fetch;
  window.fetch = (what, options) => load(swap(what), options);
  const { Audio, Worker } = window;
  window.Audio = function (address) { return address === undefined ? new Audio() : new Audio(swap(address)); };
  window.Audio.prototype = Audio.prototype;
  window.Worker = function (address, options) { return new Worker(swap(String(address)), options); };
  window.Worker.prototype = Worker.prototype;
  // Pictures that are set as a style.
  new MutationObserver((changes) => {
    for (const { target } of changes) {
      const style = target.getAttribute('style');
      if (style?.includes(base)) target.setAttribute('style', style);
    }
  }).observe(document.documentElement, { subtree: true, attributes: true, attributeFilter: ['style'] });

  for (const node of document.querySelectorAll('script[type="text/x-style"]')) {
    const style = document.createElement('style');
    style.textContent = swap(node.textContent);
    node.replaceWith(style);
  }
})();
