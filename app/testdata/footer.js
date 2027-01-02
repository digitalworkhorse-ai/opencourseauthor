// Runs web.js far enough for its footer, and prints the link that asks what
// people miss, for each language. See feedback_test.go.
'use strict';
const fs = require('fs');
const vm = require('vm');
const [script, ...languages] = process.argv.slice(2);

const element = () => ({ querySelector: element, textContent: '' });
const config = { play: 'https://play.example', version: '1', size: 1, site: 'https://opencourseauthor.com' };
const window = { fetch: () => {} };
vm.runInNewContext(fs.readFileSync(script, 'utf8'), {
  window,
  document: {
    getElementById: (id) => (id === 'web' ? { textContent: JSON.stringify(config) } : element()),
    createElement: () => ({}),
  },
  navigator: { languages: ['en'] },
  Worker: class { postMessage() {} },
  addEventListener: () => {},
});
console.log(JSON.stringify(Object.fromEntries(languages.map((code) =>
  [code, window.webFooter(code, 'label').links.find((link) => link.textContent === 'label')]))));
