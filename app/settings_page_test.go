package app

// The settings page and the shortcuts, tried in the headless Chromium of
// richtext_test.go.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const (
	control = 2
	altGr   = 1 | 2 // as Windows reports it
)

const settingsOpen = `document.body.classList.contains('settings') && !$('settings').hidden`

func (p *page) is(script string) {
	p.t.Helper()
	if got := p.eval(script); got != "true" {
		p.t.Error("not true: ", script, " is ", got)
	}
}

func TestSettingsLeaveTheExerciseAsItWas(t *testing.T) {
	p := openExercise(t, "H5P.MultiChoice", nil)
	p.is(`$('gear').getAttribute('aria-label') === t.settings.title && !!$('gear').querySelector('use[href="#i-settings"]')`)
	p.into(`.sheet .question textarea`)
	p.write("typed")
	p.eval(`window.field = document.activeElement, window.player = $('player').src`)
	p.click("#gear")
	p.wait(settingsOpen)
	p.wait(`queue.then(() => true)`)
	p.is(`document.activeElement === $('back') && $('desk').inert && $('preview').inert`)
	p.is(`getComputedStyle($('save')).display === 'inline-flex' && getComputedStyle($('saving')).display === 'none'`)
	if got := string(p.s.pkg.Content()); !strings.Contains(got, "typed") || !p.s.Unsaved() {
		t.Error("the text is gone:", got)
	}
	p.press("Escape", 0)
	p.is(`!document.body.classList.contains('settings') && !$('desk').inert && field.isConnected && field.value === 'typed'`)

	// By keyboard the cursor returns to the field.
	p.eval(`field.focus()`)
	p.press(",", control)
	p.wait(settingsOpen)
	p.press("Enter", 0) // on "Back"
	p.wait(`!document.body.classList.contains('settings')`)
	p.is(`document.activeElement === field`)

	p.click("#gear")
	p.wait(settingsOpen)
	p.click("#gear")
	p.is(`!document.body.classList.contains('settings') && document.activeElement === $('gear')`)
}

// withFrames serves the preview and the H5P editor, which openExercise does not.
func (p *page) withFrames() {
	p.t.Helper()
	if err := p.s.ServeFrames(); err != nil {
		p.t.Fatal(err)
	}
	p.eval(`window.old = true, location.reload()`)
	p.wait(`typeof old === 'undefined' && document.readyState === 'complete' && typeof state === 'object' && !!document.querySelector('.sheet textarea')`)
}

