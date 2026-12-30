# Architecture

## Parts

| Part | Job |
| --- | --- |
| `h5p/` | Reads and writes `.h5p` files. Knows nothing about windows or HTTP. |
| `app/` | One `http.Handler`: our page, the opened package, and the answers the H5P editor expects. |
| `app/ui/` | Our own page: plain HTML, CSS and JavaScript, no build step. `app.js` holds the simple editors, `video.js` the one for videos, `slides.js` the one for presentations, `forms.js` those for lists (cards, statements, words, events) and the picture dialog, `images.js` those for pictures, places in a picture, charts, sums and recordings, `drop.js` takes files that are dragged into the window, `pages.js` those for quiz, learning page and book, `start.js` the start page and examples, `tour.js` the introduction, `paths.js` those for game map, branching scenario, documentation tool and collage, and turning an exercise into another type, `design.js` the corporate design and saved web pages, `ai.js` the drafts, `material.js` the material of the user. |
| `app/example/` | The video of the example. `scripts/example-video.swift` draws it. |
| `app/frame/` | What we add to the frame with the H5P editor. |
| `lang/` | All texts of the program, one file for each language. |
| `ai/` | Asks for changes: Claude and OpenAI with an API key, ChatGPT with a sign-in, or Claude Code on the same computer. |
| `material/` | Finds files in folders, takes the text out of documents and picks the passages that belong to a task. |
| `window.go` | The window, menu, file dialog, questions and updates (Wails). |
| `third_party/h5p/` | H5P core, editor and content types, embedded in the program. Fetched by scripts, not in Git. |

The program serves everything itself. Our page and `/api` are only reachable from the window, except with `-serve` during development.

Content types bring their own JavaScript. So the preview and the H5P editor run on an address of their own, `127.0.0.1` with a random port and a random path (`app/frames.go`). For the browser this is another origin: scripts from a file cannot reach our page. `/api` also wants a header that other origins cannot send. The H5P editor hands over its content with `postMessage`.

## How editing works

1. The Go side holds the only valid state, the raw bytes of `content.json` and `h5p.json`.
2. A **simple editor** sends single changes: a path and a new value (`POST /api/edits`). Only these bytes are replaced.
3. The **H5P editor** gets the current content and returns the whole content when the user switches back or saves (`POST /api/content`).
4. **Save** copies all other files of the package unchanged, checks the new file completely, and only then replaces the old one.

To add a simple editor, write a function like `dialogCards` in `forms.js` from the pieces there (`entries`, `rawField`, `options`) and add it to `formEditors`. For a list of pictures use `pictureList` in `images.js`, for places in a picture `board`. If a type stops with an error while its pictures are missing, add it to `ready`, then the preview waits. Types that hold other exercises are named in `holders` in `video.js`.
Show few fields. Everything else stays reachable in the H5P editor.

## Rules

- Never lose data. If something is unknown, keep it. If saving fails, say so and keep the old file.
- Show text from files as text, never as HTML. Text with formatting is not editable in the simple editor until it can be kept.
- The page never decides which path is opened or written. Only the file dialog, a double click or the command line does.
- No personal data or local paths in saved files. Lumi stores such a path in `content/config.json`; saving leaves this file out.
- Every fixed bug gets a test.

## Interactive video

The simple editor shows the points in a video as a list. A new video also gets the page on which learners hand in their answers, at its end; without it H5P reports no result. Each point holds a complete exercise, so `pointEditor` in `video.js` opens it in the simple editor of its type. `edit` puts the path of the open point in front, `here()` is its content. The preview then shows only this exercise (`/play?part=questions/2`, the place in the content).

There is one player, the preview. `app/frame/player.js` tells our page where the video stands and jumps to a point.

## Presentations

`slides.js` shows the slides as a list. On an open slide (`slide`) texts and pictures are edited in place, and a question opens in the simple editor of its type like a point in a video (`inside`). `listPath()` and `pointsOf()` hide the difference.

`arrange` decides where things go: the heading at the top, below it one thing in full width or two in each row. It only moves things on slides that it laid out itself (`isArranged`). Slides that somebody laid out in the H5P editor keep their places, and new things go where there is room (`freeBox`).

## Maps, scenarios and pages

A station of a game map and a page of the documentation tool open like a chapter (`slide`, `sectionList()`). The game map stores each path twice, as neighbours of the stations and as a line; `mapEdits` always writes both. Steps of a branching scenario refer to each other by number, so removing one renumbers the others (`relinked`). End screens other than the default one are kept, but only made in the H5P editor.

Turning an exercise into another type makes a new exercise (`keep` in `POST /api/new` takes the files along). The saved file is not touched. The server names the types that take exactly this version (`turns` in the state).

## Web pages and design

