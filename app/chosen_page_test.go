package app

// Choosing a folder on the start page, tried in the headless Chromium of
// richtext_test.go.

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
)

// countingAI is the scripted assistant, which can be offline.
type countingAI struct {
	scriptedAI
	asked   *atomic.Int32
	offline *atomic.Bool
}

func (c countingAI) Complete(ctx context.Context, instructions, input string, schema map[string]any) (string, error) {
	c.asked.Add(1)
	if c.offline.Load() {
		return "", ai.ErrOffline
	}
	return c.scriptedAI.Complete(ctx, instructions, input, schema)
}

type chosenPage struct {
	*page
	asked   atomic.Int32
	offline atomic.Bool
	inputs  []string
}

// onStartPage shows the start page of a program that can pick the folder.
func onStartPage(t *testing.T, root, provider string) *chosenPage {
	t.Helper()
	p := &chosenPage{page: openExercise(t, "H5P.MultiChoice", nil)}
	p.s.UseSettings(t.TempDir() + "/settings.json")
	p.s.UseAI(memory{"claude": "x"}, nil)
	p.s.settings.AI = provider
	p.s.assistant.client = func(string, string) (ai.Client, error) {
		return countingAI{scriptedAI{&p.inputs}, &p.asked, &p.offline}, nil
	}
	p.s.AskMaterial = func(bool) ([]string, error) { return []string{root}, nil }
	p.reload()
	return p
}

func (p *chosenPage) reload() {
	p.t.Helper()
	p.eval(`window.old = true, location.reload()`)
	p.wait(`typeof old === 'undefined' && document.readyState === 'complete' && typeof state === 'object' && !!document.querySelector('.sheet textarea') && !!aiAccount`)
	p.click("#home")
	p.wait(`choosing === 'home' && $('assist').classList.contains('begin')`)
}

const (
	chosenDialog = `document.querySelector('dialog.chosen')`
	chosenReady  = `!!document.querySelector('dialog.chosen[open] .buttons .primary:not([disabled])')`
	ticked       = `[...document.querySelectorAll('dialog.chosen li input')].map((n) => n.checked).join()`
	goButton     = `dialog.chosen .buttons .primary`
)

// tap scrolls to something and clicks it.
func (p *chosenPage) tap(selector string) {
	p.t.Helper()
	p.eval(`document.querySelector(` + quoted(selector) + `).scrollIntoView({ block: 'center' })`)
	p.click(selector)
}

func (p *chosenPage) sent(times int32) {
	p.t.Helper()
	if got := p.asked.Load(); got != times {
		p.t.Error("the provider was asked", got, "times, want", times)
	}
}

func TestChooseFolderOnTheStartPage(t *testing.T) {
	markup := "<img src=x onerror=alert(1)>.txt"
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no such names")
	}
	root := teaching(t, map[string]string{"a.txt": "Alpha.", markup: "Bravo.", "old.doc": "x"})
	p := onStartPage(t, root, "claude")
	p.is(`$('choosefolder').textContent === 'Choose folder' && $('choosefolder').className === 'all' && !!$('choosefolder').closest('#assist .note')`)
	p.eval(`$('task').value = 'for beginners', $('task').dispatchEvent(new Event('input'))`)
	p.click("#choosefolder")
	p.wait(chosenReady)
	// Names are text, the description is taken along.
	p.is(`!` + chosenDialog + `.querySelector('img') && ` + chosenDialog + `.textContent.includes('<img src=x onerror=alert(1)>.txt')`)
	p.is(chosenDialog + `.querySelector('textarea').value === 'for beginners' && ` + chosenDialog + `.textContent.includes('old.doc')`)
	p.is(chosenDialog + `.textContent.includes('sent to Claude, search words for pictures to Wikimedia Commons')`)
	p.sent(0)

	// One document is left out. Cancelling the plan brings everything back.
	p.tap("dialog.chosen li input")
	p.wait(chosenReady)
	p.eval(chosenDialog + `.querySelector('textarea').value = 'short', ` + chosenDialog + `.querySelector('textarea').dispatchEvent(new Event('input'))`)
	p.sent(0)
	p.tap(goButton)
	p.wait(`!!document.querySelector('dialog.planned[open]')`)
	p.sent(1)
	p.press("Escape", 0)
	p.wait(chosenReady)
	p.is(ticked + ` === 'false,true' && ` + chosenDialog + `.querySelector('textarea').value === 'short' && choosing === 'home'`)

	// So does a request that fails, with the reason.
	p.offline.Store(true)
	p.tap(goButton)
	p.wait(`!!document.querySelector('dialog.chosen[open] .warn[role=alert]:not([hidden])')`)
	p.wait(chosenReady)
	p.is(chosenDialog + `.querySelector('.warn[role=alert]').textContent === texts.ai.offline && ` + ticked + ` === 'false,true'`)
	p.offline.Store(false)

	// A cancel while it writes comes back too.
	p.tap(goButton)
	p.wait(`!!document.querySelector('dialog.planned[open]')`)
	p.press("Enter", 0) // on "Create"
	p.wait(`queue.then(() => true)`)
	p.wait(`state.open && !choosing && !document.querySelector('dialog') && !$('task').readOnly`)
	if got := p.asked.Load(); got != 5 {
		t.Error("asked", got, "times") // plan, plan that failed, plan, writing, check
	}
	for _, input := range p.inputs {
		if strings.Contains(input, "Alpha") == strings.Contains(input, "Bravo") {
			t.Error("not only the selected document:", input)
		}
	}
}

