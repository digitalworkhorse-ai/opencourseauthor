package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// draftWindow is one window of the program. All that are given the same folder share
// their settings and drafts.
func draftWindow(t *testing.T, folder string) *Server {
	t.Helper()
	s, _ := opened(t)
	s.Recent, s.SettingsFile = true, filepath.Join(folder, "settings.json")
	t.Cleanup(s.Close)
	return s
}

func newSet(t *testing.T, s *Server, title string) {
	t.Helper()
	if w := request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"`+title+`","language":"en"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
}

func write(t *testing.T, s *Server, text string) {
	t.Helper()
	if w := request(s, "POST", "/api/edits", `[{"path":["intro"],"value":"`+text+`"}]`); w.Code != 200 {
		t.Fatal(w.Body)
	}
}

// keptDraft makes a draft in s and returns its file.
func keptDraft(t *testing.T, s *Server, text string) string {
	t.Helper()
	newSet(t, s, "Draft")
	write(t, s, text)
	if s.Unsaved() {
		t.Fatal("no draft")
	}
	files := s.drafts()
	if len(files) != 1 {
		t.Fatal(files)
	}
	return files[0]
}

func openID(s *Server, file, more string) int {
	return request(s, "POST", "/api/recent", `{"id":"`+recentID(file)+`"`+more+`}`).Code
}

// onlyFor checks that owner has the draft and other cannot get at it.
func onlyFor(t *testing.T, owner, other *Server, file string) {
	t.Helper()
	if files := owner.drafts(); len(files) != 1 || files[0] != file {
		t.Error("the window does not see its own draft:", files)
	}
	if list := request(other, "GET", "/api/recent", "").Body.String(); strings.Contains(list, recentID(file)) {
		t.Error("another window is offered the draft")
	}
	if openID(other, file, "") == 200 || openID(other, file, `,"remove":true`) == 200 {
		t.Error("another window got the draft through an old id")
	}
	if err := other.openDraft(file); err == nil {
		t.Error("another window opened the draft")
	}
	other.mu.Lock()
	err := other.removeDraft(filepath.Base(filepath.Dir(file)))
	other.mu.Unlock()
	if err == nil {
		t.Error("another window removed the draft")
	}
	if _, err := os.Stat(file); err != nil {
		t.Error(err)
	}
}

func free(t *testing.T, other *Server, file string) {
	t.Helper()
	if files := other.drafts(); len(files) == 0 || !strings.Contains(strings.Join(files, "\n"), file) {
		t.Fatal("the draft is still locked:", files)
	}
}

func TestDraftBelongsToOneWindow(t *testing.T) {
	folder := t.TempDir()
	a, b := draftWindow(t, folder), draftWindow(t, folder)
	file := keptDraft(t, a, "one")
	onlyFor(t, a, b, file)
	// Opening what the window holds already goes on with it.
	if code := openID(a, file, ""); code != 200 {
		t.Fatal(code)
	}
	onlyFor(t, a, b, file)

	newSet(t, a, "Next") // switching gives it up
	free(t, b, file)
	// Listing keeps nothing locked.
	b.drafts()
	free(t, a, file)
	if code := openID(b, file, ""); code != 200 {
		t.Fatal(code)
	}
	onlyFor(t, b, a, file)

	b.Close()
	free(t, a, file)
	if code := openID(a, file, `,"remove":true`); code != 200 {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Error("the folder is still there", err)
	}
}

// Issue 41: both windows want the same draft, one saves it.
func TestDraftSavedWhileAnotherWindowWantsIt(t *testing.T) {
	folder := t.TempDir()
	a, b := draftWindow(t, folder), draftWindow(t, folder)
	file := keptDraft(t, a, "from a")
	newSet(t, a, "Meanwhile")
	if openID(a, file, "") != 200 {
		t.Fatal("a cannot open it")
	}
	// Should b get the draft all the same, it must not lose what it does there.
	texts := []string{"from a"}
	if openID(b, file, "") == 200 {
		t.Error("both windows have the draft")
		write(t, b, "from b")
		if b.Unsaved() {
			t.Fatal("b has no checkpoint")
		}
		texts = append(texts, "from b")
	}
	target := filepath.Join(folder, "final.h5p")
	a.AskTarget = func(string) (string, error) { return target, nil }
	if w := request(a, "POST", "/api/save", "{}"); w.Code != 200 {
		t.Fatal(w.Body)
	}
	newSet(t, b, "Other")
	var all strings.Builder
	for _, one := range append(b.drafts(), target) {
		all.WriteString(entry(t, one, "content/content.json"))
	}
	for _, text := range texts {
		if !strings.Contains(all.String(), text) {
			t.Error("lost:", text)
		}
	}
}

func TestSavingGivesTheDraftUp(t *testing.T) {
	folder := t.TempDir()
	a := draftWindow(t, folder)
	file := keptDraft(t, a, "one")
	a.AskTarget = func(string) (string, error) { return filepath.Join(folder, "final.h5p"), nil }
	if w := request(a, "POST", "/api/save", "{}"); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if a.draft.lease != nil || a.draft.id != "" {
		t.Error("the window still holds the draft")
	}
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Error("the folder is still there", err)
	}
}

// Versions before the lock left drafts without the file for it.
func TestDraftWithoutLockFile(t *testing.T) {
	folder := t.TempDir()
	a, b := draftWindow(t, folder), draftWindow(t, folder)
	file := keptDraft(t, a, "old")
	a.Close()
	if err := os.Remove(filepath.Join(filepath.Dir(file), "active")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	free(t, b, file)
	if openID(b, file, "") != 200 {
		t.Fatal("not openable")
	}
	onlyFor(t, b, draftWindow(t, folder), file)
}

func TestRemovedDraftIsWrittenAgain(t *testing.T) {
	for name, remove := range map[string]func(file string) error{
		"file":   os.Remove,
		"folder": func(file string) error { return os.RemoveAll(filepath.Dir(file)) },
	} {
		for _, reopened := range []bool{false, true} {
			folder := t.TempDir()
			a, b := draftWindow(t, folder), draftWindow(t, folder)
			file := keptDraft(t, a, "keep me")
			if reopened {
				newSet(t, a, "Meanwhile")
				if openID(a, file, "") != 200 {
					t.Fatal("not openable")
				}
			}
			// Windows does not remove the folder with the open lock file.
			if err := remove(file); err != nil {
				t.Log(name, err)
				continue
			}
			newSet(t, a, "Next")
			files := b.drafts()
			if len(files) != 1 || !strings.Contains(entry(t, files[0], "content/content.json"), "keep me") {
				t.Error(name, reopened, "lost:", files)
			}
		}
	}
}

func TestDraftThatCannotBeWrittenKeepsTheWarning(t *testing.T) {
	for _, reopened := range []bool{false, true} {
		a := draftWindow(t, t.TempDir())
		file := keptDraft(t, a, "still here")
		if reopened { // then nothing in it counts as changed
			newSet(t, a, "Meanwhile")
			if openID(a, file, "") != 200 {
				t.Fatal("not openable")
			}
		}
		// A folder in its place cannot be written, not even by root.
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(file, 0o700); err != nil {
			t.Fatal(err)
		}
		if !a.Unsaved() {
			t.Error(reopened, "would be closed without a warning")
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if a.Unsaved() {
			t.Error(reopened, "not written again")
		}
		if _, err := os.Stat(file); err != nil {
			t.Error(reopened, err)
		}
	}
}