`app/export.go` writes one HTML file with the exercise, the H5P core and all files as text. In the page, `app/frame/page.js` runs first. Scripts from H5P ask for files at an address that does not exist, and it hands out the files instead. A content type that loads files in a new way may need a line there. To test, open the page from the disk in Chrome and Safari, without internet. A page that would be too large for one file (`largePage`) becomes a `.zip` with `index.html` and the videos and recordings beside it.

`app/scorm.go` puts the same page into a SCORM package, 1.2 or 2004 (3rd Edition). It differs in the manifest and in `window.scorm2004`, and `app/frame/scorm.js` reports to the learning platform: the best score in percent, "completed" when the whole exercise is done or a video has reached its end, and the state, so that learners can go on later. Exercises without points count as completed when they are opened, except those with an end of their own: branching scenarios and personality quizzes. SCORM 1.2 allows 4096 characters for the state, so longer ones are packed. If that is not enough, the last one that fitted stays. Safari and ILIAS send nothing while a page closes, so answers, time and exit are saved at once and not only at the end. SCORM 2004 allows 64000 characters. Both are tested with Moodle 4.5 and with the browser part of ILIAS 11. ILIAS keeps score and status only when the learning module is set to "credit" (its default is "no credit").

`app/design.go` holds the designs and sets the variables of the H5P core for colours, corners and fonts. It also adds the header, the background and the footer around the exercise. The designs are in `design.json` next to the settings, not in the exercise. Main colours that are too light for white text become darker, and the exercise itself always stays on white. Some content types have colours of their own; `app/frame/design.css` overrides them.

`app/share.go` saves one design as an `.ocdesign` file and reads it again: JSON with a version, logo and fonts included. Such files come from other people, so everything in them is checked. Raise `designVersion` only when older programs would misread the file.

## Offline

Everything the program needs is inside it. Do not load anything from the internet, neither scripts nor fonts. Allowed exceptions, each only after the user asked for it: video links, AI. The search for updates may fail silently.

## Languages

The language of the program and the language of the exercise are independent. The exercise uses the translations of the content types. `h5p/translate.go` finds the language by comparing texts, because many files name a wrong one, and replaces only texts that nobody changed.

## AI

