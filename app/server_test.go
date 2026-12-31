package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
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

// contentTypes is a small version of the archive that comes with the program.
func contentTypes(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, f := range [][2]string{
		{"H5P.Set-1.0/library.json", `{"machineName":"H5P.Set","title":"Set","majorVersion":1,"minorVersion":0,"runnable":1,"preloadedDependencies":[{"machineName":"H5P.Base","majorVersion":1,"minorVersion":0}],"editorDependencies":[{"machineName":"H5PEditor.Set","majorVersion":1,"minorVersion":0}]}`},
		{"H5P.Extra-0.12/library.json", `{"machineName":"H5P.Extra","title":"Old","majorVersion":0,"minorVersion":12,"runnable":1}`},
		{"H5P.Set-1.0/semantics.json", `[{"name":"intro","type":"text","default":"Hello"},{"name":"items","type":"list","field":{"name":"item","type":"library","options":["H5P.Extra 1.0"]}}]`},
		{"H5P.Set-1.0/language/de.json", `{"semantics":[{"default":"Hallo"}]}`},
		{"H5P.Base-1.0/library.json", `{"machineName":"H5P.Base","title":"Base","majorVersion":1,"minorVersion":0,"runnable":0}`},
		{"H5P.Extra-1.0/library.json", `{"machineName":"H5P.Extra","title":"Extra","majorVersion":1,"minorVersion":0,"runnable":"1"}`},
		{"H5PEditor.Set-1.0/library.json", `{"machineName":"H5PEditor.Set","title":"Editor","majorVersion":1,"minorVersion":0,"runnable":0}`},
	} {
		w, _ := z.Create(f[0])
		io.WriteString(w, f[1])
	}
	z.Close()
	return out.Bytes()
}