func TestChooseFolderConnectsAndReturns(t *testing.T) {
	root := teaching(t, map[string]string{"a.txt": "Alpha.", "b.txt": "Bravo."})
	p := onStartPage(t, root, "")
	p.click("#choosefolder")
	p.wait(chosenReady)
	p.is(chosenDialog + `.querySelector('.buttons .primary').textContent === texts.ai.connect`)
	p.tap("dialog.chosen li input")
	p.tap("dialog.chosen input[type=radio]:not(:checked)")
	p.wait(chosenReady)
	p.tap(goButton)
	p.wait(`!!document.querySelector('dialog.ai[open]')`)
	p.eval(`const key = document.querySelector('dialog.ai input[type=password]'); key.value = 'good', key.form.requestSubmit()`)
	p.wait(`!!aiAccount.provider && !!document.querySelector('dialog.ai .primary')`)
	p.tap("dialog.ai .primary")
	p.wait(`!document.querySelector('dialog.ai')`)
	p.wait(chosenReady)
	p.is(ticked + ` === 'false,true' && document.querySelectorAll('dialog.chosen input[type=radio]')[1].checked`)
	p.is(chosenDialog + `.querySelector('.buttons .primary').textContent === texts.ai.make`)
	p.is(chosenDialog + `.textContent.includes('Exercises: 1')`)
	if p.asked.Load() != 0 || p.s.folder().On {
		t.Error("it started without a click")
	}
	p.tap(goButton)
	p.wait(`!!document.querySelector('dialog.folder[open]') && !document.querySelector('dialog.chosen')`)
	p.is(`document.querySelector('dialog.folder').textContent.includes(texts.ai.folderOnly.replace('{count}', 1))`)
	if f := p.s.folder(); !f.On || len(f.Only) != 1 || f.Only[0] != "b.txt" {
		t.Errorf("%+v", f)
	}
}

// "Select at least one document" only shows when there is something to select.
func TestChooseFolderAsksToSelectOnlyWithDocuments(t *testing.T) {
	for name, one := range map[string]struct {
		files map[string]string
		hint  string
	}{
		"empty":           {nil, "fromEmpty"},
		"only unreadable": {map[string]string{"scan.txt": " ", "old.doc": "x"}, "fromOnlyUnreadable"},
	} {
		t.Run(name, func(t *testing.T) {
			p := onStartPage(t, teaching(t, one.files), "claude")
			p.click("#choosefolder")
			p.wait(`!!` + chosenDialog + `?.textContent.includes(texts.ai.` + one.hint + `)`)
			p.is(`!` + chosenDialog + `.textContent.includes(texts.ai.fromNone)`)
		})
	}
	t.Run("all deselected", func(t *testing.T) {
		p := onStartPage(t, teaching(t, map[string]string{"a.txt": "Alpha."}), "claude")
		p.click("#choosefolder")
		p.wait(chosenReady)
		p.is(`!` + chosenDialog + `.textContent.includes(texts.ai.fromNone)`)
		p.tap("dialog.chosen li input")
		p.wait(chosenDialog + `.querySelector('.facts').textContent === texts.ai.fromNone`)
	})
}

// Without material, as in the browser edition, there is no button.
func TestNoFolderButtonWithoutMaterial(t *testing.T) {
	p := onStartPage(t, teaching(t, nil), "claude")
	p.is(`!!$('choosefolder')`)
	p.eval(`window.webFooter = () => ({ note: '', links: [] }), showAssist()`)
	p.is(`$('assist').hidden`) // nothing of the field is there in a browser
	p.s.AskMaterial = nil
	p.reload()
	p.is(`!$('choosefolder') && !$('assist').hidden`)
}

// A long folder scrolls, and nothing is cut off in the smallest window.
func TestChooseFolderFitsTheNarrowWindow(t *testing.T) {
	files := map[string]string{"scan.txt": " "}
	for i := range 60 {
		files[fmt.Sprintf("Sehr-langer-Dateiname-ohne-Leerzeichen-%s-%02d.txt", strings.Repeat("x", 90), i)] = strings.Repeat("Alpha. ", 2000)
	}
	p := onStartPage(t, teaching(t, files), "claude")
	p.send("Emulation.setDeviceMetricsOverride", map[string]any{"width": 900, "height": 560, "deviceScaleFactor": 1, "mobile": false})
	for _, language := range []string{"de", "uk", "pl", "fr", "nl", "pt-br"} {
		// Not awaited: the reload it ends with can take the answer with it.
		p.eval(`window.old = true, void setLanguage(` + quoted(language) + `)`)
		p.wait(`typeof old === 'undefined' && document.documentElement?.lang === ` + quoted(language) + ` && typeof state === 'object' && !!document.querySelector('.sheet textarea') && !!aiAccount`)
		p.click("#home")
		p.wait(`!!$('choosefolder')`)
		p.is(`$('choosefolder').getBoundingClientRect().right <= innerWidth && $('choosefolder').getBoundingClientRect().width > 0`)
		p.click("#choosefolder")
		p.wait(chosenReady)
		for range 2 { // both ways
			p.is(`(() => { const d = ` + chosenDialog + `; return d.scrollWidth <= d.clientWidth && d.getBoundingClientRect().bottom <= innerHeight &&
				[...d.querySelectorAll('button, ul, textarea, p')].every((n) => !n.offsetParent || n.scrollWidth <= n.clientWidth + 1 || n.tagName === 'TEXTAREA'); })()`)
			p.is(`(() => { const list = document.querySelector('dialog.chosen ul'); return list.scrollHeight > list.clientHeight && getComputedStyle(list).overflowY === 'auto'; })()`)
			p.tap("dialog.chosen input[type=radio]:not(:checked)")
		}
		p.press("Escape", 0)
		p.wait(`!document.querySelector('dialog')`)
	}
}
