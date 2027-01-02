package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
)

// openedAt is like opened, with a folder and file name that have umlauts and
// spaces.
func openedAt(t *testing.T) (*Server, string) {
	t.Helper()
	raw, err := os.ReadFile(writePackage(t))
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(t.TempDir(), "Übungen für die Schüler")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "Prüfung Nr 1 – Äpfel und Öl.h5p")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return reopened(t, path), path
}

func reopened(t *testing.T, path string) *Server {
	t.Helper()
	s, err := New(fstest.MapFS{"core/js/h5p.js": {Data: []byte("core")}}, contentTypes(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Open(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// changeWithMedia changes a text and adds a recording, and returns its name.
func changeWithMedia(t *testing.T, s *Server) string {
	t.Helper()
	added, err := s.addMedia("audio", ".mp3", mediaFixture(t, "silence.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	name := added["path"].(string)
	value, _ := json.Marshal(name)
	if w := request(s, "POST", "/api/edits", `[{"path":["question"],"value":"Frage über Öl"},{"path":["sound"],"value":`+string(value)+`}]`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	return name
}

func saveWorks(t *testing.T, s *Server, path, media string) {
	t.Helper()
	if w := request(s, "POST", "/api/save", `{}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	again := reopened(t, path)
	defer again.Close()
	if !strings.Contains(string(again.pkg.Content()), "Frage über Öl") || entry(t, path, "content/"+media) != string(mediaFixture(t, "silence.mp3")) ||
		entry(t, path, "content/images/a.png") != "picture" {
		t.Error("the change or a file is missing after opening again")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".opencourseauthor-*")); len(left) > 0 {
		t.Error("temporary files left behind", left)
	}
}

// saveRefused checks that the failed save changed nothing and the open exercise
// still works.
func saveRefused(t *testing.T, s *Server, path, media string, before []byte) {
	t.Helper()
	if w := request(s, "POST", "/api/save", `{}`); w.Code == 200 {
		t.Fatal("save must fail")
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Error("the file was touched", err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".opencourseauthor-*")); len(left) > 0 {
		t.Error("temporary files left behind", left)
	}
	if !s.Unsaved() || !strings.Contains(string(s.pkg.Content()), "Frage über Öl") {
		t.Error("the change is lost")
	}
	for target, want := range map[string]string{
		"/h5p/content/1/" + media:               string(mediaFixture(t, "silence.mp3")),
		"/h5p/content/1/images/a.png":           "picture",
		"/h5p/libraries/H5P.Quiz-1.2.7/quiz.js": "let quiz;",
	} {
		if w := request(s, "GET", target, ""); w.Code != 200 || w.Body.String() != want {
			t.Errorf("%s: %d %s", target, w.Code, w.Body)
		}
	}
}

func TestSaveAndOpenAgainWithUmlauts(t *testing.T) {
	s, path := openedAt(t)
	saveWorks(t, s, path, changeWithMedia(t, s))
}

func TestSaveRefused(t *testing.T) {
	unix := runtime.GOOS != "windows"
	for name, c := range map[string]struct {
		block func(t *testing.T, path string) (release func())
		fails bool
	}{
		"write-protected file": {func(t *testing.T, path string) func() {
			if err := os.Chmod(path, 0o444); err != nil {
				t.Fatal(err)
			}
			return func() { os.Chmod(path, 0o644) }
		}, !unix},
		"file open elsewhere": {func(t *testing.T, path string) func() {
			other, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			return func() { other.Close() }
		}, !unix},
		"write-protected folder": {func(t *testing.T, path string) func() {
			if !unix || os.Geteuid() == 0 {
				t.Skip("the folder cannot be write-protected here")
			}
			if err := os.Chmod(filepath.Dir(path), 0o555); err != nil {
				t.Fatal(err)
			}
			return func() { os.Chmod(filepath.Dir(path), 0o755) }
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			s, path := openedAt(t)
			media := changeWithMedia(t, s)
			before, _ := os.ReadFile(path)
			release := c.block(t, path)
			defer release()
			if c.fails {
				saveRefused(t, s, path, media, before)
				release()
			}
			saveWorks(t, s, path, media)
		})
	}
}

// A dialog that leaves out the ending has not asked about the file with the
// full name.
func TestAddedEndingReplacesNothing(t *testing.T) {
	s, _ := opened(t)
	s.frames.vendor = emptyCore()
	folder := t.TempDir()
	for _, name := range []string{"Kurs für Jörg.h5p", "Kurs für Jörg.zip", "Kurs für Jörg.mcpb", "Kurs für Jörg.ocdesign"} {
		os.WriteFile(filepath.Join(folder, name), []byte("somebody's work"), 0o644)
	}
	typed := filepath.Join(folder, "Kurs für Jörg")
	s.AskTarget = func(string) (string, error) { return typed, nil }
	s.AskPage = func(string) (string, error) { return typed, nil }
	s.AskDesign = func(string) (string, error) { return typed, nil }

	request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"Neu","language":"en"}`)
	if w := request(s, "POST", "/api/save", `{}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"file":"Kurs für Jörg (2).h5p"`) {
		t.Error(w.Code, w.Body)
	}
	if err := s.saveDesigns(func(all *designs) { all.List, all.Current = []design{{ID: "a", Name: "A"}}, "a" }); err != nil {
		t.Fatal(err)
	}
	s.UseAI(memory{}, nil)
	for _, target := range []string{"/api/design/export", "/api/scorm", "/api/ai/bundle"} {
		if w := request(s, "POST", target, `{}`); w.Code != 200 {
			t.Error(target, w.Code, w.Body)
		}
	}
	for _, name := range []string{"Kurs für Jörg.h5p", "Kurs für Jörg.zip", "Kurs für Jörg.mcpb", "Kurs für Jörg.ocdesign"} {
		if raw, _ := os.ReadFile(filepath.Join(folder, name)); string(raw) != "somebody's work" {
			t.Error("replaced without asking:", name)
		}
	}
}
