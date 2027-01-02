package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistoryKeepsSettingsAndFieldUndoSeparate(t *testing.T) {
	p := openPage(t, "<p>First</p>")
	p.eval(`edit({path:['content'],value:[]})`)
	p.wait(`!$('undo').disabled`)
	p.click("#gear")
	p.wait(settingsOpen)
	p.click("#settingstitle")
	p.press("z", 2)
	p.is(`queue.then(()=>state.content.content.length===0&&$('changes').getClientRects().length===0)`)
	p.press("Escape", 0)
	p.wait(`!inSettings()`)
	p.click("#file")
	p.press("z", 2)
	p.wait(`state.content.content.length===1&&!$('redo').disabled`)
}

func TestHistoryControlsReturnAfterPendingTextInSettings(t *testing.T) {
	p := openPage(t, "<p>First</p>")
	p.into(".sheet .rich")
	p.write(" changed")
	p.click("#gear")
	p.wait(settingsOpen)
	p.wait(`queue.then(()=>JSON.stringify(state.content).includes(' changed'))`)
	p.is(`$('changes').getClientRects().length===0`)
	p.press("Escape", 0)
	p.wait(`!inSettings()`)
	p.is(`$('changes').getClientRects().length>0&&!$('undo').disabled`)
	p.click("#undo")
	p.wait(`!JSON.stringify(state.content).includes(' changed')`)
}

func TestHistoryCommitsUnsentTextBeforeUndo(t *testing.T) {
	for _, kind := range []string{"plain", "formatted"} {
		t.Run(kind, func(t *testing.T) {
			var p *page
			selector := ".sheet .question textarea"
			if kind == "plain" {
				p = openExercise(t, "H5P.MultiChoice", map[string]any{"question": "<p>Before</p>"})
			} else {
				p = openPage(t, "<p>Before</p>")
				selector = ".sheet .rich"
			}
			p.into(selector)
			p.write(" after")
			p.shows(true)
			p.is(`!$('undo').disabled&&$('redo').disabled`)
			p.click("#undo")
			p.wait(`queue.then(()=>!JSON.stringify(state.content).includes(' after')&&!$('redo').disabled)`)
			p.shows(false)
			p.click("#file")
			p.press("y", 2)
			p.wait(`JSON.stringify(state.content).includes(' after')&&$('redo').disabled`)
			p.click("#save")
			p.wait(`queue.then(()=>!state.dirty)`)
			saved := entry(t, p.path, "content/content.json")
			p.click("#undo")
			p.wait(`!JSON.stringify(state.content).includes(' after')&&state.dirty`)
			if entry(t, p.path, "content/content.json") != saved {
				t.Fatal("undo rewrote the saved file")
			}
			p.click("#redo")
			p.wait(`JSON.stringify(state.content).includes(' after')&&!state.dirty`)
		})
	}
}

func TestHistoryCanUndoNativeH5PTitleAfterReturning(t *testing.T) {
	p := openExercise(t, "H5P.MultiChoice", map[string]any{"question": "<p>Why</p>"})
	p.withFrames()
	// Observe insertion before clicking so even a fast frame load is caught.
	p.eval(`window.historyEditorLoaded=false; (()=>{
		const observer=new MutationObserver(()=>{const frame=$('h5p');if(!frame)return;
			observer.disconnect();frame.addEventListener('load',()=>historyEditorLoaded=true,{once:true});});
		observer.observe(document.body,{childList:true,subtree:true});})()`)
	p.click("#full")
	p.wait(`queue.then(()=>historyEditorLoaded)`)
	const title = `document.querySelector('iframe')?.contentDocument?.querySelector('.h5p-metadata-title-wrapper input, .field-name-extraTitle input')`
	for i := 0; p.inFrame(`$('h5p')`, `!!`+title) != "true"; i++ {
		if i == 200 {
			t.Fatal("native H5P editor did not load")
		}
		time.Sleep(50 * time.Millisecond)
	}
	p.eval(`$('h5p').focus()`)
	p.inFrame(`$('h5p')`, `(()=>{document.querySelector('iframe').focus();const n=`+title+`;n.focus();n.select()})()`)
	p.write("Native title")
	p.click("#simple")
	p.wait(`mode==='simple'&&state.title==='Native title'&&!$('undo').disabled`)
	p.click("#undo")
	p.wait(`state.title==='Page'&&!$('redo').disabled`)
	p.click("#redo")
	p.wait(`state.title==='Native title'`)
}

func TestHistoryDraftLeaseAndFreshPreferences(t *testing.T) {
	s, _ := opened(t)
	defer s.Close()
	draftsIn(t, s)
	do(t, s, "/api/new", `{"library":"H5P.Set 1.0","title":"Draft","language":"en"}`)
	do(t, s, "/api/edits", `[{"path":["intro"],"value":"First draft"}]`)
	if s.Unsaved() {
		t.Fatal("draft not kept")
	}
	original := s.drafts()[0]
	if !s.history.CanUndo() {
		t.Fatal("edit not recorded")
	}
	if err := s.Open(writePackage(t)); err != nil {
		t.Fatal(err)
	}
	if err := s.openDraft(original); err != nil {
		t.Fatal(err)
	}
	if s.history.CanUndo() || s.history.CanRedo() || s.typing || s.isFresh() {
		t.Fatal("history/fresh state leaked into reopened draft")
	}
	other, _ := opened(t)
	defer other.Close()
	other.Recent = true
	other.SettingsFile = s.SettingsFile
	if err := other.openDraft(original); err != errDraftOpen {
		t.Fatalf("draft lease not retained: %v", err)
	}
	do(t, s, "/api/edits", `[{"path":["intro"],"value":"Second draft"}]`)
	target := filepath.Join(t.TempDir(), "saved.h5p")
	s.AskTarget = func(string) (string, error) { return target, nil }
	do(t, s, "/api/save", `{}`)
	do(t, s, "/api/history", `{}`)
	if !strings.Contains(string(s.pkg.Content()), "First draft") || !s.pkg.Dirty() {
		t.Fatal("undo across draft save lost the prior content")
	}
	if _, err := os.Stat(original); !os.IsNotExist(err) {
		t.Fatal("saved draft still on disk", err)
	}

	full := full(t)
	do(t, full, "/api/preferences", `{"retry":false,"solution":false}`)
	do(t, full, "/api/new", `{"library":`+quoted(newestOf(t, full, "H5P.MultiChoice"))+`,"title":"Question","language":"en"}`)
	do(t, full, "/api/edits", `[{"path":["behaviour"],"value":{"enableRetry":true,"enableSolutionsButton":true}}]`)
	do(t, full, "/api/fresh", `{}`)
	var content struct{ Behaviour map[string]bool }
	json.Unmarshal(full.pkg.Content(), &content)
	if content.Behaviour["enableRetry"] || content.Behaviour["enableSolutionsButton"] || !full.isFresh() || full.history.CanUndo() {
		t.Fatal("example defaults or fresh history were not preserved")
	}
	do(t, full, "/api/content", `{"library":`+quoted(newestOf(t, full, "H5P.MultiChoice"))+`,"done":true,"params":{"params":`+string(full.pkg.Content())+`,"metadata":{"title":"Edited title"}}}`)
	if full.isFresh() || !full.history.CanUndo() {
		t.Fatal("metadata edit did not leave the fresh baseline")
	}
	do(t, full, "/api/history", `{}`)
	if !full.isFresh() || full.pkg.Manifest.Title != "Question" {
		t.Fatal("undo did not restore fresh metadata")
	}
}
