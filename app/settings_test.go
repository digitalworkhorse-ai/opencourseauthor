package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

// kept is what a program that starts now finds.
func kept(t *testing.T, file string) settings {
	t.Helper()
	all, err := readSettings(file)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestSettingsNotReplacedWithoutSync(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	s := window(t, file)
	do(t, s, "/api/language", `{"language":"de"}`)
	before, _ := os.ReadFile(file)

	old := h5p.Sync
	h5p.Sync = func(*os.File) error { return errors.New("the disk fails") }
	defer func() { h5p.Sync = old }()

	if w := request(s, "POST", "/api/language", `{"language":"fr"}`); w.Code == 200 {
		t.Error("saved without sync")
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) || s.settings.Language != "de" {
		t.Error("the settings were replaced")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(file), ".opencourseauthor-*")); len(left) > 0 {
		t.Error("temporary files left behind", left)
	}
}

func TestTwoWindowsKeepEachOthersSettings(t *testing.T) {
	folder := t.TempDir()
	file := filepath.Join(folder, "settings.json")
	one, two := window(t, file), window(t, file)
	one.Recent, two.Recent = true, true
	one.settings.Folder.Path, two.settings.Folder.Path = "one", "two"

	do(t, one, "/api/language", `{"language":"de"}`)
	do(t, two, "/api/toured", `{}`)
	if err := one.setAIProvider("claude"); err != nil {
		t.Fatal(err)
	}
	if err := two.SetProtocol(true); err != nil {
		t.Fatal(err)
	}
	defer two.SetProtocol(false)
	a, b := filepath.Join(folder, "a.h5p"), filepath.Join(folder, "b.h5p")
	one.remember(a)
	two.remember(b)
	do(t, one, "/api/material", `{"do":"new","name":"A"}`)
	do(t, two, "/api/material", `{"do":"new","name":"B"}`)

	all := kept(t, file)
	if all.Language != "de" || !all.Toured || all.AI != "claude" || !all.Protocol {
		t.Errorf("%+v", all)
	}
	if !slices.Equal(all.Recent, []string{b, a}) {
		t.Error("recent:", all.Recent)
	}
	if len(all.Material) != 2 || all.Material[0].Name != "A" || all.Material[1].Name != "B" {
		t.Error("material:", all.Material)
	}
	if one.settings.Folder.Path != "one" || two.settings.Folder.Path != "two" {
		t.Error("the folder is lost")
	}

	// What one window switches off stays off.
	if err := one.setAIProvider(""); err != nil {
		t.Fatal(err)
	}
	do(t, two, "/api/language", `{"language":""}`)
	if all := kept(t, file); all.AI != "" || all.Language != "" {
		t.Errorf("%+v", all)
	}
}

// The page names a source by its place, which another window may have moved.
func TestLeaveSourceThatAnotherWindowMoved(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(file, []byte(`{"material":[{"id":"x","name":"X","paths":["a","b","c"]}]}`), 0o600)
	one, two := window(t, file), window(t, file)
	request(one, "GET", "/api/material", "")
	request(two, "GET", "/api/material", "")

	do(t, two, "/api/material", `{"do":"leave","id":"x","source":0}`)
	do(t, one, "/api/toured", `{}`) // one learns of it, but its page does not
	do(t, one, "/api/material", `{"do":"leave","id":"x","source":1}`)
	if got := kept(t, file).Material[0].Paths; !slices.Equal(got, []string{"c"}) {
		t.Error(got)
	}
}

func TestSavingSettingsAtTheSameTime(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	done := make(chan bool)
	for n, s := range []*Server{window(t, file), window(t, file)} {
		go func() {
			defer func() { done <- true }()
			for i := range 30 {
				body := `{"do":"new","name":"` + strings.Repeat("x", n+1) + strings.Repeat("i", i+1) + `"}`
				if w := request(s, "POST", "/api/material", body); w.Code != 200 {
					t.Error(w.Body)
				}
			}
		}()
	}
	<-done
	<-done
	if got := len(kept(t, file).Material); got != 60 {
		t.Errorf("%d collections, want 60", got)
	}
}

func TestSettingsLockedDamagedOrUnreadable(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(file, []byte("broken {"), 0o600)
	s := window(t, file)
	do(t, s, "/api/language", `{"language":"de"}`)
	if raw, _ := os.ReadFile(file + ".damaged"); string(raw) != "broken {" || kept(t, file).Language != "de" {
		t.Error("damaged settings block saving or are gone")
	}

	defer func(old time.Duration) { lockWait = old }(lockWait)
	lockWait = 50 * time.Millisecond
	unlock, err := lockFile(file + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	if w := request(s, "POST", "/api/language", `{"language":"fr"}`); w.Code == 200 {
		t.Error("saved while another window is saving")
	}
	unlock()

	os.Remove(file)
	do(t, s, "/api/toured", `{}`) // a missing file is normal
	if all := kept(t, file); all.Language != "de" || !all.Toured {
		t.Errorf("%+v", all)
	}

	os.Remove(file)
	os.Mkdir(file, 0o700) // cannot be read
	if w := request(s, "POST", "/api/language", `{"language":"fr"}`); w.Code == 200 {
		t.Error("saved over a file that cannot be read")
	}
}
