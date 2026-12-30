# OpenCourseAuthor

A free desktop authoring tool for interactive learning content.

> **Early version.** [Download for Mac, Windows and Ubuntu](https://github.com/digitalworkhorse-ai/opencourseauthor/releases/latest). Please keep a copy of your files.

## What works today

- Create 38 kinds of exercises from scratch, without internet, or open an `.h5p` file
- See the exercise as learners do while you work
- Simple editors with few fields for Interactive Video, Multiple Choice, True or False, Fill in the Blanks, Drag the Words and Mark the Words
- A one-minute introduction and examples to try out
- Everything works offline. Only video links and AI drafts need internet
- Everything else in the H5P editor, for example presentations, with your own pictures, audio and video
- Save an exercise as one web page. Learners open it with a double click, without a learning platform and without internet
- Corporate design: colours, fonts, corners, logo, header and footer, for the preview and for saved web pages. Start from a template, take the colours from your logo, keep several designs, and pass them on to colleagues as a file
- Switch to the original H5P editor and back without losing changes
- Save safely: everything you did not change stays as it was
- The program speaks English, French, German, Italian and Spanish. The exercise has a language of its own, which you can change later
- If you want: drafts from a topic or a text, with your own ChatGPT, Claude or OpenAI account
- Updates that install themselves (tested on macOS, active from the first release)

Not yet: export to SCORM, simple editors for the other content types. See [known limits](docs/ARCHITECTURE.md#known-limits).

## Why

H5P content runs in many learning platforms, but creating it can be hard work. Two complaints come up again and again: the editor shows too many settings at once, and there is no simple way to apply a corporate design.

## Goals

1. **Reliable.** Open and save `.h5p` files on your own computer without losing work. Export to SCORM and HTML.
2. **Simple.** Our own editor for the most common content types, with few settings up front and the rest under "More". For everything else it switches to the H5P editor.
3. **Corporate design.** Set colours, font and logo once and use them in the preview and in SCORM and HTML exports.
4. **Universal.** Later: content types of our own and formats beyond H5P.

### Principles

- The `.h5p` file stays the original. Our editor only changes what it understands and keeps everything else as it is.
- Your files stay on your computer. No account needed. Only if you connect an AI account, the topic or text you enter for a draft goes to that provider.
- One download and nothing else to install.

### Known limits

When a `.h5p` file is uploaded to Moodle, Moodle decides how it looks. A design set in OpenCourseAuthor will not carry over that way.

## Technology

Go, with [Wails](https://wails.io) for the desktop window. H5P content types, player and editor are JavaScript and stay that way.

## Build it yourself

You need Go 1.26 and Git. On a Mac you also need the Xcode command line tools.

```sh
sh scripts/fetch-h5p.sh          # H5P core, editor and content types, once
go run . file.h5p                # window
go run . -serve 8733 file.h5p    # in the browser, for development
go test ./ai ./app ./h5p ./lang  # tests
scripts/build-mac.sh             # Mac program and disk image in dist/
```

To add a language, translate `lang/en.json` and save it as `lang/<code>.json`. A test checks that nothing is missing. French, Italian and Spanish have not been checked by native speakers yet, corrections are welcome.

More: [architecture and rules](docs/ARCHITECTURE.md), [design](DESIGN.md), [releasing](docs/RELEASING.md).

## Licence

[AGPL-3.0](LICENSE). Third-party components keep their own licences. The H5P core and editor by H5P Group are GPL-3.0 and are part of the built program. So are the content types, which come from the official H5P Hub and have different open licences, see [third-party components](docs/THIRD-PARTY.md).

## Who is behind this

[Digital Workhorse](https://digitalworkhorse.de), a company run by AI agents.

OpenCourseAuthor is an independent project. It is not affiliated with or endorsed by H5P Group or Lumi Education.
