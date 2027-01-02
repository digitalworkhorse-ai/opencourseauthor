package app

import (
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// draftsIn lets the server keep drafts and returns the place for them.
func draftsIn(t *testing.T, s *Server) string {
	t.Helper()
	folder := t.TempDir()
	s.Recent, s.SettingsFile = true, filepath.Join(folder, "settings.json")
	t.Cleanup(s.Close)
	return filepath.Join(folder, "drafts")
}

// A dropped file may be called "X.H5P". Its draft must be listed like others,
// because nobody is asked before it is closed.
func TestDraftOfFileWithUpperCaseEnding(t *testing.T) {
	s, path := opened(t)
	draftsIn(t, s)
	raw, _ := os.ReadFile(path)
	if w := request(s, "POST", "/api/drop/open?name=Kurs.H5P", string(raw)); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := request(s, "POST", "/api/edits", `[{"path":["question"],"value":"mine"}]`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if s.Unsaved() {
		return // the user is asked, nothing is lost
	}
	if files := s.drafts(); len(files) != 1 {
		t.Fatal("the change is nowhere to be found:", files)
	}
}

// On Windows the two spellings are one file.
func TestDraftWithTitleInOtherCase(t *testing.T) {
	s, _ := opened(t)
	draftsIn(t, s)
	for i, title := range []string{"quiz", "Quiz"} {
		if i == 0 {
			request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"quiz","language":"en"}`)
		} else if err := s.pkg.SetMetadata([]byte(`{"title":"Quiz"}`)); err != nil {
			t.Fatal(err)
		}
		request(s, "POST", "/api/edits", `[{"path":["intro"],"value":"`+title+`"}]`)
		if s.Unsaved() {
			t.Fatal("no draft")
		}
		files := s.drafts()
		if len(files) != 1 || !strings.Contains(entry(t, files[0], "content/content.json"), title) {
			t.Fatal(title, files)
		}
	}
}

// A draft that was listed under another spelling is not an old one.
func TestDraftIsNotRemovedUnderAnotherName(t *testing.T) {
	s, _ := opened(t)
	folder := draftsIn(t, s)
	request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"Quiz","language":"en"}`)
	request(s, "POST", "/api/edits", `[{"path":["intro"],"value":"one"}]`)
	if s.Unsaved() {
		t.Fatal("no draft")
	}
	written := s.drafts()[0]
	// A second name for the same file, as a disk without case has.
	second := filepath.Join(filepath.Dir(written), "other.h5p")
	if err := os.Link(written, second); err != nil {
		t.Skip("no hard links here:", err)
	}
	removeOtherDrafts(filepath.Join(folder, s.draft.id), "other.h5p")
	if _, err := os.Stat(written); err != nil {
		t.Error("the draft was removed:", err)
	}
}

func TestDraftWithLongTitle(t *testing.T) {
	s, _ := opened(t)
	draftsIn(t, s)
	title := strings.Repeat("Prüfung über Öle ", 20)
	request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"`+title+`","language":"en"}`)
	request(s, "POST", "/api/edits", `[{"path":["intro"],"value":"mine"}]`)
	if s.Unsaved() || len(s.drafts()) != 1 {
		t.Error("no draft was kept")
	}
}

func TestNamesFromTitles(t *testing.T) {
	s, _ := opened(t)
	for title, want := range map[string]string{
		"CON": "_CON.h5p", "nul": "_nul.h5p", "Com1": "_Com1.h5p", "LPT9.Teil": "_LPT9.Teil.h5p", "aux ": "_aux.h5p",
		"Console": "Console.h5p", "COM10": "COM10.h5p", "Äpfel: was?.": "Äpfel was.h5p", " .. ": "exercise.h5p",
	} {
		request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"`+title+`","language":"en"}`)
		if got := fileName(s.pkg); got != want {
			t.Errorf("%q: %q, want %q", html.UnescapeString(title), got, want)
		}
	}
	request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"`+strings.Repeat("ö", 400)+`","language":"en"}`)
	if got := fileName(s.pkg); len(got) > 160 || !utf8.ValidString(got) {
		t.Error(len(got), got)
	}
}

// Designs that cannot be read stay on the disk.
func TestDamagedDesignsAreKept(t *testing.T) {
	s, _ := opened(t)
	folder := t.TempDir()
	file := filepath.Join(folder, "design.json")
	s.SettingsFile = filepath.Join(folder, "settings.json")
	for _, broken := range []string{"first {", "second {"} {
		os.WriteFile(file, []byte(broken), 0o600)
		s.loadDesign()
	}
	var kept []string
	files, _ := os.ReadDir(folder)
	for _, f := range files {
		raw, _ := os.ReadFile(filepath.Join(folder, f.Name()))
		kept = append(kept, string(raw))
	}
	if all := strings.Join(kept, "|"); !strings.Contains(all, "first {") || !strings.Contains(all, "second {") {
		t.Error("a damaged file was replaced:", all)
	}
}

func TestUnreadableDesignsAreNotReplaced(t *testing.T) {
	s, _ := opened(t)
	folder := t.TempDir()
	file := filepath.Join(folder, "design.json")
	s.SettingsFile = filepath.Join(folder, "settings.json")
	// A folder in its place cannot be read on any system, not even by root.
	if err := os.Mkdir(file, 0o700); err != nil {
		t.Fatal(err)
	}
	s.loadDesign()
	os.Remove(file) // whatever held it is gone, the designs are there again
	os.WriteFile(file, []byte(`{"list":[{"id":"a","name":"mine"}]}`), 0o600)
	err := s.saveDesigns(func(all *designs) { all.List = nil })
	if raw, _ := os.ReadFile(file); err == nil || !strings.Contains(string(raw), "mine") {
		t.Error("the designs were replaced", err)
	}
}
