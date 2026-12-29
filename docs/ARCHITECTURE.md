# Architecture

## Parts

| Part | Job |
| --- | --- |
| `h5p/` | Reads and writes `.h5p` files. Knows nothing about windows or HTTP. |
| `app/` | One `http.Handler`: our page, the opened package, and the answers the H5P editor expects. |
| `app/ui/` | Our own page: plain HTML, CSS and JavaScript, no build step. `app.js` holds the simple editors. |
| `window.go` | The window, menu, file dialog, questions and updates (Wails). |
| `third_party/h5p/` | H5P core and editor, embedded in the program. Fetched by a script, not in Git. |

The program serves everything itself. It opens no network port, except with `-serve` during development.

## How editing works

1. The Go side holds the only valid state, the raw bytes of `content.json` and `h5p.json`.
2. A **simple editor** sends single changes: a path and a new value (`POST /api/edits`). Only these bytes are replaced.
3. The **H5P editor** gets the current content and returns the whole content when the user switches back or saves (`POST /api/content`).
4. **Save** copies all other files of the package unchanged, checks the new file completely, and only then replaces the old one.

To add a simple editor, write a function like `multipleChoice` in `app.js` and add it to `simpleEditors`.
Show few fields. Everything else stays reachable in the H5P editor.

## Rules

- Never lose data. If something is unknown, keep it. If saving fails, say so and keep the old file.
- Show text from files as text, never as HTML. Text with formatting is not editable in the simple editor until it can be kept.
- The page never decides which path is opened or written. Only the file dialog, a double click or the command line does.
- No personal data or local paths in saved files.
- Every fixed bug gets a test.

## H5P

The versions are pinned in `scripts/fetch-h5p.sh`. We use commits instead of the latest tag, because current content types need core API 1.29.
When you change them, also run `php scripts/h5p-semantics.php third_party/h5p/core > app/h5p_semantics.json` and test the round trip by hand.

The H5P editor adds missing default values, for example button labels, when it returns the content. That is its normal behavior.

## Known limits

- **Security:** content types bring their own JavaScript, which runs on the same origin as our page, as in other H5P tools. Open only files you trust. Before a public release, the preview and the H5P editor should move to a separate origin.
- Only the content types inside the opened file are available. New files, changing the content type and adding images are not supported yet.
- There is one simple editor so far, for Multiple Choice.
- Menu and system dialogs are only in English. The page itself is in English and German.
- Tested on macOS with one official sample file. Windows and Linux windows are untested.
- Files over 64 MB inside a package are streamed without jumping to a position.
