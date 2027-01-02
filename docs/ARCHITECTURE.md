# Architecture

## Parts

| Part | Job |
| --- | --- |
| `h5p/` | Reads and writes `.h5p` files. Knows nothing about windows or HTTP. |
| `app/` | One `http.Handler`: our page, the opened package, and the answers the H5P editor expects. |
| `app/ui/` | Our own page: plain HTML, CSS and JavaScript, no build step. `app.js` holds the simple editors, `richtext.js` their formatted text field, `video.js` the one for videos, `slides.js` the one for presentations, `forms.js` those for lists (cards, statements, words, events) and the picture dialog, `images.js` those for pictures, places in a picture, charts, sums and recordings, `drop.js` takes files that are dragged into the window, `pages.js` those for quiz, learning page and book, `start.js` the start page and examples, `tour.js` the introduction, `paths.js` those for game map, branching scenario, documentation tool and collage, and turning an exercise into another type, `design.js` the corporate design and saved web pages, `settings.js` the settings page and the shortcuts, `ai.js` the drafts, `material.js` the material of the user, `chosen.js` a folder to get exercises from. |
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
2. A **simple editor** sends single changes: a path and a new value (`POST /api/edits`). Only these bytes are replaced. A text field sends when somebody leaves it. Until then the page enables Save by itself and tells the program (`POST /api/typing`), so that closing asks first.
3. The **H5P editor** gets the current content and returns the whole content when the user switches back or saves (`POST /api/content`).
4. **Save** copies all other files of the package unchanged, checks the new file completely, and only then replaces the old one.

To add a simple editor, write a function like `dialogCards` in `forms.js` from the pieces there (`entries`, `rawField`, `options`) and add it to `formEditors`. For a list of pictures use `pictureList` in `images.js`, for places in a picture `board`. If a type stops with an error while its pictures are missing, add it to `ready`, then the preview waits. Types that hold other exercises are named in `holders` in `video.js`.
Show few fields. Everything else stays reachable in the H5P editor.

## Settings and shortcuts

The gear opens the settings over the start page or the exercise. Nothing behind them is rebuilt, so text in fields and the H5P editor stay. Everything that the menu offers is also in the window, because Windows has no menu bar. `GET /api/settings` says what this program can do; what it cannot is not shown.

The page handles Ctrl+N, Ctrl+O and Ctrl+, itself. Where the menu has the shortcut, the key does not reach the page: on the Mac the page leaves them to the menu, on Linux GTK takes them first, and on Windows Wails takes those of the menu although it is not shown. The menu calls `shortcut()`, which does nothing while a dialog is open.

### Preferences for new exercises

Language, author, license and the buttons "Retry" and "Show solution" are set in the settings, never while somebody writes (`app/preferences.go`). The defaults write nothing. They count where an exercise is made: `POST /api/new` (not with `keep`, where what goes along wins, and not for our examples), the folder and the tools for other assistants. No other file is touched. The language is chosen by the page; where the assistant writes, the language of its text wins.

`h5p/buttons.go` switches the buttons off by the semantics of each type: the switches of the exercise, of each part and of the end screen. It adds no field that a type does not know. It does not set the choices with which a quiz, a presentation or a video overrules all its parts, so the checkbox of a single part keeps working. While an exercise that was made this way is open, parts that are added get the same. What the start of a new exercise or the assistant fills in is gone through once more (`/api/fresh`). A part that is added after the file was saved and opened again has H5P's defaults. Essay has no switch for "Show solution", so it keeps that button.

A value of the wrong type in these settings counts as the default and does not make the file count as damaged.

## Rules

- Never lose data. If something is unknown, keep it. If saving fails, say so and keep the old file.
- Show text from files as text, never as HTML. Text with formatting is not editable in the simple editor until it can be kept.
- The page never decides which path is opened or written. Only the file dialog, a double click or the command line does.
- No personal data or local paths in saved files. Lumi stores such a path in `content/config.json`; saving leaves this file out.
- Every fixed bug gets a test.

