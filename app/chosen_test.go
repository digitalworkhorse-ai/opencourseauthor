package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

// teaching writes files into a new folder, old enough for the folder machine.
func teaching(t *testing.T, files map[string]string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "Course")
	old := time.Now().Add(-time.Minute)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(path, old, old)
	}
	return root
}

// assisted is a program with a connected account and the scripted assistant.
func assisted(t *testing.T, root string) (s *Server, inputs *[]string) {
	t.Helper()
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	inputs = &[]string{}
	s.UseSettings(filepath.Join(t.TempDir(), "settings.json"))
	s.UseAI(memory{"claude": "x"}, nil)
	s.settings.AI = "claude"
	s.assistant.client = func(string, string) (ai.Client, error) { return scriptedAI{inputs}, nil }
	s.AskMaterial = func(bool) ([]string, error) { return []string{root}, nil }
	return s, inputs
}

type listing struct {
	ID, Name   string
	Documents  []struct{ ID, Name string }
	Unreadable []struct{ Name, Why string }
	Media      int
}

// pick chooses the folder and reads it, as the page does. No answer may have a
// path.
func pick(t *testing.T, s *Server, root string) (l listing) {
	t.Helper()
	for _, step := range []string{"/api/ai/chosen", "/api/ai/chosen/read"} {
		w := request(s, "POST", step, fmt.Sprintf(`{"folder":%q}`, l.ID))
		if w.Code != 200 {
			t.Fatal(step, w.Code, w.Body)
		}
		noPaths(t, w.Body.String(), root)
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

func noPaths(t *testing.T, answer, root string) {
	t.Helper()
	for _, path := range []string{root, filepath.Dir(root), filepath.ToSlash(root)} {
		if quoted, _ := json.Marshal(path); strings.Contains(answer, strings.Trim(string(quoted), `"`)) {
			t.Error("a path was sent: ", answer)
		}
	}
}

// ids selects the documents with these names.
func (l listing) ids(t *testing.T, names ...string) string {
	t.Helper()
	var list []string
	for _, name := range names {
		i := slices.IndexFunc(l.Documents, func(d struct{ ID, Name string }) bool { return d.Name == name })
		if i < 0 {
			t.Fatal("no document ", name, l.Documents)
		}
		list = append(list, l.Documents[i].ID)
	}
	raw, _ := json.Marshal(list)
	return fmt.Sprintf(`"folder":%q,"files":%s`, l.ID, raw)
}

func TestChosenFolderScan(t *testing.T) {
	root := teaching(t, map[string]string{
		"a.txt": "Never put water on burning fat.", "Unit 2/b.md": "Close the doors.", "scan.txt": "  ", "broken.docx": "no zip",
		"old.doc": "x", "notes.pages/Index/x.iwa": "x", "picture.png": "x", "film.mp4": "x",
		".hidden.txt": "secret", ".git/c.txt": "secret", "~$a.docx": "x", "desktop.ini": "x",
		folderOutput + "/Fire.h5p": "x",
	})
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(root, "a.txt"), filepath.Join(root, "link.txt")); err != nil {
			t.Fatal(err)
		}
	}
	s, inputs := assisted(t, root)
	l := pick(t, s, root)
	var documents, unreadable []string
	for _, d := range l.Documents {
		documents = append(documents, d.Name)
	}
	for _, u := range l.Unreadable {
		unreadable = append(unreadable, u.Name+" "+u.Why)
	}
	slices.Sort(documents)
	slices.Sort(unreadable)
	if l.Name != "Course" || !slices.Equal(documents, []string{"Unit 2 › b.md", "a.txt"}) || l.Media != 2 ||
		!slices.Equal(unreadable, []string{"broken.docx broken", "notes.pages type", "old.doc type", "scan.txt noText"}) {
		t.Errorf("%q %q %q %d", l.Name, documents, unreadable, l.Media)
	}
	if len(s.collections()) != 0 || len(*inputs) != 0 {
		t.Error("the folder was added to My material, or something was sent")
	}

	// A linked folder that somebody chose is read too.
	if runtime.GOOS != "windows" {
		link := filepath.Join(t.TempDir(), "Linked")
		os.Symlink(root, link)
		s.AskMaterial = func(bool) ([]string, error) { return []string{link}, nil }
		if got := pick(t, s, root); len(got.Documents) != 2 {
			t.Error(got)
		}
	}

	empty := teaching(t, nil)
	s.AskMaterial = func(bool) ([]string, error) { return []string{empty}, nil }
	if got := pick(t, s, empty); got.ID == "" || len(got.Documents)+len(got.Unreadable) != 0 {
		t.Error(got)
	}
	// Cancelling the dialog of the system chooses nothing.
	s.AskMaterial = func(bool) ([]string, error) { return nil, nil }
	if w := request(s, "POST", "/api/ai/chosen", `{}`); strings.TrimSpace(w.Body.String()) != `{"id":""}` {
		t.Error(w.Body)
	}
}

