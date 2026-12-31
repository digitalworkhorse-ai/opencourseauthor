package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

// scriptedAI plans, writes and checks a true or false question.
type scriptedAI struct{ inputs *[]string }

func (scriptedAI) Check(context.Context) error { return nil }
func (c scriptedAI) Complete(_ context.Context, _, input string, schema map[string]any) (string, error) {
	*c.inputs = append(*c.inputs, input)
	switch {
	case schema["properties"].(map[string]any)["kind"] != nil:
		return `{"kind":"TrueFalse","title":"Fire","language":"de","points":["One question"]}`, nil
	case strings.HasPrefix(input, "Somebody else wrote"):
		return `{"note":"Fine","steps":[{"op":"set","path":"correct","value":"\"false\""}]}`, nil
	}
	return `{"note":"Done","steps":[{"op":"set","path":"question","value":"\"<p>Water on burning fat?</p>\""}]}`, nil
}

func TestFolder(t *testing.T) {
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	var inputs []string
	s.UseSettings(filepath.Join(t.TempDir(), "settings.json"))
	s.UseAI(memory{"claude": "x"}, nil)
	s.assistant.client = func(string, string) (ai.Client, error) { return scriptedAI{&inputs}, nil }
	folder := t.TempDir()
	s.AskMaterial = func(bool) ([]string, error) { return []string{folder}, nil }
	old := time.Now().Add(-time.Minute)
	for name, text := range map[string]string{"a.txt": "Never put water on burning fat.", "b.txt": " ", "c.txt": "Close the doors.", "x.png": "no"} {
		file := filepath.Join(folder, name)
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(file, old, old)
	}
	look := func(body string) (state struct {
		On                 bool
		Count, Waiting     int
		Problem            string
		Done               []struct{ Name, File, Problem string }
		Path, Kind, Format string
	}) {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		if err := json.Unmarshal(request(s, method, "/api/ai/folder", body).Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	if got := look(`{"pick":true,"on":true,"limit":1,"format":"scorm"}`); got.On || got.Waiting != 3 || got.Path == "" {
		t.Fatalf("it must not start with a folder that nobody has looked at: %+v", got)
	}
	s.workFolder(t.Context())
	if len(inputs) != 0 {
		t.Fatal("it works although it is off")
	}
	look(`{"on":true,"limit":1,"format":"scorm","task":"Easy words"}`)
	s.workFolder(t.Context())
	got := look("") // without an account nothing is lost
	if got.Problem != "notConnected" || got.Count != 0 || len(got.Done) != 0 {
		t.Fatalf("%+v", got)
	}
	s.settings.AI = "claude"
	s.workFolder(t.Context())
	if got = look(""); got.Count != 1 || got.Waiting > 2 || len(inputs) != 3 || !strings.Contains(inputs[1], "Easy words") || !strings.Contains(inputs[1], "- One question") || !strings.Contains(inputs[1], "burning fat") {
		t.Fatalf("%+v %d", got, len(inputs))
	}
	s.workFolder(t.Context())
	if len(inputs) != 3 {
		t.Error("the limit does not hold")
	}
	look(`{"on":true,"limit":9,"format":"h5p"}`)
	s.workFolder(t.Context())
	s.workFolder(t.Context())
	if got = look(""); got.Count != 2 || got.Waiting != 0 || len(got.Done) != 3 || got.Done[0].File != "Fire.zip" || got.Done[1].Problem != "noText" || got.Done[2].File != "Fire.h5p" {
		t.Fatalf("%+v", got)
	}
	// Another window that saves its settings does not bring documents back.
	other, _ := New(h5passets.Files, h5passets.ContentTypes)
	other.UseSettings(s.SettingsFile)
	if f := other.folder(); len(f.Done) != 3 || f.Count != 2 {
		t.Errorf("%+v", f)
	}
	if scorm, err := zip.OpenReader(filepath.Join(folder, folderOutput, "Fire.zip")); err != nil {
		t.Error(err)
	} else {
		scorm.Close()
	}
	pkg, err := h5p.Open(filepath.Join(folder, folderOutput, "Fire.h5p"))
	if err != nil {
		t.Fatal(err)
	}
	defer pkg.Close()
	if text := string(pkg.Content()); !strings.Contains(text, "burning fat") || !strings.Contains(text, `"correct":"false"`) || !strings.Contains(text, "Überprüfen") {
		t.Error(text)
	}
	look(`{"on":true,"limit":9,"again":"c.txt"}`)
	s.workFolder(t.Context())
	if got = look(""); got.Done[2].File != "Fire (2).h5p" {
		t.Errorf("%+v", got)
	}
}

func TestPlanAndCheck(t *testing.T) {
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	var inputs []string
	s.UseAI(memory{"claude": "x"}, nil)
	s.settings.AI = "claude"
	s.assistant.client = func(string, string) (ai.Client, error) { return scriptedAI{&inputs}, nil }
	var plan struct {
		Kind, Library string
		Points        []string
		Kinds         map[string]string
		Cost          float64
	}
	json.Unmarshal(request(s, "POST", "/api/ai/choose", `{"task":"fire"}`).Body.Bytes(), &plan)
	if plan.Kind != "TrueFalse" || plan.Kinds["TrueFalse"] != plan.Library || len(plan.Points) != 1 || plan.Cost < 0.05 || plan.Cost > 1 || plan.Kinds["InteractiveVideo"] != "" {
		t.Fatalf("%+v", plan)
	}
	request(s, "POST", "/api/new", `{"library":"`+plan.Library+`","title":"T","language":"de"}`)
	empty := string(s.pkg.Content())
	request(s, "POST", "/api/ai/change", `{"task":"fire","plan":["One question"]}`)
	w := request(s, "POST", "/api/ai/change", `{"task":"fire","check":true,"keep":true}`)
	if w.Code != 200 || !strings.Contains(string(s.pkg.Content()), `"correct":"false"`) || !strings.Contains(inputs[1], "- One question") {
		t.Fatal(w.Body, len(inputs))
	}
	// Before is still the empty exercise.
	if request(s, "POST", "/api/ai/show", `{"before":true}`); string(s.pkg.Content()) != empty {
		t.Error(string(s.pkg.Content()))
	}
	// Somebody can ask for a check without a task.
	if w := request(s, "POST", "/api/ai/change", `{"check":true}`); w.Code != 200 {
		t.Error(w.Body)
	}
}

func TestTools(t *testing.T) {
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(t.TempDir(), "new")
	ask := func(method, params string) string {
		t.Helper()
		var out bytes.Buffer
		in := `{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" + `{"jsonrpc":"2.0","id":7,"method":"` + method + `","params":` + params + "}\n"
		if err := s.ServeTools(t.Context(), strings.NewReader(in), &out, folder); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), `"id":7`) || strings.Count(out.String(), "\n") != 1 {
			t.Fatal(out.String())
		}
		return out.String()
	}
	for _, c := range []struct{ method, params, want string }{
		{"initialize", `{"protocolVersion":"2025-03-26"}`, `"protocolVersion":"2025-03-26"`},
		{"tools/list", `{}`, `"create_exercise"`},
		{"nonsense", `{}`, `-32601`},
		{"tools/call", `{"name":"list_exercise_types"}`, `TrueFalse`},
		{"tools/call", `{"name":"describe_exercise_type","arguments":{"type":"TrueFalse"}}`, `FORM`},
		{"tools/call", `{"name":"describe_exercise_type","arguments":{"type":"Evil"}}`, `"isError":true`},
		{"tools/call", `{"name":"create_exercise","arguments":{"type":"TrueFalse","title":"../Fire","language":"de","steps":[{"op":"set","path":"question","value":"\"<p>Hot?</p>\""}]}}`, `Fire.h5p`},
		{"tools/call", `{"name":"create_exercise","arguments":{"type":"TrueFalse","title":"Bad","language":"de","steps":[{"op":"set","path":"nothing","value":"1"}]}}`, `"isError":true`},
		{"tools/call", `{"name":"change_exercise","arguments":{"file":"Fire.h5p","steps":[{"op":"set","path":"question","value":"\"<p>Cold?</p>\""}]}}`, `Fire.h5p`},
		{"tools/call", `{"name":"read_exercise","arguments":{"file":"Fire.h5p"}}`, `Cold?`},
		{"tools/call", `{"name":"read_exercise","arguments":{"file":"../new/Fire.h5p"}}`, `"isError":true`},
		{"tools/call", `{"name":"list_exercises"}`, `Fire.h5p`},
	} {
		if got := ask(c.method, c.params); !strings.Contains(got, c.want) {
			t.Errorf("%s %s: %s", c.method, c.params, got)
		}
	}
	if entries, _ := os.ReadDir(filepath.Dir(folder)); len(entries) != 1 {
		t.Error("something was written outside of the folder")
	}
}

func TestBundle(t *testing.T) {
	var out bytes.Buffer
	if err := writeBundle(&out, `/Apps/Open "Course"/oca`); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range archive.File {
		r, _ := file.Open()
		raw, _ := io.ReadAll(r)
		if strings.HasSuffix(file.Name, ".json") && !json.Valid(raw) || strings.HasSuffix(file.Name, ".js") && !strings.Contains(string(raw), `"/Apps/Open \"Course\"/oca"`) {
			t.Error(file.Name, string(raw))
		}
	}
}

// folderWindow is a window with a folder that has one document in it.
func folderWindow(t *testing.T) (s *Server, file string) {
	t.Helper()
	settings := filepath.Join(t.TempDir(), "settings.json")
	s, err := New(h5passets.Files, h5passets.ContentTypes) // it makes real exercises
	if err != nil {
		t.Fatal(err)
	}
	s.UseSettings(settings)
	s.UseAI(memory{"claude": "x"}, nil)
	documents := t.TempDir()
	document := filepath.Join(documents, "a.txt")
	if err := os.WriteFile(document, []byte("Never put water on burning fat."), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	os.Chtimes(document, old, old)
	s.AskMaterial = func(bool) ([]string, error) { return []string{documents}, nil }
	do(t, s, "/api/ai/folder", `{"pick":true,"limit":9}`)
	return s, filepath.Join(filepath.Dir(settings), "folder.json")
}

// The old file is replaced, never written into: a hard link still shows it.
func TestFolderFileIsReplacedWhole(t *testing.T) {
	s, file := folderWindow(t)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	link := file + ".link"
	if err := os.Link(file, link); err != nil {
		t.Skip(err)
	}
	do(t, s, "/api/ai/folder", `{"limit":5}`)
	if raw, _ := os.ReadFile(link); !bytes.Equal(raw, before) {
		t.Error("written into the old file")
	}
}

func TestFolderFileLockedDamagedOrUnreadable(t *testing.T) {
	s, file := folderWindow(t)
	os.WriteFile(file, []byte("broken {"), 0o600)
	do(t, s, "/api/ai/folder", `{"limit":5}`)
	if raw, _ := os.ReadFile(file + ".damaged"); string(raw) != "broken {" {
		t.Error("the damaged file is gone")
	}
	// A window that only looks keeps it too.
	os.WriteFile(file, []byte("broken ["), 0o600)
	window(t, s.SettingsFile).folder()
	if found, _ := filepath.Glob(filepath.Join(filepath.Dir(file), "*.damaged")); len(found) != 2 {
		t.Error("the second damaged file is gone", found)
	}
	do(t, s, "/api/ai/folder", `{"limit":5}`)

	defer func(old time.Duration) { lockWait = old }(lockWait)
	lockWait = 50 * time.Millisecond
	unlock, err := lockFile(file + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	if w := request(s, "POST", "/api/ai/folder", `{"limit":6}`); w.Code == 200 {
		t.Error("saved while another window is saving")
	}
	unlock()

	os.Remove(file)
	os.Mkdir(file, 0o700) // cannot be read
	if w := request(s, "POST", "/api/ai/folder", `{"limit":7}`); w.Code == 200 {
		t.Error("saved over a file that cannot be read")
	}
	os.Remove(file)
	do(t, s, "/api/ai/folder", `{"limit":8}`)

	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		return // permissions do not keep this user from reading or renaming
	}
	before, _ := os.ReadFile(file)
	os.Chmod(file, 0o200) // can be written, but not read
	w := request(s, "POST", "/api/ai/folder", `{"limit":9}`)
	os.Chmod(file, 0o600)
	if raw, _ := os.ReadFile(file); w.Code == 200 || !bytes.Equal(raw, before) {
		t.Error("saved over a file that cannot be read")
	}

	os.WriteFile(file, []byte("broken {"), 0o600)
	os.Chmod(filepath.Dir(file), 0o500) // cannot be set aside
	defer os.Chmod(filepath.Dir(file), 0o700)
	w = request(s, "POST", "/api/ai/folder", `{"limit":9}`)
	if raw, _ := os.ReadFile(file); w.Code == 200 || string(raw) != "broken {" {
		t.Error("saved over a damaged file that could not be set aside")
	}
}

// If the note about a document cannot be saved, the old file stays and the
// document is not made again and again.
func TestFolderNoteCannotBeSaved(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("permissions do not keep this user from writing")
	}
	s, file := folderWindow(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var inputs []string
	s.settings.AI = "claude"
	s.assistant.client = func(string, string) (ai.Client, error) {
		if len(inputs) > 3 {
			cancel() // it has started over
		}
		return scriptedAI{&inputs}, nil
	}
	do(t, s, "/api/ai/folder", `{"on":true,"limit":9}`)
	before, _ := os.ReadFile(file)
	os.Chmod(filepath.Dir(file), 0o500) // no new file, as on a full disk
	defer os.Chmod(filepath.Dir(file), 0o700)

	s.workFolder(ctx)
	s.workFolder(ctx)
	if raw, _ := os.ReadFile(file); !bytes.Equal(raw, before) {
		t.Errorf("the old file changed: %s", raw)
	}
	if made, _ := filepath.Glob(filepath.Join(s.folder().Path, folderOutput, "*.h5p")); len(made) != 1 {
		t.Error("exercises", made)
	}
	if len(inputs) != 3 || s.folder().On {
		t.Error("it goes on without a note", len(inputs))
	}
	// Once it can save, the user can turn it on again.
	os.Chmod(filepath.Dir(file), 0o700)
	do(t, s, "/api/ai/folder", `{"on":true,"limit":9}`)
	if !s.folder().On {
		t.Error("it stays off")
	}
}
