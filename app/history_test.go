package app

import (
	"fmt"
	"strings"
	"testing"
)

func TestHistoryAcrossEditorsAndSaves(t *testing.T) {
	s, file := opened(t)
	post := func(path, body string) {
		t.Helper()
		if w := request(s, "POST", "/api/"+path, body); w.Code != 200 {
			t.Fatal(path, w.Body)
		}
	}
	post("edits", `[{"path":["answers",0,"text"],"value":"B"}]`)
	changed := string(s.pkg.Content())
	post("content", `{"library":"H5P.Quiz 1.2","done":true,"params":{"params":{"answers":[]},"metadata":{"title":"Empty","license":"CC BY"}}}`)
	post("history", "{}")
	if s.pkg.Manifest.Title != "Quiz" || string(s.pkg.Content()) != changed || !s.Unsaved() {
		t.Fatal("partial undo")
	}
	post("history", "{}")
	if s.Unsaved() || string(s.pkg.Content()) != quiz {
		t.Fatal("undo did not restore original bytes")
	}
	post("history", `{"redo":true}`)
	post("save", "{}")
	post("history", `{"redo":true}`)
	if s.pkg.Manifest.Title != "Empty" || !s.Unsaved() {
		t.Fatal("lost redo on save")
	}
	post("history", "{}")
	if s.Unsaved() || entry(t, file, "content/content.json") != changed {
		t.Fatal("wrong saved state")
	}
	post("edits", `[{"path":["question"],"value":"Other"}]`)
	if s.history.CanRedo() {
		t.Fatal("redo after another change")
	}
	if err := s.Open(file); err != nil {
		t.Fatal(err)
	}
	if s.history.CanUndo() || s.history.CanRedo() {
		t.Fatal("history of another file")
	}
}

func TestHistoryGroupsEditsAndKeepsMedia(t *testing.T) {
	s, _ := opened(t)
	if err := s.pkg.AddMedia("images/photo.png", []byte("photo")); err != nil {
		t.Fatal(err)
	}
	change := `[{"path":["illustration"],"value":{"path":"images/photo.png"}},{"path":["question"],"value":"Photo"}]`
	for _, body := range []string{change, change} {
		if w := request(s, "POST", "/api/edits", body); w.Code != 200 {
			t.Fatal(w.Body)
		}
	}
	request(s, "POST", "/api/history", "{}")
	if string(s.pkg.Content()) != quiz || s.history.CanUndo() {
		t.Fatal("duplicate or partial step")
	}
	request(s, "POST", "/api/history", `{"redo":true}`)
	if _, ok := s.pkg.Media("content/images/photo.png"); !ok || !strings.Contains(string(s.pkg.Content()), "photo.png") {
		t.Fatal("missing photo")
	}
	for i := range 60 {
		request(s, "POST", "/api/edits", fmt.Sprintf(`[{"path":["question"],"value":"%d"}]`, i))
	}
	for range 50 {
		request(s, "POST", "/api/history", "{}")
	}
	if s.history.CanUndo() || !strings.Contains(string(s.pkg.Content()), `"question":"9"`) {
		t.Fatal("unbounded history")
	}
}

func TestExerciseHistoryButtonsAndShortcuts(t *testing.T) {
	p := openPage(t, "<p>First</p>")
	p.eval(`edit({path:['content'], value:[]})`)
	p.wait(`!$('undo').disabled`)
	p.click("#undo")
	p.wait(`state.content.content.length === 1 && !$('redo').disabled`)
	p.press("y", 2)
	p.wait(`state.content.content.length === 0`)
	p.press("z", 2)
	p.wait(`state.content.content.length === 1`)
	p.press("z", 10)
	p.wait(`state.content.content.length === 0 && $('redo').disabled`)
}
