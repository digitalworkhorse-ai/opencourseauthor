package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

const quiz = `{"question":"<p>Old</p>","answers":[{"text":"<div>A</div>","correct":true}],"other":  1.50}`

func writePackage(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "quiz.h5p")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	z := zip.NewWriter(out)
	for _, f := range [][2]string{
		{"h5p.json", `{"title":"Quiz","mainLibrary":"H5P.Quiz","preloadedDependencies":[{"machineName":"H5P.Quiz","majorVersion":"1","minorVersion":"2"}]}`},
		{"content/content.json", quiz},
		{"content/images/a.png", "picture"},
		{"H5P.Quiz-1.2.7/library.json", `{"machineName":"H5P.Quiz","title":"Quiz","majorVersion":1,"minorVersion":2,"preloadedJs":[{"path":"quiz.js"}],"editorDependencies":[{"machineName":"H5PEditor.List","majorVersion":1,"minorVersion":0}]}`},
		{"H5P.Quiz-1.2.7/semantics.json", `[{"name":"question","type":"text"}]`},
		{"H5P.Quiz-1.2.7/language/de.json", `{"semantics":[{"label":"Frage"}]}`},
		{"H5P.Quiz-1.2.7/quiz.js", `let quiz;`},
		{"H5PEditor.List-1.0/library.json", `{"machineName":"H5PEditor.List","majorVersion":1,"minorVersion":0,"preloadedJs":[{"path":"list.js"}]}`},
	} {
		w, err := z.Create(f[0])
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, f[1])
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func request(s http.Handler, method, target, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if strings.HasPrefix(target, "/ajax") {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func opened(t *testing.T) (*Server, string) {
	t.Helper()
	path := writePackage(t)
	s := New(fstest.MapFS{"core/js/h5p.js": {Data: []byte("core")}})
	if err := s.Open(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.pkg.Close() })
	return s, path
}

func entry(t *testing.T, path, name string) string {
	t.Helper()
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	raw, err := z.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(raw)
	return string(data)
}

func TestSwitchingEditorsKeepsEverything(t *testing.T) {
	s, path := opened(t)
	if w := request(s, "POST", "/api/edits", `[{"path":["answers",0,"text"],"value":"<div>B</div>"}]`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := request(s, "GET", "/edit?lang=de", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `H5P.Quiz 1.2`) {
		t.Fatalf("%d", w.Code)
	}
	if !s.Unsaved() {
		t.Error("an open H5P editor may hold changes")
	}
	// The H5P editor returns the same data in another form.
	var content map[string]any
	json.Unmarshal(s.pkg.Content(), &content)
	content["question"] = "<p>New</p>"
	params, _ := json.Marshal(content)
	if w := request(s, "POST", "/api/content", `{"library":"H5P.Quiz 1.2","done":true,"params":{"params":`+string(params)+`,"metadata":{"title":"Neu"}}}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := request(s, "POST", "/api/edits", `[{"path":["answers",0,"correct"],"value":false}]`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := request(s, "POST", "/api/save", `{}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if s.Unsaved() {
		t.Error("still unsaved")
	}
	want := `{"answers":[{"correct":false,"text":"<div>B</div>"}],"other":1.5,"question":"<p>New</p>"}`
	var a, b any
	json.Unmarshal([]byte(entry(t, path, "content/content.json")), &a)
	json.Unmarshal([]byte(want), &b)
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	if !bytes.Equal(x, y) {
		t.Errorf("got %s", x)
	}
	if entry(t, path, "content/images/a.png") != "picture" || !strings.Contains(entry(t, path, "h5p.json"), `"title":"Neu"`) {
		t.Error("image or title is wrong")
	}
}

func TestRejectedChangesKeepTheContent(t *testing.T) {
	s, _ := opened(t)
	for target, body := range map[string]string{
		"/api/edits":   `[{"path":["answers",7,"text"],"value":""}]`,
		"/api/content": `{"library":"H5P.Other 1.0","params":{"params":{}}}`,
	} {
		if w := request(s, "POST", target, body); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", target, w.Code)
		}
	}
	if string(s.pkg.Content()) != quiz {
		t.Error("content changed")
	}
}

func TestAnswersForTheH5PEditor(t *testing.T) {
	s, _ := opened(t)
	var list []map[string]any
	w := request(s, "POST", "/ajax/libraries", "libraries%5B%5D=H5P.Quiz+1.2&libraries%5B%5D=H5P.Missing+1.0")
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 1 || list[0]["uberName"] != "H5P.Quiz 1.2" {
		t.Errorf("%v %v", err, list)
	}
	var lib struct {
		Language   *string
		JavaScript []string
		Default    *string `json:"defaultLanguage"`
	}
	w = request(s, "GET", "/ajax/libraries?machineName=H5P.Quiz&majorVersion=1&minorVersion=2&language=de", "")
	if err := json.Unmarshal(w.Body.Bytes(), &lib); err != nil || lib.Language == nil || lib.Default != nil ||
		len(lib.JavaScript) != 1 || lib.JavaScript[0] != "/h5p/libraries/H5PEditor.List-1.0/list.js" {
		t.Errorf("%v %+v", err, lib)
	}
	if w := request(s, "POST", "/ajax/files", ""); w.Code != http.StatusNotImplemented {
		t.Errorf("upload: %d", w.Code)
	}
}

func TestFiles(t *testing.T) {
	s, _ := opened(t)
	for target, want := range map[string]string{
		"/h5p/content/1/images/a.png":           "picture",
		"/h5p/libraries/H5P.Quiz-1.2.7/quiz.js": "let quiz;",
		"/h5p/core/js/h5p.js":                   "core",
	} {
		if w := request(s, "GET", target, ""); w.Code != 200 || w.Body.String() != want {
			t.Errorf("%s: %d %q", target, w.Code, w.Body)
		}
	}
	r := httptest.NewRequest("GET", "/h5p/content/1/images/a.png", nil)
	r.Header.Set("Range", "bytes=0-2")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusPartialContent || w.Body.String() != "pic" {
		t.Errorf("range: %d %q", w.Code, w.Body)
	}
	if w := request(s, "GET", "/h5p/content/1/none.png", ""); w.Code != http.StatusNotFound {
		t.Errorf("missing file: %d", w.Code)
	}
}

func TestContentCannotBreakOutOfThePage(t *testing.T) {
	s, _ := opened(t)
	request(s, "POST", "/api/edits", `[{"path":["question"],"value":"</script><script>alert(1)</script>"}]`)
	for _, page := range []string{"/play", "/edit"} {
		if strings.Contains(request(s, "GET", page, "").Body.String(), "<script>alert(1)") {
			t.Errorf("%s runs content as a script", page)
		}
	}
}

func TestLocalOnly(t *testing.T) {
	h := LocalOnly("127.0.0.1:1", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, c := range []struct {
		host, origin string
		want         int
	}{{"127.0.0.1:1", "", 200}, {"127.0.0.1:1", "http://127.0.0.1:1", 200}, {"evil.example", "", 403}, {"127.0.0.1:1", "http://evil.example", 403}} {
		r := httptest.NewRequest("POST", "/", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%v: %d", c, w.Code)
		}
	}
}
