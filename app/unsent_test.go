package app

// What is typed into a field that still has the cursor, tried in the headless
// Chromium of richtext_test.go.

import (
	"strings"
	"testing"
)

const saveState = `[$('save').disabled, $('status').textContent].join()`

// shows waits until Save and the words next to the name of the file are so, and
// the program would ask before closing, or not.
func (p *page) shows(unsaved bool) {
	p.t.Helper()
	want := `['true,', 'true,' + t.saved]`
	if unsaved {
		want = `['false,' + t.unsaved]`
	}
	// told is what the program hears from the page about the field in use.
	p.wait(`Promise.resolve(typeof told === 'object' && told).then(() => queue).then(() => ` + want + `.includes(` + saveState + `))`)
	if got := p.s.Unsaved(); got != unsaved {
		p.t.Error("Unsaved is", got)
	}
}

// into puts the cursor at the end of a field, with the mouse.
func (p *page) into(selector string) {
	p.t.Helper()
	p.eval(`document.querySelector(` + quoted(selector) + `).scrollIntoView({ block: 'center' })`)
	p.click(selector)
	p.press("End", 2)
}

// One click on Save while the cursor is still in the field saves what was typed.
func (p *page) saveWithOneClick(want string) {
	p.t.Helper()
	p.click("#save") // right away, as people do
	p.wait(`queue.then(() => true)`)
	if got := entry(p.t, p.path, "content/content.json"); !strings.Contains(got, want) {
		p.t.Errorf("not saved: %q in %s", want, got)
	}
	p.shows(false)
}

func TestOneClickSaves(t *testing.T) {
	question := `.sheet .question textarea`
	t.Run("plain field", func(t *testing.T) {
		p := openExercise(t, "H5P.MultiChoice", map[string]any{"question": "<p>Why</p>\n"})
		p.shows(false)
		p.into(question)
		p.write(" not")
		p.saveWithOneClick("Why not")
	})
	t.Run("formatted field", func(t *testing.T) {
		p := openPage(t, "<p>Why</p>")
		p.shows(false)
		p.into(".sheet .rich")
		p.write(" so")
		p.saveWithOneClick("Why so")
		// A change of the format alone, by key and by button.
		p.into(".sheet .rich")
		p.press("a", 2)
		p.press("b", 2)
		p.saveWithOneClick("<strong>Why so</strong>")
		p.into(".sheet .rich")
		p.click(".sheet .formatbar [data-format=ul]")
		p.saveWithOneClick("<li>")
	})
	t.Run("field with marked words", func(t *testing.T) {
		p := openExercise(t, "H5P.Blanks", map[string]any{"questions": []any{"<p>a *b*</p>\n"}})
		p.into(`.sheet .words textarea`)
		p.write(" c")
		p.saveWithOneClick("a *b* c")
	})
	t.Run("number field", func(t *testing.T) {
		p := openExercise(t, "H5P.QuestionSet", map[string]any{"passPercentage": 50})
		p.into(`.sheet .behaviour input.time`)
		p.press("a", 2)
		p.write("70")
		p.saveWithOneClick(`"passPercentage":70`)
	})
}

// A change that is taken back leaves no trace.
func TestChangeTakenBack(t *testing.T) {
	for name, one := range map[string]struct {
		machine, field string
		values         map[string]any
	}{
		"plain field":     {"H5P.MultiChoice", `.sheet .question textarea`, map[string]any{"question": "<div>Why&#33;</div>"}},
		"formatted field": {"H5P.Column", `.sheet .rich`, map[string]any{"content": []any{onColumn(textPart("H5P.AdvancedText", foreignText))}}},
	} {
		t.Run(name, func(t *testing.T) {
			p := openExercise(t, one.machine, one.values)
			before := entry(t, p.path, "content/content.json")
			p.into(one.field)
			p.write("x")
			p.shows(true)
			p.press("Backspace", 0)
			p.shows(false)
			p.click("#file") // leaves the field
			p.press("s", 2)
			p.shows(false)
			if len(p.edits) != 0 {
				t.Error("edits were sent:", p.edits)
			}
			if after := string(p.s.pkg.Content()); after != before {
				t.Errorf("content changed:\n%s\n%s", before, after)
			}
		})
	}
}

// The menu of the program leaves the cursor where it is. What replaces the view
// takes the text over first, so the program knows about it when it asks.
func TestMenuTakesTheTextOver(t *testing.T) {
	for _, call := range []string{"openFile()", "newFile()", "goHome()", "setLanguage('de')"} {
		t.Run(call, func(t *testing.T) {
			p := openExercise(t, "H5P.MultiChoice", nil)
			var asked []string
			p.s.AskFile = func() (string, error) {
				asked = append(asked, string(p.s.pkg.Content()))
				return "", nil
			}
			p.into(`.sheet .question textarea`)
			p.write("typed")
			p.shows(true)
			p.eval(call + `.then(() => 1)`)
			if call == "setLanguage('de')" { // the page is loaded again
				p.wait(`document.documentElement?.lang === 'de' && typeof queue === 'object'`)
			}
			p.wait(`queue.then(() => true)`)
			if got := string(p.s.pkg.Content()); !strings.Contains(got, "typed") || !p.s.Unsaved() {
				t.Error("the text is gone:", got)
			}
			if call == "openFile()" && (len(asked) != 1 || !strings.Contains(asked[0], "typed")) {
				t.Error("asked for a file before the text was there:", asked)
			}
		})
	}
}

// Fields that do not write into the exercise change nothing.
func TestOtherFieldsDoNotCount(t *testing.T) {
	p := openExercise(t, "H5P.InteractiveVideo", nil)
	p.into(`.sheet .source input`)
	p.write("https://example.com/a.mp4")
	p.shows(false)
	if p.eval(`!!document.querySelector('#task')`) == "true" && p.eval(`!$('assist').hidden`) == "true" {
		p.into("#task")
		p.write("make it")
		p.shows(false)
	}
	p.click("#new") // the title of a new exercise
	p.wait(`choosing === 'types'`)
	p.write("another")
	if got := p.eval(saveState); got != "true," {
		t.Error("the list of types shows", got)
	}
}
