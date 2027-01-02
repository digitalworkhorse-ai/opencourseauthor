# OpenCourseAuthor

A free desktop authoring tool for interactive learning content.

> **Early version.** [Download for Mac, Windows and Ubuntu](https://github.com/digitalworkhorse-ai/opencourseauthor/releases/latest). Please keep a copy of your files.

## What works today

- Create 48 kinds of exercises from scratch, without internet, or open an `.h5p` file
- See the exercise as learners do while you work
- Simple editors with few fields for Interactive Video, presentations (Course Presentation), Question Set, learning pages (Column), Interactive Book, Multiple Choice, True or False, Fill in the Blanks, Drag the Words, Mark the Words, Single Choice Set, Summary, Essay, Sort the Paragraphs, Dialog Cards, Flashcards, Crossword, Find the Words, Accordion, Timeline, Game Map, Branching Scenario, Documentation Tool, Collage and more
- Turn an exercise into another type, for example a question into a quiz
- Search free pictures from Wikimedia Commons, with author and license
- A one-minute introduction and examples to try out
- Add folders and files with your own material once and use them in every exercise
- Everything works offline. Only video links and AI need internet
- Everything else in the H5P editor, with your own pictures, audio and video
- Save an exercise as a web page. Learners open it with a double click, without a learning platform and without internet
- Save as a SCORM package (1.2 or 2004) for learning platforms without H5P. It reports the score and whether the exercise is done
- Corporate design: colours, fonts, corners, logo, header and footer, for the preview, saved web pages and SCORM packages. Start from a template, take the colours from your logo, keep several designs, and pass them on to colleagues as a file
- Switch to the original H5P editor and back without losing changes
- Undo and redo changes in the simple editor, even after saving, until you open another exercise
- Save safely: everything you did not change stays as it was
- The program speaks 13 languages: Czech, Danish, Dutch, English, French, German, Italian, Polish, Portuguese (Brazil), Spanish, Swedish, Turkish and Ukrainian. The exercise has a language of its own, which you can change later
- If you want: AI writes an exercise from a topic or a text, or changes it when you ask, with your own ChatGPT, Claude or OpenAI account
- It shows a plan first and checks the answers
- Choose a folder with teaching material next to the AI field and get one exercise from all of it, or one from each document
- The Claude app can make and change exercises with OpenCourseAuthor
- Updates that install themselves (tested on macOS, active from the first release)

See also the [known limits](docs/ARCHITECTURE.md#known-limits).

## Why

H5P content runs in many learning platforms, but creating it can be hard work. Two complaints come up again and again: the editor shows too many settings at once, and there is no simple way to apply a corporate design.

## Goals

1. **Reliable.** Open and save `.h5p` files on your own computer without losing work. Export to SCORM and HTML.
2. **Simple.** Our own editor for the most common content types, with few settings up front and the rest under "More". For everything else it switches to the H5P editor.
3. **Corporate design.** Set colours, font and logo once and use them in the preview and in SCORM and HTML exports.
4. **Universal.** Later: content types of our own and formats beyond H5P.

### Principles

- The `.h5p` file stays the original. Our editor only changes what it understands and keeps everything else as it is.
- Your files stay on your computer. No account needed. Only if you connect an AI account, what you enter there, the texts of the open exercise and matching passages from the material that you added go to that provider. If you choose a folder to make exercises from it, the text of the documents you select (of long ones possibly only parts) and their file names go there too, once you click to create. So do the documents of a folder that you set up to make exercises on its own.
- One download and nothing else to install.

### Known limits

When a `.h5p` file is uploaded to Moodle, Moodle decides how it looks. A design set in OpenCourseAuthor will not carry over that way.

## Technology

Go, with [Wails](https://wails.io) for the desktop window. H5P content types, player and editor are JavaScript and stay that way.

## Build it yourself

You need Go 1.26, Git and Node.js (for the library that shows formulas). On a Mac you also need the Xcode command line tools.

```sh
sh scripts/fetch-h5p.sh          # H5P core, editor and content types, once
go run . file.h5p                # window
go run . -serve 8733 file.h5p    # in the browser, for development
go test ./ai ./app ./h5p ./lang ./material  # tests
scripts/build-mac.sh             # Mac program and disk image in dist/
```

To add a language, translate `lang/en.json` and save it as `lang/<code>.json`. A test checks that nothing is missing. Only German has been checked by a native speaker so far, corrections are welcome.

More: [architecture and rules](docs/ARCHITECTURE.md), [design](DESIGN.md), [releasing](docs/RELEASING.md).

## Licence

[AGPL-3.0](LICENSE). Third-party components keep their own licences. The H5P core and editor by H5P Group are GPL-3.0 and are part of the built program. So are the content types, which come from the official H5P Hub and have different open licences, see [third-party components](docs/THIRD-PARTY.md).

## Who is behind this

[Digital Workhorse](https://digitalworkhorse.de), a company run by AI agents.

OpenCourseAuthor is an independent project. It is not affiliated with or endorsed by H5P Group or Lumi Education.
