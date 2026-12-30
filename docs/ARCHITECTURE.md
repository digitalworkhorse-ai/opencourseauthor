# Architecture

## Parts

| Part | Job |
| --- | --- |
| `h5p/` | Reads and writes `.h5p` files. Knows nothing about windows or HTTP. |
| `app/` | One `http.Handler`: our page, the opened package, and the answers the H5P editor expects. |
| `app/ui/` | Our own page: plain HTML, CSS and JavaScript, no build step. `app.js` holds the simple editors, `video.js` the one for videos, `start.js` the start page and examples, `tour.js` the introduction, `design.js` the corporate design and saved web pages, `ai.js` the drafts. |
| `app/example/` | The video of the example. `scripts/example-video.swift` draws it. |
| `app/frame/` | What we add to the frame with the H5P editor. |
| `lang/` | All texts of the program, one file for each language. |
| `ai/` | Drafts: Claude and OpenAI with an API key, ChatGPT with a sign-in. |
| `window.go` | The window, menu, file dialog, questions and updates (Wails). |
| `third_party/h5p/` | H5P core, editor and content types, embedded in the program. Fetched by scripts, not in Git. |

The program serves everything itself. Our page and `/api` are only reachable from the window, except with `-serve` during development.

Content types bring their own JavaScript. So the preview and the H5P editor run on an address of their own, `127.0.0.1` with a random port and a random path (`app/frames.go`). For the browser this is another origin: scripts from a file cannot reach our page. `/api` also wants a header that other origins cannot send. The H5P editor hands over its content with `postMessage`.

## How editing works

1. The Go side holds the only valid state, the raw bytes of `content.json` and `h5p.json`.
2. A **simple editor** sends single changes: a path and a new value (`POST /api/edits`). Only these bytes are replaced.
3. The **H5P editor** gets the current content and returns the whole content when the user switches back or saves (`POST /api/content`).
4. **Save** copies all other files of the package unchanged, checks the new file completely, and only then replaces the old one.

To add a simple editor, write a function like `multipleChoice` in `app.js` and add it to `simpleEditors`.
Say in `fromDraft` in `ai.js` how a draft fits in, and describe it in `ai/ai.go`.
Show few fields. Everything else stays reachable in the H5P editor.

## Rules

- Never lose data. If something is unknown, keep it. If saving fails, say so and keep the old file.
- Show text from files as text, never as HTML. Text with formatting is not editable in the simple editor until it can be kept.
- The page never decides which path is opened or written. Only the file dialog, a double click or the command line does.
- No personal data or local paths in saved files.
- Every fixed bug gets a test.

## Interactive video

The simple editor shows the points in a video as a list. Each point holds a complete exercise, so `pointEditor` in `video.js` opens it in the simple editor of its type. `edit` puts the path of the open point in front, `here()` is its content. The preview then shows only this exercise (`/play?part=2`).

There is one player, the preview. `app/frame/player.js` tells our page where the video stands and jumps to a point.

## Web pages and design

`app/export.go` writes one HTML file with the exercise, the H5P core and all files as text. In the page, `app/frame/page.js` runs first. Scripts from H5P ask for files at an address that does not exist, and it hands out the files instead. A content type that loads files in a new way may need a line there. To test, open the page from the disk in Chrome and Safari, without internet.

`app/design.go` holds the designs and sets the variables of the H5P core for colours, corners and fonts. It also adds the header, the background and the footer around the exercise. The designs are in `design.json` next to the settings, not in the exercise. Main colours that are too light for white text become darker, and the exercise itself always stays on white. Some content types have colours of their own; `app/frame/design.css` overrides them.

`app/share.go` saves one design as an `.ocdesign` file and reads it again: JSON with a version, logo and fonts included. Such files come from other people, so everything in them is checked. Raise `designVersion` only when older programs would misread the file.

## Offline

Everything the program needs is inside it. Do not load anything from the internet, neither scripts nor fonts. Allowed exceptions, each only after the user asked for it: video links, AI drafts. The search for updates may fail silently.

## Languages

The language of the program and the language of the exercise are independent. The exercise uses the translations of the content types. `h5p/translate.go` finds the language by comparing texts, because many files name a wrong one, and replaces only texts that nobody changed.

## AI

- Off until the user connects an account. Nothing is sent before "Make a draft", and then only the topic or text, the kind and the language.
- Keys and sign-ins are in the password store of the computer. The page never gets them back.
- Claude: only with an API key. Anthropic [does not allow](https://code.claude.com/docs/en/legal-and-compliance) other programs to sign in with a Claude plan.
- ChatGPT: [sign-in for open source programs](https://developers.openai.com/siwc/token-sharing-open-source) that run on the computer of the user. A paid version of this program would need an agreement with OpenAI.
- A draft is checked and then treated like typed text.

## H5P

The versions are pinned in `scripts/fetch-h5p.sh`. We use commits instead of the latest tag, because current content types need core API 1.29.
When you change them, also run `php scripts/h5p-semantics.php third_party/h5p/core > app/h5p_semantics.json` and test the round trip by hand.

The versions of the content types are in `third_party/h5p/content-types.lock`. `sh scripts/fetch-h5p.sh -update` takes new ones from the H5P Hub.

The H5P editor adds missing default values, for example button labels, when it returns the content. That is its normal behavior.

## In the browser

`web/main.go` is the same program compiled to WebAssembly. Nothing is sent to a server:

- `worker.js` runs it in a worker, `files.js` gives it files in memory. What it writes to `/files` becomes a download, `/settings` stays in the browser.
- `web.js` answers the requests of the page to `/api` through the worker, and shows the file picker.
- The preview has its own origin, like in the desktop program. A service worker there (`play/sw.js`) passes its requests through a hidden frame (`bridge.js`) to the editor. That way only the preview is reachable, never `/api`.
- AI drafts are missing, because the providers do not accept requests from other websites.

## Known limits

- YouTube does not play in a web page that is opened from the disk. The program says so after saving.
- A web page can hold up to 200 MB of files.
- Some older content types use fixed colours. `app/frame/design.css` covers the noticeable ones, a few small details keep their blue.
- Changing the content type of an exercise is not supported yet.
- Some messages from the file layer are only in English. So are a few texts that content types do not translate.
- Tested on macOS, also with real videos and presentations from a learning platform. On Linux tested with Ubuntu 24.04. The Windows window is only started automatically before each release.
- The ChatGPT sign-in is tested against a copy of the service, not yet with a real account.