- Off until the user connects an account. Nothing is sent before "Go", and then the task, the texts of the open exercise and the description of its fields. Pictures, sound and videos are not sent, only their file names. Passages from documents are sent from collections that the user has added and not excluded, see Material.
- Keys and sign-ins are in the password store of the computer. The page never gets them back.
- On the start page the provider first chooses the content type (`writable` in `app/ai.go`), then fills it.
- Claude: with an API key, or through the Claude Code that the user installed and signed in to. We start that program unchanged, without tools and in an empty folder, and never see its sign-in. A setup token must not be entered here. Anthropic [does not allow](https://code.claude.com/docs/en/legal-and-compliance) other programs to sign in with a Claude plan.
- ChatGPT: [sign-in for open source programs](https://developers.openai.com/siwc/token-sharing-open-source) that run on the computer of the user. A paid version of this program would need an agreement with OpenAI.
- One way for all content types, and for new and existing exercises: `h5p/outline.go` describes the fields from the semantics of the content type, the provider answers with steps (set, insert, remove), and `h5p/change.go` carries them out.
- Nothing in an answer is trusted. Every value must fit the semantics: known fields, allowed choices and numbers, only the named HTML tags without attributes, no new files or addresses except links. If one step is wrong, none is carried out, and the provider gets the reason and another try, three in total.
- The user can switch between the exercise before and after the change until something else is changed.

- Places on slides and videos are not in the semantics. `h5p/layout.go` gives a place to every new part, like the simple editor. `unwritable` in `h5p/outline.go` lists the types that need places on a picture and are therefore not made by AI, `advices` says what a form does not tell.

- A new exercise takes three requests: `ai.Choose` picks the type and writes a plan for the user, `ai.Make` fills the exercise, and `ai.Make` with `Check` looks for mistakes with the same kind of steps. If the check fails, the exercise stays.
- `ai/cost.go` has the prices. Look at them when a model changes. The estimate is only shown to people who pay by usage.
- The assistant cannot see pictures. So `DragQuestion` and `ImageHotspotQuestion` are not in `writable`, and the points of `ImageHotspots` get places in rows.

### Folder

`app/folder.go` looks every 30 seconds for new documents in one folder, only while the program is open. It counts documents in a month and stops at the limit. A document is done when its size and time are in the settings. Problems of the account or the connection do not count, it tries again later. Files are never replaced. The folder has its own file `folder.json`, and only one window of the program works on it, so nobody pays twice for a document.

### Tools for other assistants

`opencourseauthor -mcp` speaks the [Model Context Protocol](https://modelcontextprotocol.io) on the standard input and output, see `app/mcp.go`. It works only in `Documents/OpenCourseAuthor` and takes names, never paths. The extension for the Claude app (`.mcpb`) is a small script that starts the installed program, so updates count for both.

## Protocol

Off until the user turns it on under Help. `app/protocol.go` then writes requests, clicks, errors and what the AI got and answered as JSON lines into the folder `protocol` next to the settings. It has the contents of the exercises, never keys, stays on the computer, and only the last ten files are kept. For development: start with `-protocol`.

## Material

Collections are folders and files that are there for every exercise. The settings keep their names and paths, nothing is copied, and the files are only read.

- Paths come from the file dialog only. The page names a collection or file by an id, and only files in a collection have one.
- `material/` reads PDF, Word, PowerPoint, OpenDocument and text files. PDFs go through PDFium, which runs as WebAssembly inside the program and starts with the first PDF. Scans have no text, and the user is told so. The text is remembered until the file changes.
- The assistant uses every collection unless the user turns that off for one. `readMaterial` in `app/material.go` cuts the documents into numbered passages and sends up to 60,000 letters, those with the rarest words of the task first. The assistant answers with the numbers it used. The names and pages under the exercise come from these numbers, not from its text.
- Pictures are not sent, only their names. `{"search": "file:NAME"}` in an answer takes one.
- The browser edition has no material.

## Files

- `app/recent.go` keeps the paths of the last six files in the settings. The page gets names and ids, never paths. The browser edition has no such list.
- `app/drafts.go` keeps exercises that were never saved in the folder `drafts` next to the settings, two seconds after the last change. So nobody is asked before another one is opened. Saving removes the draft.
- `h5p/missing.json` has the texts of content types that come without our languages.
- Files that are dragged into the window reach the page as content without a path. So a `.h5p` file opens as a copy, and saving asks for a place. An editor says with `takes` which part of the page takes which kind of file.
- H5P leaves out a group that has only one field and stores the field in its place, for example `media` in `H5P.GuessTheAnswer`.
- The drag and drop editor lays the page out itself: task, picture, words below. `readPlaces` reads such an exercise again. Everything else, for example from the H5P editor with a background picture, is left alone.

## Pictures

`app/pictures.go` searches Wikimedia Commons. The page names a picture by its title, never by an address. Only licenses that H5P can store are shown, and title, author, source and license go into the `copyright` of the file. Saved web pages get the H5P button for it if a license asks to name the author. An assistant writes `{"search": "words"}` instead of a file, `findWishes` puts the first picture that loads in its place. Wikimedia slows down many requests at once, also with an error in an answer with status 200; `get` waits and asks again.

## H5P

The versions are pinned in `scripts/fetch-h5p.sh`. We use commits instead of the latest tag, because current content types need core API 1.29.
When you change them, also run `php scripts/h5p-semantics.php third_party/h5p/core > app/h5p_semantics.json` and test the round trip by hand.

The versions of the content types are in `third_party/h5p/content-types.lock`. `sh scripts/fetch-h5p.sh -update` takes new ones from the H5P Hub.

The H5P editor adds missing default values, for example button labels, when it returns the content. That is its normal behavior.

## Formulas

Formulas are LaTeX between `\(` and `\)`, as everywhere in H5P. The library `H5P.MathDisplay` with MathJax shows them. The H5P Hub does not offer it, so `fetch-h5p.sh` builds it from its source. No content names the library: like the H5P core, `Package.Shown` adds it when a text matches the pattern in its `library.json`. It is only saved in files that have a formula, about 2.8 MB. In a saved web page, `page.js` gives MathJax its fonts and the worker that makes the texts for screen readers. `ui/formula.js` has the window for writing a formula.

## In the browser

`web/main.go` is the same program compiled to WebAssembly. Nothing is sent to a server:

- `worker.js` runs it in a worker, `files.js` gives it files in memory. What it writes to `/files` becomes a download, `/settings` stays in the browser.
- `web.js` answers the requests of the page to `/api` through the worker, and shows the file picker.
- The preview has its own origin, like in the desktop program. A service worker there (`play/sw.js`) passes its requests through a hidden frame (`bridge.js`) to the editor. That way only the preview is reachable, never `/api`.
- AI is missing, because the providers do not accept requests from other websites.

## Known limits

- YouTube does not play in a web page that is opened from the disk. The program says so after saving.
- "Say the answer" and "Speaking exercise" need speech recognition in the browser, which Chrome has. The AR scavenger hunt needs a camera. The preview in the Mac window has neither.
- Some older content types use fixed colours. `app/frame/design.css` covers the noticeable ones, a few small details keep their blue.
- An exercise can only be turned into types that take its content unchanged (`turns` in `ui/paths.js`), and dialog cards into flashcards and back.
- A few texts that content types do not translate are in English, and so are messages about rare faults inside a file.
- Tested on macOS, also with real videos and presentations from a learning platform. On Linux tested with Ubuntu 24.04. The Windows window is only started automatically before each release.
- The ChatGPT sign-in is tested against a copy of the service, not yet with a real account.