func TestChosenFolderOneExercise(t *testing.T) {
	long := func(word string) string { return strings.Repeat(word+" is a matter of fire safety.\n", 2000) }
	root := teaching(t, map[string]string{"a.txt": long("Alpha"), "b.txt": long("Bravo"), "c.txt": "Charlie closes the doors.", "d.txt": "Delta stays out."})
	s, inputs := assisted(t, root)
	// My material is not part of this.
	mine := teaching(t, map[string]string{"mine.txt": "Zulu is my own material.", "cat.png": "x"})
	if err := s.editMaterial(func([]collection) ([]collection, error) {
		return []collection{{ID: "m", Name: "Mine", Use: true, Paths: []string{mine}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	l := pick(t, s, root)
	selected := l.ids(t, "a.txt", "b.txt", "c.txt")

	w := request(s, "POST", "/api/ai/chosen/check", "{"+selected+"}")
	var check struct{ Partly, Left []string }
	json.Unmarshal(w.Body.Bytes(), &check)
	if !slices.Equal(check.Partly, []string{"a.txt", "b.txt"}) || len(check.Left) != 0 {
		t.Error(w.Body)
	}
	noPaths(t, w.Body.String(), root)
	if len(*inputs) != 0 {
		t.Fatal("something was sent before the user asked")
	}

	w = request(s, "POST", "/api/ai/choose", `{"task":"",`+selected+`}`)
	var plan struct{ Library string }
	json.Unmarshal(w.Body.Bytes(), &plan)
	if w.Code != 200 || plan.Library == "" {
		t.Fatal(w.Code, w.Body)
	}
	noPaths(t, w.Body.String(), root)
	do(t, s, "/api/new", `{"library":"`+plan.Library+`","title":"T","language":"de"}`)
	for _, body := range []string{`{"task":"","plan":["One"],` + selected + `}`, `{"check":true,"keep":true,` + selected + `}`} {
		w := request(s, "POST", "/api/ai/change", body)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		noPaths(t, w.Body.String(), root)
	}
	if len(*inputs) != 3 {
		t.Fatal(len(*inputs))
	}
	for i, input := range *inputs {
		for _, want := range []string{"Alpha is", "Bravo is", "Charlie closes", "Use content from every one of these documents:\n- a.txt\n- b.txt\n- c.txt", "language of the documents"} {
			if !strings.Contains(input, want) {
				t.Errorf("request %d lacks %q", i, want)
			}
		}
		for _, not := range []string{"Delta", "Zulu", "cat.png", root} {
			if strings.Contains(input, not) {
				t.Errorf("request %d has %q", i, not)
			}
		}
		if len(input) > maxMaterial+20000 {
			t.Error("too long:", len(input))
		}
	}

	// A description is added to the task. Later changes use My material again.
	do(t, s, "/api/ai/choose", `{"task":"Only easy words",`+selected+`}`)
	if !strings.Contains((*inputs)[3], "Only easy words") {
		t.Error("the description is missing")
	}
	do(t, s, "/api/ai/change", `{"task":"shorter"}`)
	if last := (*inputs)[4]; !strings.Contains(last, "Zulu") || strings.Contains(last, "Alpha is a matter") {
		t.Error("not My material")
	}

	// Ids that the program did not give out and documents that are gone.
	os.Remove(filepath.Join(root, "c.txt"))
	for _, body := range []string{`{"task":"x",` + selected + `}`, `{"task":"x","folder":"nonsense","files":["0"]}`,
		fmt.Sprintf(`{"task":"x","folder":%q,"files":[%q]}`, l.ID, filepath.Join(root, "a.txt"))} {
		w := request(s, "POST", "/api/ai/choose", body)
		if w.Code != 409 || !strings.Contains(w.Body.String(), `"chosenGone"`) {
			t.Error(body, w.Code, w.Body)
		}
		noPaths(t, w.Body.String(), root)
	}
	if len(*inputs) != 5 {
		t.Error("something was sent", len(*inputs))
	}
}

func TestChosenFolderOneForEach(t *testing.T) {
	root := teaching(t, map[string]string{"a.txt": "Alpha.", "b.txt": "Bravo.", "c.txt": "Charlie.", "sub/d.txt": "Delta."})
	s, inputs := assisted(t, root)
	// Another folder was set up before.
	other := teaching(t, map[string]string{"z.txt": "Zulu."})
	s.AskMaterial = func(bool) ([]string, error) { return []string{other}, nil }
	do(t, s, "/api/ai/folder", `{"pick":true,"limit":2,"format":"scorm","kind":"Essay"}`)
	s.AskMaterial = func(bool) ([]string, error) { return []string{root}, nil }
	l := pick(t, s, root)
	selected := l.ids(t, "a.txt", "b.txt", "sub › d.txt")

	var check struct {
		Each, Below, Limit, Count int
		Cost                      float64
		Replaces, Output, Folder  string
	}
	w := request(s, "POST", "/api/ai/chosen/check", "{"+selected+"}")
	json.Unmarshal(w.Body.Bytes(), &check)
	noPaths(t, w.Body.String(), root)
	if check.Each != 2 || check.Below != 1 || check.Limit != 2 || check.Cost != 2*documentCost("claude") || check.Cost == 0 ||
		check.Replaces != filepath.Base(filepath.Dir(other))+" › Course" || check.Output != folderOutput {
		t.Errorf("%+v %s", check, w.Body)
	}

	w = request(s, "POST", "/api/ai/chosen/start", `{"task":"Easy",`+selected+`}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	noPaths(t, w.Body.String(), root)
	if f := s.folder(); f.Path != root || !f.On || !slices.Equal(f.Only, []string{"a.txt", "b.txt"}) || f.Task != "Easy" || f.Kind != "" || f.Format != "h5p" || f.Limit != 2 {
		t.Fatalf("%+v", f)
	}
	s.workFolder(t.Context())
	if f := s.folder(); f.On || len(f.Done) != 2 || f.Count != 2 || len(*inputs) != 6 {
		t.Fatalf("not switched off after the last one: %+v %d", f, len(*inputs))
	}
	for _, input := range *inputs {
		if strings.Contains(input, "Charlie") || strings.Contains(input, "Delta") {
			t.Error("a document that was not selected was sent")
		}
	}
	// What comes later is not picked up, also not by a change of a setting.
	os.WriteFile(filepath.Join(root, "new.txt"), []byte("November."), 0o644)
	old := time.Now().Add(-time.Minute)
	os.Chtimes(filepath.Join(root, "new.txt"), old, old)
	os.Chtimes(filepath.Join(root, "a.txt"), old.Add(time.Second), old.Add(time.Second))
	do(t, s, "/api/ai/folder", `{"on":true,"limit":9}`)
	s.workFolder(t.Context())
	if len(*inputs) != 6 || s.folder().On {
		t.Fatal("it goes on", len(*inputs))
	}
	var state struct{ Only, Waiting int }
	json.Unmarshal(request(s, "GET", "/api/ai/folder", "").Body.Bytes(), &state)
	if state.Only != 2 || state.Waiting != 0 {
		t.Errorf("%+v", state)
	}
	// One of them again.
	do(t, s, "/api/ai/folder", `{"limit":9,"again":"a.txt"}`)
	do(t, s, "/api/ai/folder", `{"limit":9,"on":true,"start":true}`)
	s.workFolder(t.Context())
	if f := s.folder(); len(*inputs) != 9 || f.On || len(f.Done) != 2 {
		t.Fatalf("%d %+v", len(*inputs), f)
	}
	// Turned on by hand it watches the whole folder, as before.
	do(t, s, "/api/ai/folder", `{"limit":9,"on":true,"start":true}`)
	s.workFolder(t.Context())
	if f := s.folder(); !f.On || f.Only != nil || f.Done["c.txt"].File == "" || f.Done["new.txt"].File == "" {
		t.Errorf("%+v", f)
	}
}

// Stopped or at the limit, the job stays a job for the chosen documents.
func TestChosenFolderJobWaits(t *testing.T) {
	root := teaching(t, map[string]string{"a.txt": "Alpha.", "b.txt": "Bravo.", "c.txt": "Charlie."})
	s, inputs := assisted(t, root)
	l := pick(t, s, root)
	do(t, s, "/api/ai/chosen/start", "{"+l.ids(t, "a.txt", "b.txt")+"}")
	do(t, s, "/api/ai/folder", `{"limit":1,"on":true}`)
	s.workFolder(t.Context())
	s.workFolder(t.Context())
	if f := s.folder(); !f.On || len(f.Done) != 1 || len(*inputs) != 3 {
		t.Fatalf("%+v", f)
	}
	do(t, s, "/api/ai/folder", `{"limit":9,"on":false}`)
	do(t, s, "/api/ai/folder", `{"limit":9,"on":true,"start":true}`)
	s.workFolder(t.Context())
	if f := s.folder(); f.On || len(f.Done) != 2 || len(*inputs) != 6 {
		t.Errorf("%+v %d", f, len(*inputs))
	}
	// Picking another folder there ends the job.
	other := teaching(t, map[string]string{"z.txt": "Zulu."})
	s.AskMaterial = func(bool) ([]string, error) { return []string{other}, nil }
	do(t, s, "/api/ai/folder", `{"pick":true,"limit":9}`)
	if f := s.folder(); f.Only != nil || f.Path != other {
		t.Errorf("%+v", f)
	}
	// Without an account nothing is set up.
	s.AskMaterial = func(bool) ([]string, error) { return []string{root}, nil }
	l = pick(t, s, root)
	s.settings.AI = ""
	s.saveSettings(func(all *settings) error { all.AI = ""; return nil })
	if w := request(s, "POST", "/api/ai/chosen/start", "{"+l.ids(t, "a.txt")+"}"); w.Code == 200 || s.folder().Path != other {
		t.Error(w.Code, s.folder().Path)
	}
}