func request(s http.Handler, method, target, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if strings.HasPrefix(target, "/ajax") {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if strings.HasPrefix(target, "/api") {
		r.Header.Set("X-OpenCourseAuthor", "1")
	}
	w := httptest.NewRecorder()
	if server, ok := s.(*Server); ok && !strings.HasPrefix(target, "/api") {
		s = server.frames.mux
	}
	s.ServeHTTP(w, r)
	return w
}

func opened(t *testing.T) (*Server, string) {
	t.Helper()
	path := writePackage(t)
	s, err := New(fstest.MapFS{"core/js/h5p.js": {Data: []byte("core")}}, contentTypes(t))
	if err != nil {
		t.Fatal(err)
	}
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
	// Saving opens the file again. Its own libraries must still be readable.
	if w := request(s, "GET", "/h5p/libraries/H5P.Quiz-1.2.7/quiz.js", ""); w.Code != 200 || w.Body.String() != "let quiz;" {
		t.Errorf("library after saving: %d %s", w.Code, w.Body)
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
		len(lib.JavaScript) != 1 || lib.JavaScript[0] != s.frames.path+"/h5p/libraries/H5PEditor.List-1.0/list.js" {
		t.Errorf("%v %+v", err, lib)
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
	s.frames.mux.ServeHTTP(w, r)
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
		host, origin, site string
		want               int
	}{
		{"127.0.0.1:1", "", "", 200},
		{"127.0.0.1:1", "http://127.0.0.1:1", "", 200},
		{"127.0.0.1:1", "null", "same-origin", 200},
		{"127.0.0.1:1", "null", "cross-site", 403},
		{"127.0.0.1:1", "null", "", 403},
		{"127.0.0.1:1", "http://evil.example", "same-origin", 403},
		{"127.0.0.1:1", "http://evil.example", "", 403},
		{"evil.example", "", "", 403},
	} {
		r := httptest.NewRequest("POST", "/", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		r.Header.Set("Sec-Fetch-Site", c.site)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%v: %d", c, w.Code)
		}
	}
}

func post(s http.Handler, target, field, file string, data []byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("field", field)
	part, _ := form.CreateFormFile("file", file)
	part.Write(data)
	form.Close()
	r := httptest.NewRequest("POST", target, &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestNewFileWithPicture(t *testing.T) {
	s, _ := opened(t)
	target := filepath.Join(t.TempDir(), "chosen")
	var suggested string
	s.AskTarget = func(name string) (string, error) { suggested = name; return target, nil }
	if w := request(s, "GET", "/api/types", ""); strings.TrimSpace(w.Body.String()) != `{"languages":["de","en"],"types":["H5P.Extra 1.0","H5P.Set 1.0"]}` {
		t.Errorf("types: %s", w.Body)
	}
	if w := request(s, "POST", "/api/new", `{"library":"H5P.Base 1.0"}`); w.Code != http.StatusNotFound {
		t.Errorf("building block: %d", w.Code)
	}
	if w := request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"a/b: c","language":"de"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"intro":"Hallo"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}

	var picture bytes.Buffer
	png.Encode(&picture, image.NewGray(image.Rect(0, 0, 3, 2)))
	upload := func(field, name string, data []byte) (int, string) {
		w := post(s.frames.mux, "/ajax/files", field, name, data)
		var result struct {
			Path          string
			Width, Height int
		}
		json.Unmarshal(w.Body.Bytes(), &result)
		if w.Code == 200 && (result.Width != 3 || result.Height != 2) {
			t.Errorf("size: %+v", result)
		}
		return w.Code, result.Path
	}
	_, used := upload(`{"type":"image"}`, "A.PNG", picture.Bytes())
	_, unused := upload(`{"type":"image"}`, "b.png", picture.Bytes())
	for name, data := range map[string][]byte{"a.html": picture.Bytes(), "a.svg": []byte("<svg/>"), "a.png": []byte("text")} {
		if code, _ := upload(`{"type":"image"}`, name, data); code != http.StatusUnsupportedMediaType && code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", name, code)
		}
	}
	if w := request(s, "GET", "/h5p/content/1/"+used, ""); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("%s: %d", used, w.Code)
	}

	content := `{"library":"H5P.Set 1.0","done":true,"params":{"params":{"items":[{"library":"H5P.Extra 1.0","params":{"file":"` + used + `"}}]},"metadata":{"title":"Neu"}}}`
	if w := request(s, "POST", "/api/content", content); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := request(s, "POST", "/api/save", `{}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"file":"chosen.h5p"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if suggested != "Neu.h5p" || s.Unsaved() {
		t.Errorf("suggested %q, unsaved %v", suggested, s.Unsaved())
	}
	z, err := zip.OpenReader(target + ".h5p")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	names := map[string]bool{}
	for _, f := range z.File {
		names[f.Name] = true
	}
	if !names["content/"+used] || names["content/"+unused] || !names["H5PEditor.Set-1.0/library.json"] || !names["H5P.Extra-1.0/library.json"] || names["H5P.Quiz-1.2.7/library.json"] {
		t.Errorf("files: %v", names)
	}
	manifest := entry(t, target+".h5p", "h5p.json")
	for _, want := range []string{`"H5P.Base"`, `"H5P.Set"`, `"H5P.Extra"`, `"title":"Neu"`} {
		if !strings.Contains(manifest, want) {
			t.Errorf("%s is missing in %s", want, manifest)
		}
	}
}

func TestContentCannotCallTheProgram(t *testing.T) {
	s, _ := opened(t)
	r := httptest.NewRequest("GET", "/api/state", nil)
	r.Header.Set("Origin", "null")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("state: %d", w.Code)
	}
	r = httptest.NewRequest("OPTIONS", "/api/save", nil)
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code < 400 || w.Header().Get("Access-Control-Allow-Headers") != "" {
		t.Errorf("preflight: %d", w.Code)
	}

	// The frames have another address, which is hard to guess and has no /api.
	if err := s.ServeFrames(); err != nil {
		t.Fatal(err)
	}
	root := strings.TrimSuffix(s.frames.base, s.frames.path)
	get := func(url, origin string) int {
		r, _ := http.NewRequest("GET", url, nil)
		r.Header.Set("X-OpenCourseAuthor", "1")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	for _, c := range []struct {
		url, origin string
		code        int
	}{
		{s.frames.base + "/play", "", 200},
		{s.frames.base + "/play", root, 200},
		{s.frames.base + "/play", "https://example.org", 403},
		{s.frames.base + "/api/state", "", 404},
		{root + "/play", "", 404},
		{root + "/api/state", "", 404},
	} {
		if code := get(c.url, c.origin); code != c.code {
			t.Errorf("%s from %q: %d", strings.TrimPrefix(c.url, root), c.origin, code)
		}
	}
}

func TestLanguages(t *testing.T) {
	s, err := New(fstest.MapFS{}, contentTypes(t))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "new", "settings.json")
	s.UseSettings(file)
	s.LanguageChanged = func() {}
	if got := request(s, "GET", "/api/texts?system=fr-CA,en", "").Body.String(); !strings.Contains(got, `"language":"fr"`) || s.Texts().Name != "Français" {
		t.Errorf("language of the computer: %.80s", got)
	}
	if code := request(s, "POST", "/api/language", `{"language":"../x"}`).Code; code != 404 {
		t.Error("unknown language:", code)
	}
	request(s, "POST", "/api/language", `{"language":"de"}`)
	s, _ = New(fstest.MapFS{}, contentTypes(t))
	s.UseSettings(file)
	if request(s, "GET", "/api/texts?system=fr", ""); s.Texts().Name != "Deutsch" {
		t.Error("the choice is lost after a new start")
	}

	// The exercise has a language of its own.
	got := request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"T","language":"en"}`).Body.String()
	if !strings.Contains(got, `"intro":"Hello"`) || !strings.Contains(got, `"language":"en"`) {
		t.Error("new:", got)
	}
	got = request(s, "POST", "/api/translate", `{"language":"de"}`).Body.String()
	if !strings.Contains(got, `"intro":"Hallo"`) || !strings.Contains(got, `"language":"de"`) {
		t.Error("translated:", got)
	}
}

type memory map[string]string

func (m memory) Get(name string) (string, error) { return m[name], nil }
func (m memory) Set(name, secret string) error   { m[name] = secret; return nil }

type fakeAI struct{ key string }

func (f fakeAI) Check(context.Context) error {
	if f.key != "good" {
		return ai.ErrBadKey
	}
	return nil
}

func (f fakeAI) Complete(_ context.Context, _, input string, _ map[string]any) (string, error) {
	_, task, _ := strings.Cut(input, "\nTASK\n")
	return `{"note":"Changed","steps":[{"op":"set","path":"intro","value":"About ` + task + `"}]}`, nil
}

func TestAI(t *testing.T) {
	s, _ := opened(t)
	secrets := memory{}
	var visited string
	s.UseAI(secrets, func(address string) { visited = address })
	s.assistant.client = func(_, secret string) (ai.Client, error) { return fakeAI{secret}, nil }

	draft := func() *httptest.ResponseRecorder { return request(s, "POST", "/api/ai/change", `{"task":"cats"}`) }
	if w := draft(); w.Code != 502 || !strings.Contains(w.Body.String(), "notConnected") {
		t.Errorf("without a provider: %d %s", w.Code, w.Body)
	}
	if w := request(s, "POST", "/api/ai/connect", `{"provider":"claude","key":"bad"}`); !strings.Contains(w.Body.String(), "badKey") || len(secrets) != 0 {
		t.Errorf("bad key: %s, kept %v", w.Body, secrets)
	}
	w := request(s, "POST", "/api/ai/connect", `{"provider":"claude","key":" good "}`)
	if w.Code != 200 || secrets["claude"] != "good" || strings.Contains(w.Body.String(), "good") {
		t.Errorf("connect: %s, kept %v", w.Body, secrets)
	}
	if w := request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"T","language":"de"}`); !strings.Contains(w.Body.String(), `"fresh":true`) {
		t.Errorf("new: %s", w.Body)
	}
	old := string(s.pkg.Content())
	if w := draft(); w.Code != 200 || !strings.Contains(w.Body.String(), `"changed":true`) || !strings.Contains(string(s.pkg.Content()), `"intro":"About cats"`) {
		t.Errorf("change: %d %s %s", w.Code, w.Body, s.pkg.Content())
	}
	if w := request(s, "POST", "/api/history", `{}`); w.Code != 200 || string(s.pkg.Content()) != old {
		t.Errorf("undo assistant: %d %s", w.Code, s.pkg.Content())
	}
	if w := request(s, "POST", "/api/history", `{"redo":true}`); w.Code != 200 || !strings.Contains(string(s.pkg.Content()), "About cats") {
		t.Errorf("redo assistant: %d %s", w.Code, s.pkg.Content())
	}
	if w := request(s, "POST", "/api/ai/show", `{"before":true}`); w.Code != 200 || string(s.pkg.Content()) != old {
		t.Errorf("before: %d %s", w.Code, s.pkg.Content())
	}
	if w := request(s, "POST", "/api/ai/show", `{"before":false}`); w.Code != 200 || !strings.Contains(string(s.pkg.Content()), "About cats") {
		t.Errorf("after: %d %s", w.Code, s.pkg.Content())
	}
	request(s, "POST", "/api/edits", `[{"path":["intro"],"value":"Mine"}]`)
	if w := request(s, "POST", "/api/ai/show", `{"before":true}`); w.Code != 422 || !strings.Contains(string(s.pkg.Content()), "Mine") {
		t.Errorf("lost what was typed: %d %s", w.Code, s.pkg.Content())
	}
	request(s, "POST", "/api/ai/browse", `{"page":"https://evil.example"}`)
	if visited != "" {
		t.Error("opened", visited)
	}
	if request(s, "POST", "/api/ai/disconnect", `{}`); secrets["claude"] != "" {
		t.Error("the key is still there")
	}
	if w := draft(); w.Code != 502 {
		t.Errorf("after disconnecting: %d", w.Code)
	}
}

func TestVideo(t *testing.T) {
	s, _ := opened(t)
	pkg, err := h5p.Create("Tom &quot;&amp; Co&quot;", "de", s.types["H5P.Set 1.0"], s.types)
	if err != nil {
		t.Fatal(err)
	}
	if s.use(pkg); s.Unsaved() || fileName(pkg) != "Tom & Co.h5p" {
		t.Errorf("a new exercise: unsaved %v, name %q", s.Unsaved(), fileName(pkg))
	}

	// Only what the content type allows can be put in.
	if w := request(s, "POST", "/api/part", `{"library":"H5P.Base 1.0"}`); w.Code != 404 {
		t.Errorf("not allowed: %d", w.Code)
	}
	s.libs["H5P.Extra 1.0"] = s.libs["H5P.Set 1.0"] // it has a form
	if w := request(s, "POST", "/api/part", `{"library":"H5P.Extra 1.0"}`); w.Code != 200 || !strings.Contains(w.Body.String(), "Hallo") {
		t.Errorf("part: %d %s", w.Code, w.Body)
	}

	add := func(body string) string {
		var result struct{ Path, Mime string }
		w := request(s, "POST", "/api/video", body)
		json.Unmarshal(w.Body.Bytes(), &result)
		if result.Path != "" && result.Mime != "video/mp4" {
			t.Errorf("video: %s", w.Body)
		}
		return result.Path
	}
	folder := t.TempDir()
	picked := ""
	s.AskVideo = func() (string, error) { return picked, nil }
	if add(`{}`) != "" {
		t.Error("cancelling added a video")
	}
	for _, name := range []string{"a.MP4", "a.txt"} {
		picked = filepath.Join(folder, name)
		os.WriteFile(picked, []byte("video"), 0o600)
		if got := add(`{}`); (got != "") != (name == "a.MP4") {
			t.Errorf("%s: %q", name, got)
		}
	}
	path := add(`{"example":true}`)
	if w := request(s, "GET", "/h5p/content/1/"+path, ""); w.Code != 200 || w.Body.Len() < 100000 {
		t.Errorf("example: %d, %d bytes", w.Code, w.Body.Len())
	}

	// One exercise inside a video is shown on its own.
	if w := request(s, "POST", "/api/edits", `[{"path":["interactiveVideo"],"value":{"assets":{"interactions":[{"action":{"library":"H5P.Set 1.0","params":{"intro":"inner"}}}]}}}]`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if !s.Unsaved() {
		t.Error("the change is not noticed")
	}
	if request(s, "POST", "/api/fresh", `{}`); s.Unsaved() {
		t.Error("an example must not ask before it goes away")
	}
	if w := request(s, "GET", "/play?part=interactiveVideo/assets/interactions/0/action", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "inner") || strings.Contains(w.Body.String(), "interactiveVideo") {
		t.Errorf("part: %d", w.Code)
	}
	for _, number := range []string{"1", "-1", "x", "0/action/params"} {
		if w := request(s, "GET", "/play?part=interactiveVideo/assets/interactions/"+number+"/action", ""); w.Code != 422 {
			t.Errorf("part %s: %d", number, w.Code)
		}
	}
}

func TestPicture(t *testing.T) {
	s, _ := opened(t)
	picked := ""
	s.AskMedia = func(kind string, many bool) ([]string, error) {
		if !strings.Contains(MediaEndings(kind), "*.jpg") || many {
			t.Error(kind, many)
		}
		if picked == "" {
			return nil, nil
		}
		return []string{picked}, nil
	}
	if w := request(s, "POST", "/api/media", `{"kind":"image"}`); w.Code != 200 || strings.Contains(w.Body.String(), "path") {
		t.Errorf("cancelled: %d %s", w.Code, w.Body)
	}
	var data bytes.Buffer
	png.Encode(&data, image.NewGray(image.Rect(0, 0, 30, 20)))
	for name, want := range map[string]int{"a.png": 200, "broken.jpg": 422, "a.svg": 422} {
		picked = filepath.Join(t.TempDir(), name)
		if want == 200 {
			os.WriteFile(picked, data.Bytes(), 0o600)
		} else {
			os.WriteFile(picked, []byte("no picture"), 0o600)
		}
		w := request(s, "POST", "/api/media", `{"kind":"image"}`)
		if w.Code != want || want == 200 && !strings.Contains(w.Body.String(), `"width":30`) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

// Turning an exercise into another type keeps its pictures.
func TestTurnIntoAnotherType(t *testing.T) {
	s, _ := opened(t)
	request(s, "POST", "/api/edits", `[{"path":["question"],"value":"<img src=\"images/a.png\">"}]`)
	if w := request(s, "POST", "/api/new", `{"library":"H5P.Set 1.0","title":"T","language":"en","keep":true}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	target := filepath.Join(t.TempDir(), "new.h5p")
	if w := request(s, "POST", "/api/edits", `[{"path":["intro"],"value":"images/a.png"}]`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if err := s.pkg.Save(target); err != nil {
		t.Fatal(err)
	}
	if got := entry(t, target, "content/images/a.png"); got != "picture" {
		t.Error(got)
	}
	if got := s.turns(s.types["H5P.Extra 1.0"]); !slices.Equal(got, []string{"Set"}) {
		t.Error(got)
	}
}

// Files that cannot be opened are explained in the language of the user.
func TestUnderstandableFaults(t *testing.T) {
	s, _ := opened(t)
	broken := filepath.Join(t.TempDir(), "broken.h5p")
	os.WriteFile(broken, []byte("no archive"), 0o600)
	empty := filepath.Join(t.TempDir(), "empty.h5p")
	os.WriteFile(empty, []byte("PK\x05\x06"+strings.Repeat("\x00", 18)), 0o600)
	for file, key := range map[string]string{broken: "fileDamaged", empty: "fileDamaged", broken + "x": "fileMissing"} {
		s.AskFile = func() (string, error) { return file, nil }
		if w := request(s, "POST", "/api/open", `{}`); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), s.Texts().Dialogs[key]) {
			t.Errorf("%s: %s", key, w.Body)
		}
	}
}
