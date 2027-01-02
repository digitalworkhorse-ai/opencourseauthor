package app

// The page is told when somebody cancels, tried in the headless Chromium of
// richtext_test.go.

import (
	"encoding/base64"
	"os"
	"testing"
)

const planned = `!!document.querySelector('dialog.planned[open]')`

// makeWithAI asks for an exercise on the start page and waits for the plan.
func (p *chosenPage) makeWithAI() {
	p.t.Helper()
	p.eval(`$('task').value = 'fire safety', $('assist').requestSubmit()`)
	p.wait(planned)
}

// confirm accepts the plan and waits until the program is done.
func (p *chosenPage) confirm() {
	p.t.Helper()
	p.press("Enter", 0) // on "Create"
	p.wait(`!document.querySelector('dialog.planned') && queue.then(() => !$('task').readOnly)`)
}

// The new exercise of a second attempt looks like the empty one that the first
// left open. That is not a cancel.
func TestAIAgainAfterAFailedRequest(t *testing.T) {
	p := onStartPage(t, t.TempDir(), "claude")
	p.makeWithAI()
	p.offline.Store(true)
	p.confirm()
	p.is(`choosing === 'home' && state.open && state.fresh && $('error').textContent === texts.ai.offline`)
	p.sent(2) // plan, writing

	p.offline.Store(false)
	p.makeWithAI()
	p.confirm()
	p.is(`state.open && !choosing && !state.fresh && $('error').hidden`)
	p.sent(5) // and plan, writing, check
}

func TestCancelledDiscardKeepsTheExercise(t *testing.T) {
	p := onStartPage(t, t.TempDir(), "claude")
	p.s.Recent = true
	p.s.remember(p.path)
	p.eval(`loadRecent().then(() => 1)`)
	asked := 0
	p.s.MayDiscard = func() bool { asked++; return false }
	p.s.AskFile = func() (string, error) { return "", nil }
	p.eval(`window.kept = state`)
	unchanged := func() {
		t.Helper()
		p.wait(`queue.then(() => true)`)
		p.is(`state === kept && choosing === 'home' && $('error').hidden && !document.querySelector('.ring')`)
	}

	p.makeWithAI()
	p.confirm()
	unchanged()
	p.sent(1) // the plan, nothing is written

	file, err := os.ReadFile(p.path)
	if err != nil {
		t.Fatal(err)
	}
	dropped := `new File([Uint8Array.from(atob('` + base64.StdEncoding.EncodeToString(file) + `'), (c) => c.charCodeAt(0))], 'a.h5p')`
	for _, call := range []string{
		`createFile(typeLibrary('TrueFalse'), 'Other')`, `openExample('MultiChoice')`, `runTour()`,
		`openRecent(recent[0].id)`, `run(() => dropFiles([` + dropped + `]))`, `openFile()`,
	} {
		p.eval(call + `.then(() => 1)`)
		unchanged()
	}
	if asked != 6 { // all but openFile, where the program asks in AskFile
		t.Error("asked", asked, "times")
	}

	// Choosing the file that is open already is no cancel and shows it.
	p.s.AskFile = func() (string, error) { return p.path, nil }
	p.eval(`openFile().then(() => 1)`)
	p.is(`state.open && !choosing`)
}
