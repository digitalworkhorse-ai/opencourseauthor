package app

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

func TestNothingReplacedWithoutSync(t *testing.T) {
	s, _ := opened(t)
	folder := t.TempDir()
	s.UseSettings(filepath.Join(folder, "settings.json"))
	if w := request(s, "POST", "/api/design", `{"action":"add","design":{"name":"Old"}}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	exported := filepath.Join(folder, "old.html")
	shared := filepath.Join(folder, "old"+DesignEnding)
	draft := filepath.Join(folder, "drafts", "abc", "Quiz.h5p")
	os.MkdirAll(filepath.Dir(draft), 0o700)
	for _, file := range []string{exported, shared, draft} {
		os.WriteFile(file, []byte("older"), 0o600)
	}
	before, _ := os.ReadFile(filepath.Join(folder, "design.json"))

	old := h5p.Sync
	h5p.Sync = func(*os.File) error { return errors.New("the disk fails") }
	defer func() { h5p.Sync = old }()

	if w := request(s, "POST", "/api/design", `{"action":"add","design":{"name":"New"}}`); w.Code == 200 {
		t.Error("designs saved without sync")
	}
	if after, _ := os.ReadFile(filepath.Join(folder, "design.json")); string(after) != string(before) || len(s.designs.List) != 1 {
		t.Error("the designs were replaced")
	}
	if err := s.saveExport(exported, func(w io.Writer) error { _, err := io.WriteString(w, "new"); return err }); err == nil {
		t.Error("exported without sync")
	}
	s.AskDesign = func(string) (string, error) { return shared, nil }
	if w := request(s, "POST", "/api/design/export", `{}`); w.Code == 200 {
		t.Error("design shared without sync")
	}
	if err := s.pkg.Copy(draft); err == nil {
		t.Error("draft kept without sync")
	}
	for _, file := range []string{exported, shared, draft} {
		if raw, _ := os.ReadFile(file); string(raw) != "older" {
			t.Error("replaced:", file)
		}
		if left, _ := filepath.Glob(filepath.Join(filepath.Dir(file), ".opencourseauthor-*")); len(left) > 0 {
			t.Error("temporary files left behind", left)
		}
	}
}

// window is one running program. All share the settings.
func window(t *testing.T, settings string) *Server {
	t.Helper()
	s, _ := opened(t)
	s.UseSettings(settings)
	return s
}

func do(t *testing.T, s *Server, target, body string) {
	t.Helper()
	if w := request(s, "POST", target, body); w.Code != 200 {
		t.Fatal(target, body, w.Code, w.Body)
	}
}

// stored is what a program that starts now finds.
func stored(t *testing.T, settings string) map[string]design {
	t.Helper()
	all, err := readDesigns(filepath.Join(filepath.Dir(settings), "design.json"))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]design{}
	for _, d := range all.List {
		byName[d.Name] = d
	}
	return byName
}

func TestTwoWindowsKeepEachOthersDesigns(t *testing.T) {
	folder := t.TempDir()
	settings := filepath.Join(folder, "settings.json")
	one, two := window(t, settings), window(t, settings)
	asset := func(s *Server, kind, name string) {
		t.Helper()
		file := filepath.Join(folder, name)
		os.WriteFile(file, []byte(name), 0o600)
		s.AskAsset = func(string) (string, error) { return file, nil }
		do(t, s, "/api/design/pick", `{"kind":"`+kind+`"}`)
	}
	change := func(s *Server, fields string, more string) {
		t.Helper()
		// Like the page, which sends the design as it knows it.
		d := *s.designs.used()
		do(t, s, "/api/design", `{"action":"change","id":"`+d.ID+`","design":{"name":"`+d.Name+`","color":"`+d.Color+`","footer":"`+d.Footer+`",`+
			`"font":"`+d.Font+`"`+fields+`}`+more+`}`)
	}

	do(t, one, "/api/design", `{"action":"add","design":{"name":"A"}}`)
	do(t, two, "/api/design", `{"action":"add","design":{"name":"B"}}`)
	if len(stored(t, settings)) != 2 || two.designs.used().Name != "B" {
		t.Fatal("added:", stored(t, settings))
	}
	asset(one, "logo", "a.png")
	asset(one, "font", "a.woff2")
	if one.designs.used().Name != "A" || stored(t, settings)["B"].ID == "" {
		t.Fatal("the other window chose for this one, or B is gone")
	}

	// Both change the same design. Each keeps what the other changed.
	do(t, two, "/api/design", `{"action":"use","id":"`+one.designs.Current+`"}`)
	change(one, `,"color":"#112233"`, "")
	change(two, `,"footer":"Two"`, "")
	a := stored(t, settings)["A"]
	if a.Color != "#112233" || a.Footer != "Two" || a.Logo == nil || a.FontFile == nil || a.Font != "own" {
		t.Fatalf("%+v", a)
	}

	// A logo that was not seen is not removed.
	asset(one, "logo", "newer.png")
	change(two, "", `,"removeLogo":true`)
	if logo := stored(t, settings)["A"].Logo; logo == nil || logo.Name != "newer.png" {
		t.Error("the new logo is gone", logo)
	}
	change(two, "", `,"removeLogo":true`)
	if stored(t, settings)["A"].Logo != nil {
		t.Error("the logo that was seen stays")
	}

	// Import from a stale window.
	shared := filepath.Join(folder, "c"+DesignEnding)
	os.WriteFile(shared, []byte(`{"format":"`+designFormat+`","version":1,"design":{"name":"B"}}`), 0o600)
	one.AskDesign = func(string) (string, error) { return shared, nil }
	do(t, two, "/api/design", `{"action":"add","design":{"name":"D"}}`)
	do(t, one, "/api/design/import", `{}`)
	if all := stored(t, settings); all["B"].ID == "" || all["B 2"].ID == "" || all["D"].ID == "" {
		t.Error("import:", all)
	}

	// One window removes what the other has in use.
	do(t, two, "/api/design", `{"action":"use","id":"`+stored(t, settings)["B"].ID+`"}`)
	do(t, one, "/api/design", `{"action":"use","id":"`+two.designs.Current+`"}`)
	do(t, one, "/api/design", `{"action":"remove","id":"`+one.designs.Current+`"}`)
	do(t, two, "/api/design", `{"action":"use","id":""}`)
	if stored(t, settings)["B"].ID != "" {
		t.Error("choosing brought a removed design back")
	}
	do(t, one, "/api/design", `{"action":"use","id":"`+stored(t, settings)["D"].ID+`"}`)
	do(t, two, "/api/design", `{"action":"use","id":""}`) // two sees D now
	do(t, two, "/api/design", `{"action":"use","id":"`+stored(t, settings)["D"].ID+`"}`)
	do(t, one, "/api/design", `{"action":"remove","id":"`+one.designs.Current+`"}`)
	change(two, `,"footer":"still here"`, "")
	if stored(t, settings)["D"].Footer != "still here" || two.designs.used().Name != "D" {
		t.Error("the change to a removed design is lost")
	}

	// Removing the last one leaves none, not an empty design.
	for _, d := range stored(t, settings) {
		do(t, two, "/api/design", `{"action":"use","id":""}`)
		do(t, two, "/api/design", `{"action":"remove","id":"`+d.ID+`"}`)
	}
	do(t, one, "/api/design", `{"action":"use","id":""}`)
	do(t, two, "/api/design", `{"action":"use","id":""}`)
	if all := stored(t, settings); len(all) != 0 {
		t.Error(all)
	}
}

func TestSavingDesignsAtTheSameTime(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	windows := []*Server{window(t, settings), window(t, settings)}
	var wg sync.WaitGroup
	for n, s := range windows {
		wg.Go(func() {
			for i := range 30 {
				body := `{"action":"add","design":{"name":"` + strings.Repeat("x", n+1) + " " + strings.Repeat("i", i+1) + `"}}`
				if w := request(s, "POST", "/api/design", body); w.Code != 200 {
					t.Error(w.Body)
				}
			}
		})
	}
	wg.Wait()
	if got := len(stored(t, settings)); got != 60 {
		t.Errorf("%d designs, want 60", got)
	}
}

func TestLockedAndLeftOverDesignLock(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	lock := filepath.Join(filepath.Dir(settings), "design.json.lock")
	os.WriteFile(lock, nil, 0o600) // of a program that crashed
	s := window(t, settings)
	do(t, s, "/api/design", `{"action":"add","design":{"name":"A"}}`)

	defer func(old time.Duration) { lockWait = old }(lockWait)
	lockWait = 50 * time.Millisecond
	unlock, err := lockFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	if w := request(s, "POST", "/api/design", `{"action":"add","design":{"name":"B"}}`); w.Code == 200 {
		t.Error("saved while another window is saving")
	}
	unlock()
	do(t, s, "/api/design", `{"action":"add","design":{"name":"C"}}`)
}

// What another program damaged or locked since the start is not overwritten.
func TestDesignsBrokenWhileRunning(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	file := filepath.Join(filepath.Dir(settings), "design.json")
	s := window(t, settings)
	do(t, s, "/api/design", `{"action":"add","design":{"name":"A"}}`)

	os.WriteFile(file, []byte("broken {"), 0o600)
	do(t, s, "/api/design", `{"action":"add","design":{"name":"B"}}`)
	if raw, _ := os.ReadFile(file + ".damaged"); string(raw) != "broken {" || len(stored(t, settings)) != 2 {
		t.Error("the damaged file is gone, or a design")
	}

	os.Remove(file)
	os.Mkdir(file, 0o700) // cannot be read
	if w := request(s, "POST", "/api/design", `{"action":"add","design":{"name":"C"}}`); w.Code == 200 {
		t.Error("saved over a file that cannot be read")
	}
	os.Remove(file)
	do(t, s, "/api/design", `{"action":"add","design":{"name":"D"}}`)
}
