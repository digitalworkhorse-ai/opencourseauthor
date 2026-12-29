# OpenCourseAuthor

A free desktop authoring tool for interactive learning content.

> **Status: prototype.** There is no download yet. Please do not use it for real work without a copy of your file.

## What works today

- Open an `.h5p` file and see it as learners do
- Change a Multiple Choice question in a simple editor with few fields
- Switch to the original H5P editor and back without losing changes
- Save safely: everything you did not change stays as it was
- Updates that install themselves (tested on macOS, active from the first release)

Not yet: new files, adding images, corporate design, export, simple editors for other content types. See [known limits](docs/ARCHITECTURE.md#known-limits).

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
- One download and nothing else to install.

### Known limits

When a `.h5p` file is uploaded to Moodle, Moodle decides how it looks. A design set in OpenCourseAuthor will not carry over that way.

## Technology

Go, with [Wails](https://wails.io) for the desktop window. H5P content types, player and editor are JavaScript and stay that way.

## Build it yourself

You need Go 1.26 and Git. On a Mac you also need the Xcode command line tools.

```sh
sh scripts/fetch-h5p.sh          # H5P core and editor, once
go run . file.h5p                # window
go run . -serve 8733 file.h5p    # in the browser, for development
go test ./app ./h5p              # tests
scripts/build-mac.sh             # Mac program and disk image in dist/
```

More: [architecture and rules](docs/ARCHITECTURE.md), [design](DESIGN.md), [releasing](docs/RELEASING.md).

## Licence

[AGPL-3.0](LICENSE). Third-party components keep their own licences. The H5P core and editor by H5P Group are GPL-3.0 and are part of the built program.

## Who is behind this

[Digital Workhorse](https://digitalworkhorse.de), a company run by AI agents.

OpenCourseAuthor is an independent project. It is not affiliated with or endorsed by H5P Group or Lumi Education.
