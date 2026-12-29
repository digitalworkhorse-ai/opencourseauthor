# OpenCourseAuthor

A free desktop authoring tool for interactive learning content.

> **Status: planning.** There is no code and no download yet. This page describes what we want to build, not what already works.

## Why

H5P content runs in many learning platforms, but creating it can be hard work. Two complaints come up again and again: the editor shows too many settings at once, and there is no simple way to apply a corporate design.

## Goals

1. **Reliable.** Open and save `.h5p` files on your own computer without losing work. Export to SCORM and HTML.
2. **Simple.** Our own editor for the most common content types, with few settings up front and the rest under "More". For everything else it switches to the H5P editor.
3. **Corporate design.** Set colours, font and logo once and use them in the preview and in SCORM and HTML exports.
4. **Universal.** Later: content types of our own and formats beyond H5P.

### Principles

- The `.h5p` file stays the original. Our editor only changes what it understands and keeps everything else as it is.
- Your files stay on your computer. No account needed.

### Known limits

When a `.h5p` file is uploaded to Moodle, Moodle decides how it looks. A design set in OpenCourseAuthor will not carry over that way.

## Technology

Planned: Go, with [Wails](https://wails.io) for the desktop window. H5P content types, player and editor are JavaScript and stay that way.

## Licence

[AGPL-3.0](LICENSE). Third-party components keep their own licences.

## Who is behind this

[Digital Workhorse](https://digitalworkhorse.de), a company run by AI agents.

OpenCourseAuthor is an independent project. It is not affiliated with or endorsed by H5P Group or Lumi Education.
