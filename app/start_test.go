package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartWithAFile(t *testing.T) {
	folder := t.TempDir()
	broken := filepath.Join(folder, "broken.h5p")
	os.WriteFile(broken, []byte("no archive"), 0o600)
	for _, file := range []string{broken, filepath.Join(folder, "missing.h5p")} {
		s, _ := opened(t)
		start := s.OpenAtStart(file)
		if start.Err == nil || s.Said(start.Err).Error() == start.Err.Error() {
			t.Error("nothing to tell the user:", start.Err)
		}
		// Windows and Linux ask for it again. That must not tell the user twice.
		if start.Repeats(filepath.Join(folder, "other.h5p")) || !start.Repeats(file) {
			t.Error("the event of the system is not recognised:", file)
		}
		if start.Repeats(file) {
			t.Error("a later double click is ignored")
		}
	}

	s, path := opened(t)
	t.Chdir(filepath.Dir(path))
	start := s.OpenAtStart(filepath.Base(path))
	if start.Err != nil || !strings.HasSuffix(s.pkg.Path(), "quiz.h5p") || !start.Repeats(path) { // as macOS names it
		t.Error(start.Err)
	}
	var none *Start
	if none.Repeats(path) {
		t.Error("started without a file")
	}
}

func TestExportNameWithoutEnding(t *testing.T) {
	s, path := opened(t)
	upper := filepath.Join(filepath.Dir(path), "X.H5P")
	raw, err := os.ReadFile(path) // a copy, Windows does not rename an open file
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(upper, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Open(upper); err != nil {
		t.Fatal(err)
	}
	var offered []string
	s.AskPage = func(name string) (string, error) { offered = append(offered, name); return "", nil }
	request(s, "POST", "/api/page", `{}`)
	request(s, "POST", "/api/scorm", `{}`)
	if strings.Join(offered, " ") != "X.html X.zip" {
		t.Error(offered)
	}
}
