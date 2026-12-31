# Design

## Idea

A page in an exercise book. The bar at the top is the cover. The editor is one white sheet with a red margin line. Teachers tick correct answers in the margin, and so do our users.

## Color

Set as variables in `app/ui/style.css`. Light and dark follow the system.

| Variable | Light | Dark | Use |
| --- | --- | --- | --- |
| `--cover` | `#0a5a48` | `#0b4639` | Top bar |
| `--desk` | `#e3e9e7` | `#0f1513` | Around the preview |
| `--sheet` | `#ffffff` | `#19211e` | Editor |
| `--ink` | `#14201c` | `#e8efec` | Text |
| `--soft` | `#50605a` | `#a3b3ad` | Secondary text |
| `--rule` | `#d5dedb` | `#33403b` | Ruled lines |
| `--margin` | `#d8344a` | `#e2596b` | Margin line, errors. Nothing else |
| `--tick` | `#0a7a5c` | `#3fbf98` | Correct answers, switches that are on |
| `--focus` | `#1456d9` | `#8ab4ff` | Keyboard focus, text selection |

The preview stays white in dark mode, because learners see it like that.

## Type

The system font, one family. Question 22 px, answers 16 px, everything else 14 px. No capitals for labels.

## Shape

- Lines instead of boxes: fields sit on ruled lines and have no frame.
- No cards, shadows, gradients, pills or emoji.
- Corners 5 px on buttons, 0 on surfaces.
- Icons: own SVG, 20 px grid, 1.6 px stroke.

## Motion

Motion explains, it does not decorate. All of it is off with "reduce motion". While the AI works, lines are written on an empty sheet, and the text says which step it is.

- A new view, a new row: 200 ms, from 8 px below. Never from invisible, because a covered window stops at the first picture. While somebody types, nothing moves.
- The pictures of the six simple types show once what learners do: tick, drag, fill in. Again when the pointer is on them.
- Introduction: the frame glides from one field to the next, 260 ms. Only the welcome picture repeats.

## Behavior

- Enter in the question goes to the first answer. Enter in the last answer adds one.
- What the simple editor cannot keep, it does not touch. It says so next to the field.
- Longer texts show their headings, bold words and lists while they are written. Four buttons for them show in a row of their own above the field in use, nowhere else. The row is always there, so the buttons never lie on text and nothing moves.
- The H5P editor keeps its own look, so people recognise it.
- The most used types come first and have a line drawing in our own colours. All others are text on ruled lines behind "Show all".
- Two things that belong together (front and back, word and clue) stand side by side like in a vocabulary book.
- The start page has three steps, each with an icon in the margin or on its row: say what you need, choose a type by its picture, or go another way (open, material, examples, introduction). Explanations are tooltips there.
- The introduction lets people build a real exercise. It goes on when they have done the step, and can be left at any time.
- AI is one field: above the sheet on the start page, below it in every exercise. No sparkles, no colour of its own, no chat. The line below says where the text goes before it is sent, and afterwards what changed, with before and after.
- "Design" is a view next to "Simple" and "H5P editor". The preview stays beside it, so every change is visible at once.
- The formula button (√x) sits in the text field that is being edited, nowhere else. It opens a window with templates, the LaTeX text and the result. The H5P editor has no such button.
- All ways to save are in one place: the save button writes the .h5p file, the arrow next to it offers the web page.
- A new design starts from a template. Fields are only shown for the design in use.
