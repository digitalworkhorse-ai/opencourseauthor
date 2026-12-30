package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDrafts(t *testing.T) {
	s, _ := opened(t)
	folder := t.TempDir()
	s.Recent, s.SettingsFile = true, filepath.Join(folder, "settings.json")
	list := func() (out struct{ Files []recentFile }) {
		answer := request(s, "GET", "/api/recent", "")
		if strings.Contains(answer.Body.String(), folder) {
			t.Error("the page learns a path")
		}
		json.Unmarshal(answer.Body.Bytes(), &out)
		return out
	}
	create := func(title string) {
		request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"`+title+`","language":"en"}`)
	}
	create("Empty")
	if len(list().Files) != 0 || s.Unsaved() {
		t.Fatal("an empty exercise is no draft")
	}
	edit := func(text string) {
		request(s, "POST", "/api/edits", `[{"path":["intro"],"value":"`+text+`"}]`)
	}
	edit("one")
	if files := list().Files; len(files) != 1 || !files[0].Draft || files[0].Name != "Empty.h5p" {
		t.Fatal(files)
	}
	if s.Unsaved() {
		t.Error("nothing is lost, so nobody has to be asked")
	}
	edit("two")
	create("Second") // keeps the first as it was
	first := list().Files[0]
	open := func(id string) string {
		return request(s, "POST", "/api/recent", `{"id":"`+id+`"}`).Body.String()
	}
	if state := open(first.ID); !strings.Contains(state, `"two"`) || !strings.Contains(state, `"dirty":true`) || !strings.Contains(state, `"fresh":false`) {
		t.Fatal(state)
	}
	edit("three")
	if files := list().Files; len(files) != 1 || files[0].ID != first.ID {
		t.Error("it is still the same draft", files)
	}

	// Saving makes a file of it.
	target := filepath.Join(folder, "saved.h5p")
	s.AskTarget = func(string) (string, error) { return target, nil }
	request(s, "POST", "/api/save", "{}")
	if files := list().Files; len(files) != 1 || files[0].Draft || files[0].Name != "saved.h5p" {
		t.Error(files)
	}
	if left, _ := os.ReadDir(filepath.Join(folder, "drafts")); len(left) != 0 {
		t.Error("the draft is still there")
	}

	create("Third")
	edit("x")
	id := list().Files[0].ID
	request(s, "POST", "/api/recent", `{"forget":true}`)
	if files := list().Files; len(files) != 1 {
		t.Error("forgetting files must not remove drafts", files)
	}
	request(s, "POST", "/api/recent", `{"id":"`+id+`","remove":true}`)
	if len(list().Files) != 0 || s.pkg != nil {
		t.Error("the draft was not removed")
	}
	if _, err := os.Stat(target); err != nil {
		t.Error(err)
	}
	create("Last")
}