## Undo and redo

In Simple, the arrows and Ctrl/Cmd+Z, Ctrl+Y or Ctrl/Cmd+Shift+Z move through committed changes. Text fields keep their own shortcuts. Changes collected from the H5P editor count as a single step each time. Switch back to Simple to undo them. Exercise history is separate from application settings and shared designs.

`h5p.History` holds immutable revisions of both JSON documents. Each direction keeps up to 50 steps within a 32 MiB budget, always allowing the last step. Media and libraries stay available by name. Saving moves the clean point and opening another file clears both stacks.

## Formatted text

Longer texts (headings, bold words, lists) are written in `ui/richtext.js`, a `contenteditable` that shows them as learners will see them. It keeps its own list of blocks and draws the field from it, so HTML from the clipboard never reaches the page: it is read with `DOMParser` and built anew from its text. Because the field draws itself, it also has its own undo.

What is saved goes the old way: the blocks become one line each (`# `, `- `, `1. `, `**bold**`), and `slideHTML` in `slides.js` makes the HTML. `slideLines` reads it back, or returns null for formatting that would get lost; then the text is locked. A change to either of the three must keep everything the field can produce readable. A text is only saved if its lines differ from those it was opened with, so looking at it changes no byte.

For the rest of the page the field behaves like a textarea (`value`, the selection, `setRangeText`, `change`). Code that looks for the fields of a sheet uses `sheetFields`, not `textarea`.

`app/richtext_test.go` tries it in a headless Chromium and is skipped without one. It does not cover WebKit.

## Interactive video

The simple editor shows the points in a video as a list. A new video also gets the page on which learners hand in their answers, at its end; without it H5P reports no result. Each point holds a complete exercise, so `pointEditor` in `video.js` opens it in the simple editor of its type. `edit` puts the path of the open point in front, `here()` is its content. The preview then shows only this exercise (`/play?part=questions/2`, the place in the content).

There is one player, the preview. `app/frame/player.js` tells our page where the video stands and jumps to a point.

## Presentations

`slides.js` shows the slides as a list. On an open slide (`slide`) texts and pictures are edited in place, and a question opens in the simple editor of its type like a point in a video (`inside`). `listPath()` and `pointsOf()` hide the difference.

`arrange` decides where things go: the heading at the top, below it one thing in full width or two in each row. It only moves things on slides that it laid out itself (`isArranged`). Slides that somebody laid out in the H5P editor keep their places, and new things go where there is room (`freeBox`).

## Maps, scenarios and pages

A station of a game map and a page of the documentation tool open like a chapter (`slide`, `sectionList()`). The game map stores each path twice, as neighbours of the stations and as a line; `mapEdits` always writes both. Steps of a branching scenario refer to each other by number, so removing one renumbers the others (`relinked`). End screens other than the default one are kept, but only made in the H5P editor.

Turning an exercise into another type makes a new exercise (`keep` in `POST /api/new` takes the files along). The saved file is not touched. The server names the types that take exactly this version (`turns` in the state). Where the other type stores the content in another way, `h5p/turn.go` converts it (`turn` in `POST /api/new`), and the type is only named if the whole content is taken over. Anything it does not know hides the type. Authors, license and the other metadata go along (`Keep`). An exercise that becomes a part of the new one also gets them as metadata of the part, with only the values that H5P accepts (`h5p.PartMetadata`).

## Web pages and design

`app/export.go` writes one HTML file with the exercise, the H5P core and all files as text. In the page, `app/frame/page.js` runs first. Scripts from H5P ask for files at an address that does not exist, and it hands out the files instead. A content type that loads files in a new way may need a line there. To test, open the page from the disk in Chrome and Safari, without internet. A page that would be too large for one file (`largePage`) becomes a `.zip` with `index.html` and the videos and recordings beside it.

