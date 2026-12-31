package h5p

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

var errDisk = errors.New("the disk fails")

// failingSync lets every write to the disk fail until the test ends.
func failingSync(t *testing.T) {
	t.Helper()
	old := Sync
	Sync = func(*os.File) error { return errDisk }
	t.Cleanup(func() { Sync = old })
}

func TestNothingReplacedWithoutSync(t *testing.T) {
	path := named(t)
	p := changed(t, path)
	before, _ := os.ReadFile(path)
	failingSync(t)

	if err := p.Save(path); !errors.Is(err, errDisk) {
		t.Error("save:", err)
	}
	refused(t, p, path, before)

	draft := filepath.Join(t.TempDir(), "draft.h5p")
	os.WriteFile(draft, []byte("the older draft"), 0o600)
	if err := p.Copy(draft); !errors.Is(err, errDisk) {
		t.Error("copy:", err)
	}
	if raw, _ := os.ReadFile(draft); string(raw) != "the older draft" {
		t.Error("the draft was replaced")
	}
	noTempFiles(t, filepath.Dir(draft))
}

// blocked lets opening path fail for the next times, as long as a virus scanner
// holds it. It is -1 for until release.
func blocked(t *testing.T, path string, times int) (release func()) {
	t.Helper()
	var mu sync.Mutex
	old := openFile
	openFile = func(name string) (*os.File, error) {
		mu.Lock()
		defer mu.Unlock()
		if name == path && times != 0 {
			if times > 0 {
				times--
			}
			return nil, &os.PathError{Op: "open", Path: name, Err: errors.New("used by another process")}
		}
		return old(name)
	}
	t.Cleanup(func() { openFile = old })
	return func() {
		mu.Lock()
		defer mu.Unlock()
		times = 0
	}
}

func video(p *Package) error {
	data, err := ReadFile(p.File("content/videos/clip.mp4"))
	if err == nil && string(data) != strings.Repeat("video", 50000) {
		err = errors.New("the video differs")
	}
	return err
}

// The file is written, but cannot be opened again right after.
func TestSaveWhenTheNewFileCannotBeOpened(t *testing.T) {
	for name, times := range map[string]int{"once": 1, "for a while": -1} {
		t.Run(name, func(t *testing.T) {
			path := named(t)
			p := changed(t, path)
			target := filepath.Join(filepath.Dir(path), "neu.h5p")
			release := blocked(t, target, times)

			if err := p.Save(target); err != nil {
				t.Fatal("the file was written:", err)
			}
			hasChange(t, target)
			if p.Path() != target || p.Dirty() {
				t.Error("not counted as saved:", p.Path(), p.Dirty())
			}
			if libs, err := p.Libraries(); err != nil || len(libs) == 0 {
				t.Error("libraries:", libs, err)
			}
			other := filepath.Join(t.TempDir(), "copy.h5p")
			if err := p.SetText("noch eins", "questions", 1, "params", "question"); err != nil {
				t.Fatal(err)
			}
			if times < 0 {
				// Nothing can be read, and nothing is damaged or forgotten.
				if video(p) == nil || p.Save(target) == nil || p.Copy(other) == nil {
					t.Fatal("expected errors while the file is held")
				}
				if !p.Dirty() {
					t.Error("the change counts as saved")
				}
				noTempFiles(t, filepath.Dir(target))
				release()
			}
			if err := video(p); err != nil {
				t.Error("preview:", err)
			}
			for file := range p.UsedFiles() {
				if file == "" {
					t.Error("no name")
				}
			}
			if err := p.Copy(other); err != nil {
				t.Fatal("copy:", err)
			}
			hasChange(t, other)
			saved(t, p, target)
			if !strings.Contains(contents(t, target)[contentName], "noch eins") {
				t.Error("the later change is missing")
			}
		})
	}
}

// The new file cannot be moved into place, and then the old one cannot be
// opened again.
func TestSaveWhenTheOldFileCannotBeOpened(t *testing.T) {
	for name, times := range map[string]int{"once": 1, "for a while": -1} {
		t.Run(name, func(t *testing.T) {
			path := named(t)
			p := changed(t, path)
			before, _ := os.ReadFile(path)
			release := blocked(t, path, times)
			target := filepath.Join(filepath.Dir(path), strings.Repeat("x", 300)+".h5p")

			if err := p.Save(target); err == nil || !strings.Contains(err.Error(), "rename") {
				t.Fatal("expected a failed rename, got", err)
			}
			if times < 0 {
				if p.Save(path) == nil {
					t.Fatal("saved without being able to read")
				}
				if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
					t.Error("the file was touched")
				}
				release()
			}
			refused(t, p, path, before)
			saved(t, p, path)
		})
	}
}
