package h5p

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// noTempFiles fails if a half written file is left in the folder.
func noTempFiles(t *testing.T, folder string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".opencourseauthor-") {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}

// named is the fixture in a folder and with a name that have umlauts and spaces.
func named(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(fixture(t))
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
	return path
}

// changed opens the package and changes a text and adds a picture.
func changed(t *testing.T, path string) *Package {
	t.Helper()
	p := open(t, path)
	if err := p.AddMedia("images/neu.png", []byte("new picture")); err != nil {
		t.Fatal(err)
	}
	if err := p.SetText("images/neu.png", "questions", 0, "params", "question"); err != nil {
		t.Fatal(err)
	}
	return p
}

func hasChange(t *testing.T, path string) {
	t.Helper()
	got := contents(t, path)
	if !strings.Contains(got[contentName], "images/neu.png") || got["content/images/neu.png"] != "new picture" {
		t.Errorf("the change or the picture is missing in %s", path)
	}
	if got["content/videos/clip.mp4"] != strings.Repeat("video", 50000) {
		t.Error("the video differs")
	}
}

// refused checks that a failed save left everything as it was and that the
// package can still be read and saved.
func refused(t *testing.T, p *Package, target string, before []byte) {
	t.Helper()
	if after, err := os.ReadFile(p.Path()); err != nil || !bytes.Equal(before, after) {
		t.Error("the file was touched", err)
	}
	noTempFiles(t, filepath.Dir(p.Path()))
	noTempFiles(t, filepath.Dir(target))
	if !p.Dirty() {
		t.Error("the change counts as saved")
	}
	if data, ok := p.Media("content/images/neu.png"); !ok || string(data) != "new picture" {
		t.Error("the added picture is gone")
	}
	f := p.File("content/videos/clip.mp4")
	if f == nil {
		t.Fatal("the video is gone")
	}
	if data, err := ReadFile(f); err != nil || string(data) != strings.Repeat("video", 50000) {
		t.Error("the package cannot be read any more:", err)
	}
}

func saved(t *testing.T, p *Package, path string) {
	t.Helper()
	if err := p.Save(path); err != nil {
		t.Fatal(err)
	}
	hasChange(t, path)
	noTempFiles(t, filepath.Dir(path))
}

func TestRoundTripWithUmlautsAndSpaces(t *testing.T) {
	path := named(t)
	p := changed(t, path)
	saved(t, p, path)
	p.Close()

	again := open(t, path)
	if !slices.ContainsFunc(again.files, func(f *zip.File) bool { return f.Name == "content/images/neu.png" }) {
		t.Fatal("no picture after opening again")
	}
	if err := again.SetText("zwei", "questions", 1, "params", "question"); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(path), "Kopie für Jürgen.h5p")
	if err := again.Save(other); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(open(t, other).Content()), `"zwei"`) {
		t.Error("the second change is missing")
	}
	noTempFiles(t, filepath.Dir(path))
}

// Windows does not replace a write-protected file. Elsewhere only the folder
// decides, and the protection stays on the new file.
func TestSaveOnReadOnlyTarget(t *testing.T) {
	path := named(t)
	p := changed(t, path)
	before, _ := os.ReadFile(path)
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o644) })
	if runtime.GOOS == "windows" {
		if err := p.Save(path); err == nil {
			t.Fatal("a write-protected file was replaced")
		}
		refused(t, p, path, before)
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		saved(t, p, path)
		return
	}
	saved(t, p, path)
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o444 {
		t.Error("the protection is gone", err)
	}
}

// Another program that has the file open blocks Windows from replacing it.
func TestSaveOnOpenTarget(t *testing.T) {
	path := named(t)
	p := changed(t, path)
	before, _ := os.ReadFile(path)
	other, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if runtime.GOOS == "windows" {
		if err := p.Save(path); err == nil {
			t.Fatal("an open file was replaced")
		}
		refused(t, p, path, before)
		if err := other.Close(); err != nil {
			t.Fatal(err)
		}
	}
	saved(t, p, path)
}

func TestSaveInReadOnlyFolder(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("the folder cannot be write-protected here")
	}
	path := named(t)
	p := changed(t, path)
	before, _ := os.ReadFile(path)
	folder := filepath.Dir(path)
	if err := os.Chmod(folder, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(folder, 0o755) })
	if err := p.Save(path); err == nil {
		t.Fatal("saved into a write-protected folder")
	}
	refused(t, p, path, before)
	if err := os.Chmod(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	saved(t, p, path)
}

// A name that is too long fails only when the new file is moved into place,
// after the package has closed its own file. It has to open it again.
func TestSaveFailingAtTheLastStep(t *testing.T) {
	path := named(t)
	p := changed(t, path)
	before, _ := os.ReadFile(path)
	target := filepath.Join(filepath.Dir(path), strings.Repeat("x", 300)+".h5p")
	err := p.Save(target)
	if err == nil || !strings.Contains(err.Error(), "rename") {
		t.Fatal("expected a failed rename, got", err)
	}
	if p.Path() != path {
		t.Error("the package moved to", p.Path())
	}
	refused(t, p, path, before)
	saved(t, p, path)
}