`app/scorm.go` puts the same page into a SCORM package, 1.2 or 2004 (3rd Edition). It differs in the manifest and in `window.scorm2004`, and `app/frame/scorm.js` reports to the learning platform: the best score in percent, "completed" when the whole exercise is done or a video has reached its end, and the state, so that learners can go on later. Exercises without points count as completed when they are opened, except those with an end of their own: branching scenarios and personality quizzes. SCORM 1.2 allows 4096 characters for the state, so longer ones are packed. If that is not enough, the last one that fitted stays. Safari and ILIAS send nothing while a page closes, so answers, time and exit are saved at once and not only at the end. SCORM 2004 allows 64000 characters. Both are tested with Moodle 4.5 and with the browser part of ILIAS 11. ILIAS keeps score and status only when the learning module is set to "credit" (its default is "no credit").

`app/design.go` holds the designs and sets the variables of the H5P core for colours, corners and fonts. It also adds the header, the background and the footer around the exercise. The designs are in `design.json` next to the settings, not in the exercise. All open windows of the program write this file, so `saveDesigns` locks it, reads it again and makes only the one change. Main colours that are too light for white text become darker, and the exercise itself always stays on white. Some content types have colours of their own; `app/frame/design.css` overrides them.

`app/share.go` saves one design as an `.ocdesign` file and reads it again: JSON with a version, logo and fonts included. Such files come from other people, so everything in them is checked. Raise `designVersion` only when older programs would misread the file.

## Offline

Everything the program needs is inside it. Do not load anything from the internet, neither scripts nor fonts. Allowed exceptions, each only after the user asked for it: video links, AI. The search for updates may fail silently.

## Languages

The language of the program and the language of the exercise are independent. The exercise uses the translations of the content types. `h5p/translate.go` finds the language by comparing texts, because many files name a wrong one, and replaces only texts that nobody changed.

## AI

