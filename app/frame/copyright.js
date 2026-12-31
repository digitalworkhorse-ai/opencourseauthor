'use strict';
// Runs in the frame with the forms of the H5P editor.
// The program once stored public domain pictures with the license "CC0 1.0" or
// "CC PDM". The copyright of a file knows these only as versions of "PD": the
// form stops at "CC0 1.0", and it rewrites "CC PDM" as soon as it opens. So it
// gets them as versions, and the file keeps what it has until somebody chooses.
(function () {
  const addCopyright = H5PEditor.File.addCopyright;
  H5PEditor.File.addCopyright = function (field, $dialog, setCopyright) {
    const copyright = field.copyright;
    const license = copyright?.license;
    if (license !== 'CC0 1.0' && license !== 'CC PDM') {
      addCopyright(field, $dialog, setCopyright);
      return;
    }
    const had = 'version' in copyright, version = copyright.version;
    Object.assign(copyright, { license: 'PD', version: license });
    addCopyright(field, $dialog, setCopyright);
    copyright.license = license;
    if (had) copyright.version = version;
    else delete copyright.version;
    // Choosing only another version has to bring the license along.
    const chosen = $dialog.find('.field-name-version select');
    chosen.on('change', () => {
      if (copyright.license === license) copyright.license = 'PD';
    });
  };
})();