// stay answers no to the question whether to leave the page.
func (p *page) stay() {
	p.t.Helper()
	// Until the dialog is there, the browser answers with an error.
	for i := 0; ; i++ {
		if _, failed := p.call("Page.handleJavaScriptDialog", map[string]any{"accept": false}); failed == nil {
			return
		}
		if i == 200 {
			p.t.Fatal("the browser does not ask")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// inFrame runs a script in the frame of an element of the page.
func (p *page) inFrame(element, script string) string {
	p.t.Helper()
	var target struct{ Result struct{ ObjectID string } }
	json.Unmarshal(p.send("Runtime.evaluate", map[string]any{"expression": element}), &target)
	var node struct{ Node struct{ FrameID string } }
	json.Unmarshal(p.send("DOM.describeNode", map[string]any{"objectId": target.Result.ObjectID}), &node)
	var world struct{ ExecutionContextID int }
	json.Unmarshal(p.send("Page.createIsolatedWorld", map[string]any{"frameId": node.Node.FrameID}), &world)
	var result struct{ Result struct{ Value any } }
	json.Unmarshal(p.send("Runtime.evaluate", map[string]any{"contextId": world.ExecutionContextID, "expression": script, "returnByValue": true}), &result)
	raw, _ := json.Marshal(result.Result.Value)
	return string(raw)
}

func TestSettingsKeepTheH5PEditor(t *testing.T) {
	p := openExercise(t, "H5P.MultiChoice", map[string]any{"question": "<p>Why</p>\n"})
	p.withFrames()
	p.click("#full")
	p.wait(`queue.then(() => !!$('h5p'))`)
	p.eval(`new Promise((resolve) => $('h5p').addEventListener('load', resolve))`)
	// Typed into the title of the H5P editor and not yet taken over.
	const title = `document.querySelector('iframe')?.contentDocument?.querySelector('.h5p-metadata-title-wrapper input, .field-name-extraTitle input')`
	for i := 0; p.inFrame(`$('h5p')`, `!!`+title) != "true"; i++ {
		if i == 200 {
			t.Fatal("the H5P editor does not load")
		}
		time.Sleep(50 * time.Millisecond)
	}
	p.eval(`$('h5p').focus()`)
	p.inFrame(`$('h5p')`, `(() => { document.querySelector('iframe').focus(); const f = `+title+`; f.focus(); f.select(); })()`)
	p.write("Typed there")
	if got := p.inFrame(`$('h5p')`, title+`.value`); got != `"Typed there"` {
		t.Fatal("not typed:", got)
	}
	p.eval(`window.frame = $('h5p'), window.loads = 0, frame.addEventListener('load', () => loads++)`)
	p.press(",", control) // from inside the editor
	p.wait(settingsOpen)
	p.press("Escape", 0)
	p.is(`$('h5p') === frame && loads === 0 && mode === 'full'`)
	if got := p.inFrame(`$('h5p')`, title+`.value`); got != `"Typed there"` {
		t.Error("the editor has", got)
	}
}

func TestShortcuts(t *testing.T) {
	p := openExercise(t, "H5P.MultiChoice", nil)
	asked := 0
	p.s.AskFile = func() (string, error) { asked++; return "", nil }
	quiet := func() {
		t.Helper()
		p.wait(`queue.then(() => true)`)
		p.is(`!choosing && !document.body.classList.contains('settings')`)
		if asked != 0 {
			t.Error("asked for a file")
		}
	}
	p.into(`.sheet .question textarea`)
	for _, key := range []string{"n", "o", ","} {
		p.press(key, altGr) // types a letter
		quiet()
	}
	// A dialog is finished first, also when the menu calls.
	p.eval(`const d = document.createElement('dialog'); d.id = 'open-dialog'; document.body.append(d); d.showModal()`)
	for _, key := range []string{"n", "o", ","} {
		p.press(key, control)
		p.eval(`shortcut(` + quoted(key) + `)`)
		quiet()
	}
	p.eval(`$('open-dialog').remove()`)
	// The Mac window leaves them to its menu.
	p.eval(`document.body.classList.add('titlebar')`)
	for _, key := range []string{"n", "o", ","} {
		p.press(key, control)
		quiet()
	}
	p.eval(`document.body.classList.remove('titlebar')`)

	p.press("o", control)
	p.wait(`queue.then(() => true)`)
	if asked != 1 {
		t.Error("Ctrl+O asked", asked, "times")
	}
	p.press(",", control)
	p.wait(settingsOpen)
	p.press("n", control)
	p.wait(`queue.then(() => choosing === 'types')`)
	p.is(`!document.body.classList.contains('settings')`)
}

func TestSettingsShortcutFromThePreview(t *testing.T) {
	p := openExercise(t, "H5P.MultiChoice", map[string]any{"question": "<p>Why</p>\n"})
	p.withFrames()
	p.wait(`previewReady`)
	p.click("#player")
	p.wait(`document.activeElement === $('player')`)
	p.press(",", control)
	p.wait(settingsOpen)
}

const offered = `[...$('settings').querySelectorAll('h2, button[id], input[id], select[id], #version, a')].map((n) => n.id || n.textContent).join()`

func TestSettingsOfferWhatTheProgramCanDo(t *testing.T) {
	p := openExercise(t, "H5P.MultiChoice", nil)
	p.click("#gear")
	// A program without version, updates, material or settings file.
	if got, want := p.eval(offered), "General,programlanguage,New exercises,preferredlanguage,preferredauthor,preferredlicense,preferredretry,preferredsolution,AI account,aiaccount,aidisconnect,Help,starttour,feedback,reset"; got != want {
		t.Error("offered:", got)
	}
	p.press("Escape", 0)

	checked, shown := make(chan bool, 1), 0
	p.s.UseSettings(t.TempDir() + "/settings.json")
	p.s.Version = "1.2.3"
	p.s.CheckForUpdates = func() { checked <- true }
	p.s.ShowProtocols = func() error { shown++; return nil }
	p.s.AskMaterial = func(bool) ([]string, error) { return nil, nil }
	p.eval(`Promise.all([loadAbout(), loadMaterial()]).then(() => 1)`)
	p.click("#gear")
	if got, want := p.eval(offered), "General,programlanguage,version,updates,New exercises,preferredlanguage,preferredauthor,preferredlicense,preferredretry,preferredsolution,AI account,aiaccount,aidisconnect,My material,mymaterial,Help,starttour,protocol,protocols,feedback,reset"; got != want {
		t.Error("offered:", got)
	}
	p.is(`$('version').textContent === '1.2.3' && $('aidisconnect').hidden`)
	p.click("#updates")
	p.wait(`queue.then(() => true)`)
	<-checked
	p.click("#protocols")
	p.wait(`queue.then(() => true)`)
	if shown != 1 {
		t.Error("shown", shown, "times")
	}
	// A change counts at once.
	p.click("#protocol")
	p.wait(`queue.then(() => $('protocol').checked && setup.protocol)`)
	if !p.s.ProtocolOn() {
		t.Error("the protocol is off")
	}
	p.click("#mymaterial")
	p.wait(`!!document.querySelector('dialog.material[open]')`)
	p.press("Escape", 0) // closes the dialog, not the settings
	p.wait(`!document.querySelector('dialog')`)
	p.is(settingsOpen)
	p.press("Escape", 0)

	// In the browser.
	p.wait(`queue.then(() => true)`)
	p.s.AskMaterial = nil
	p.eval(`loadMaterial().then(() => 1)`)
	p.eval(`window.webFooter = () => ({ note: '', links: [Object.assign(document.createElement('a'), { textContent: 'ask' })] })`)
	p.s.Version, p.s.CheckForUpdates, p.s.ShowProtocols = "", nil, nil
	p.eval(`loadAbout().then(() => 1)`)
	p.click("#gear")
	if got, want := p.eval(offered), "General,programlanguage,New exercises,preferredlanguage,preferredauthor,preferredlicense,preferredretry,preferredsolution,Help,starttour,ask,reset"; got != want {
		t.Error("offered in the browser:", got)
	}
}

func TestAnotherLanguageStaysInTheSettings(t *testing.T) {
	p := openExercise(t, "H5P.MultiChoice", nil)
	p.click("#gear")
	p.eval(`const s = $('programlanguage'); s.value = 'de'; s.dispatchEvent(new Event('change'))`)
	p.wait(`document.documentElement?.lang === 'de' && typeof inSettings === 'function' && inSettings()`)
	p.is(`document.activeElement === $('programlanguage') && $('settingstitle').textContent === 'Einstellungen' && state.open`)
}

// A file opened from outside loads the page again as well, and must be seen.
// Only a reload that the page asked for returns to the settings.
func TestOnlyItsOwnReloadReturnsToTheSettings(t *testing.T) {
	p := openExercise(t, "H5P.MultiChoice", nil)
	const loaded = `typeof old === 'undefined' && document.readyState === 'complete' && typeof state === 'object' && !!document.querySelector('.sheet textarea') && queue.then(() => true)`
	// As window.go does with SetURL, after it has opened the file.
	openFromOutside := func() {
		t.Helper()
		p.eval(`window.old = true`)
		p.send("Page.navigate", map[string]any{"url": p.eval(`location.href`)})
		p.wait(loaded)
	}
	settings := func() {
		t.Helper()
		p.click("#gear")
		p.wait(settingsOpen)
	}
	exercise := `!inSettings() && $('settings').hidden && !$('desk').inert`

	settings()
	openFromOutside()
	p.is(exercise)

	settings()
	p.eval(`window.old = true, setLanguage('de')`)
	p.wait(loaded + ` && inSettings()`)
	p.is(`document.activeElement === $('programlanguage')`)
	// The next load is somebody else's again.
	openFromOutside()
	p.is(exercise)

	// The browser asks before unsaved changes are lost, and the answer can be no.
	// Then nothing is left for a later load.
	p.send("Page.enable", nil)
	p.eval(`window.asked = 0, window.stay = (event) => { asked++; event.preventDefault(); }, addEventListener('beforeunload', stay)`)
	settings()
	p.eval(`window.old = true`)
	p.click("#settingstitle")      // without a click the browser does not ask
	p.eval(`setLanguage('fr'), 1`) // the dialog would hold the answer back
	p.stay()
	p.is(`old && asked === 1 && inSettings()`)
	p.eval(`removeEventListener('beforeunload', stay)`)
	openFromOutside()
	p.is(exercise)
}

// At the smallest width of the window nothing is cut off.
func TestSettingsFitTheNarrowWindow(t *testing.T) {
	p := openExercise(t, "H5P.MultiChoice", nil)
	p.send("Emulation.setDeviceMetricsOverride", map[string]any{"width": 900, "height": 560, "deviceScaleFactor": 1, "mobile": false})
	p.s.Version = "0.14.0"
	p.s.CheckForUpdates = func() {}
	for _, language := range []string{"de", "uk", "pl", "fr", "nl", "pt-br"} {
		p.eval(`window.old = true, setLanguage(` + quoted(language) + `)`)
		p.wait(`typeof old === 'undefined' && document.documentElement?.lang === ` + quoted(language) + ` && typeof state === 'object' && !!document.querySelector('.sheet textarea')`)
		p.eval(`document.body.classList.add('titlebar'), state.dirty = true, showStatus()`)
		fits := `[...document.querySelectorAll('header > :not([hidden]), header button, #settings button, #settings select')].every((n) => {
			const box = n.getBoundingClientRect(); return !box.width || box.right <= innerWidth && n.scrollWidth <= n.clientWidth + 1 || n.id === 'file' || n.tagName === 'SELECT' && box.right <= innerWidth; })`
		p.is(fits)
		p.is(`$('gear').getBoundingClientRect().right <= innerWidth && $('file').getBoundingClientRect().width > 0`)
		p.click("#gear")
		p.is(fits)
		p.click("#back")
	}
}