- Off until the user connects an account. Nothing is sent before "Go", and then the task, the texts of the open exercise and the description of its fields. Pictures, sound and videos are not sent, only their file names. Passages from documents are sent from collections that the user has added and not excluded, see Material, or from the documents of a chosen folder, see below.
- Keys and sign-ins are in the password store of the computer. The page never gets them back.
- On the start page the provider first chooses the content type (`writable` in `app/ai.go`), then fills it.
- Claude: with an API key, or through the Claude Code that the user installed and signed in to. We start that program unchanged, without tools and in an empty folder, and never see its sign-in. A setup token must not be entered here. Anthropic [does not allow](https://code.claude.com/docs/en/legal-and-compliance) other programs to sign in with a Claude plan.
- ChatGPT: [sign-in for open source programs](https://developers.openai.com/siwc/token-sharing-open-source) that run on the computer of the user. A paid version of this program would need an agreement with OpenAI.
- One way for all content types, and for new and existing exercises: `h5p/outline.go` describes the fields from the semantics of the content type, the provider answers with steps (set, insert, remove), and `h5p/change.go` carries them out.
- Nothing in an answer is trusted. Every value must fit the semantics: known fields, allowed choices and numbers, only the named HTML tags without attributes, no new files or addresses except links. If one step is wrong, none is carried out, and the provider gets the reason and another try, three in total.
- The user can switch between the exercise before and after the change until something else is changed.
- The provider sees neither `subContentId` nor `metadata` of a part. `h5p/origin.go` gives both back to a rewritten part after all steps: by equal content, or in its place if it is clear which part it was. Otherwise the part counts as new.

- Places on slides and videos are not in the semantics. `h5p/layout.go` gives a place to every new part, like the simple editor. `unwritable` in `h5p/outline.go` lists the types that need places on a picture and are therefore not made by AI, `advices` says what a form does not tell.

- A new exercise takes three requests: `ai.Choose` picks the type and writes a plan for the user, `ai.Make` fills the exercise, and `ai.Make` with `Check` looks for mistakes with the same kind of steps. If the check fails, the exercise stays.
- `ai/cost.go` has the prices. Look at them when a model changes. The estimate is only shown to people who pay by usage.
- The assistant cannot see pictures. So `DragQuestion` and `ImageHotspotQuestion` are not in `writable`, and the points of `ImageHotspots` get places in rows.

### A chosen folder

"Choose folder" next to the field on the start page (`ui/chosen.js`, `app/chosen.go`) gets exercises from a folder with teaching material, without adding it to My material. The system dialog names the folder. The page gets ids and names. `material.Scan` lists documents and the files that cannot be used, and only documents are used. Nothing is sent before the user clicks to create.

- **One exercise** takes the same way as a description: `choose`, the plan, `change` and the check. All three name the folder and the selected documents, and their passages are the whole material. `material.Choose` would rank them by the words of the task, so with no description the first documents would fill the limit. `material.Share` gives every document a part instead: short ones whole, the others equal shares from their beginning. It does not depend on the task, so all three requests get the same numbered passages. The dialog names what is used only in part or not at all before anything is sent.
- **One for each document** is a job of the folder machine below, not a second way. `only` in `folder.json` names the documents, taken from the top level of the folder like always. Each is made once, then the machine switches itself off. Turning it on by hand afterwards, or choosing another folder there, removes `only`.

### Folder

`app/folder.go` looks every 30 seconds for new documents in one folder, only while the program is open. It counts documents in a month and stops at the limit. A document is done when its size and time are noted in `folder.json`. Problems of the account or the connection do not count, it tries again later. Finished exercises never replace a file. Only one window of the program works through the documents (`WatchFolder`), so nobody pays twice for a document.

The folder has its own file `folder.json`, and every open window may write it. So `changeStored` locks `folder.json.lock`, reads the file again, makes the change and replaces the file whole (on a disk without locks it goes on without the lock). `loadFolder` sets a damaged file aside as `.damaged`. If that fails, or the file cannot be read, nothing is saved and the folder counts as off. If the note about a finished document cannot be saved, the window that works on the folder treats it as off until the file changes, so that it does not make the same document again and again. It keeps this in memory only.

### Tools for other assistants

`opencourseauthor -mcp` speaks the [Model Context Protocol](https://modelcontextprotocol.io) on the standard input and output, see `app/mcp.go`. It works only in `Documents/OpenCourseAuthor` and takes names, never paths. The extension for the Claude app (`.mcpb`) is a small script that starts the installed program, so updates count for both.

## Protocol

Off until the user turns it on under Help. `app/protocol.go` then writes requests, clicks, errors and what the AI got and answered as JSON lines into the folder `protocol` next to the settings. It has the contents of the exercises, never keys, stays on the computer, and only the last ten files are kept. For development: start with `-protocol`.

## Material

Collections are folders and files that are there for every exercise. The settings keep their names and paths, nothing is copied, and the files are only read. A folder that is only chosen for one job is not a collection, see AI.

- Paths come from the file dialog only. The page names a collection or file by an id, and only files in a collection have one.
- `material/` reads PDF, Word, PowerPoint, OpenDocument and text files. PDFs go through PDFium, which runs as WebAssembly inside the program and starts with the first PDF. Scans have no text, and the user is told so. The text is remembered until the file changes.
- The assistant uses every collection unless the user turns that off for one. `readMaterial` in `app/material.go` cuts the documents into numbered passages and sends up to 60,000 letters, those with the rarest words of the task first. The assistant answers with the numbers it used. The names and pages under the exercise come from these numbers, not from its text.
- Pictures are not sent, only their names. `{"search": "file:NAME"}` in an answer takes one.
- The browser edition has no material.

## Files

- All open windows write `settings.json`, so `saveSettings` (`app/texts.go`) works like `saveDesigns`: it locks the file, reads it again, makes only the one change and replaces the file whole. A new setting is changed inside that function, never in memory alone. A window shows what others changed after its next save.
- `app/recent.go` keeps the paths of the last six files in the settings. The page gets names and ids, never paths. The browser edition has no such list.
- `app/drafts.go` keeps exercises that were never saved in the folder `drafts` next to the settings, two seconds after the last change. So nobody is asked before another one is opened. Saving removes the draft. While a window has a draft open, it holds a lock on the file `active` in its folder (`tryLockFile`), so other windows neither list, open nor remove it. The lock ends with the window, also after a crash.
- `h5p/missing.json` has the texts of content types that come without our languages.
- Files that are dragged into the window reach the page as content without a path. So a `.h5p` file opens as a copy, and saving asks for a place. An editor says with `takes` which part of the page takes which kind of file.
- H5P leaves out a group that has only one field and stores the field in its place, for example `media` in `H5P.GuessTheAnswer`.
- The drag and drop editor lays the page out itself: task, picture, words below. `readPlaces` reads such an exercise again. Everything else, for example from the H5P editor with a background picture, is left alone.

## Pictures

`app/pictures.go` searches Wikimedia Commons. The page names a picture by its title, never by an address. Only licenses that H5P can store are shown, and title, author, source and license go into the `copyright` of the file. Saved web pages get the H5P button for it if a license asks to name the author. An assistant writes `{"search": "words"}` instead of a file, `findWishes` puts the first picture that loads in its place. An overloaded Wikimedia answers with status 429 or 503, another server error, an error in an answer with status 200, or not at all. Downloads are asked again after 429 and 503 (`get`). A search is not repeated: `search` looks in the titles only instead, first for the words as a phrase, then one by one. Searching and loading one picture takes at most ten seconds. The page is told whether Wikimedia is overloaded or there is no connection (`unreachable`; a browser can only say whether it is offline).

A picture that an assistant asked for and that cannot be had does not stop the others. The provider is told once which one is missing and may answer again; if that answer fails or drops pictures that were there, the first one counts (`ai.ErrIncomplete`). A file whose path starts with `h5p.Missing` marks the place until `Change` takes it out, with the card, slide or part that cannot be without it. A step that brings only missing pictures does not replace pictures that were there. No entry that was there is lost because of a missing picture (`h5p/keeping.go`): the new entry is recognised by its files and texts, also in another order, and gets the old picture. If it cannot be recognised, the old entry stays as it was instead, and if it is unclear which one was meant, all old entries with a picture that would be gone stay. The user is told that something is missing.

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
- Every tab is a program of its own with its own copy of `/settings` in memory, and all share IndexedDB. So `lockFile` (`app/lock_js.go`) takes a Web Lock and then reads the file from IndexedDB again, and replacing a file in `/settings` returns only when it is stored. A write is refused if another tab has changed the file since this one read it, which matters in browsers without Web Locks. If the browser cannot store at all, the change stays in the tab. `app/web_test.go` runs two tabs in Node.js.
- `web.js` answers the requests of the page to `/api` through the worker, and shows the file picker.
- The preview has its own origin, like in the desktop program. A service worker there (`play/sw.js`) passes its requests through a hidden frame (`bridge.js`) to the editor. That way only the preview is reachable, never `/api`.
- AI is missing, because the providers do not accept requests from other websites.

## Known limits

- YouTube does not play in a web page that is opened from the disk. The program says so after saving.
- "Say the answer" and "Speaking exercise" need speech recognition in the browser, which Chrome has. The AR scavenger hunt needs a camera. The preview in the Mac window has neither.
- Some older content types use fixed colours. `app/frame/design.css` covers the noticeable ones, a few small details keep their blue.
- An exercise can only be turned into types that take its content unchanged (`turns` in `ui/paths.js`), dialog cards into flashcards and back, Fill in the Blanks into Drag the Words and back, and a Single Choice Set into a quiz.
- A few texts that content types do not translate are in English, and so are messages about rare faults inside a file.
- Tested on macOS, also with real videos and presentations from a learning platform. On Linux tested with Ubuntu 24.04. Before each release the Go tests run on Windows, and the Windows window is only installed, started and uninstalled automatically. Nobody clicks through opening, changing and saving in it.
- The ChatGPT sign-in is tested against a copy of the service, not yet with a real account.
