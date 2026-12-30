package app

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestReadable(t *testing.T) {
	for in, want := range map[string]string{"#006fbf": "#006fbf", "#000000": "#000000"} {
		if got := readable(parseColor(in)).String(); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	for _, in := range []string{"#ffffff", "#ffd400", "#7fe0a0", "#ff5a00"} {
		if got := readable(parseColor(in)); got.onWhite() < 4.5 {
			t.Errorf("%s becomes %s with contrast %.2f", in, got, got.onWhite())
		}
	}
}

func TestDesigns(t *testing.T) {
	s, _ := opened(t)
	folder := t.TempDir()
	settings := filepath.Join(folder, "settings.json")
	s.UseSettings(settings)
	do := func(want int, target, body string) string {
		t.Helper()
		w := request(s, "POST", target, body)
		if w.Code != want {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
		return w.Body.String()
	}
	logo := filepath.Join(folder, "logo.png")
	os.WriteFile(logo, []byte("picture"), 0o600)
	s.AskAsset = func(string) (string, error) { return logo, nil }
	do(409, "/api/design/pick", `{"kind":"logo"}`) // no design yet
	for _, bad := range []string{`{"color":"red;}</style>"}`, `{"font":"x}"}`, `{"font":"own"}`, `{"corners":"0}"}`, `{"background":"url(x)"}`} {
		do(400, "/api/design", `{"action":"add","design":`+bad+`}`)
	}
	do(400, "/api/design", `{"action":"change","id":"nobody","design":{}}`)
	do(200, "/api/design", `{"action":"add","design":{"name":"Blue","color":"#0000ff","header":"color","background":"#101010","footer":"</p><script>"}}`)
	first := s.designs.Current
	do(422, "/api/design/pick", `{"kind":"font"}`)
	if got := do(200, "/api/design/pick", `{"kind":"logo"}`); !strings.Contains(got, `"logo":"logo.png"`) {
		t.Error(got)
	}
	do(200, "/api/design", `{"action":"add","design":{"name":"Red","color":"#ff0000"}}`)
	do(200, "/api/design", `{"action":"use","id":"`+first+`"}`)
	do(200, "/api/design", `{"action":"change","id":"`+first+`","design":{"name":"Blue","color":"#0000ff","header":"color","background":"#101010","footer":"</p><script>"}}`)
	if s.designs.used().Logo == nil {
		t.Error("a change lost the logo")
	}
	body := string(s.designs.used().body("Tom &amp; <b>"))
	if strings.Contains(body, "<script>") || !strings.Contains(body, "Tom &amp; &lt;b&gt;") || !strings.Contains(body, "data:image/png") {
		t.Error(body)
	}
	if css := string(s.designs.used().css()); !strings.Contains(css, "body{background:#101010}") || !strings.Contains(css, "color:#fff;font-size:14px") {
		t.Error("the text around the exercise cannot be read on a dark background")
	}
	again := &Server{SettingsFile: settings}
	again.loadDesign()
	if len(again.designs.List) != 2 || again.designs.used().Name != "Blue" || again.designs.used().Logo == nil {
		t.Errorf("not kept: %+v", again.designs)
	}
	do(200, "/api/design", `{"action":"remove","id":"`+first+`"}`)
	if s.designs.Current != "" || len(s.designs.List) != 1 {
		t.Errorf("%+v", s.designs)
	}

	// The first version had one design without a name.
	os.WriteFile(filepath.Join(folder, "design.json"), []byte(`{"color":"#112233","font":"Georgia"}`), 0o600)
	again.loadDesign()
	if again.designs.used().Color != "#112233" {
		t.Errorf("not taken over: %+v", again.designs)
	}
	os.WriteFile(filepath.Join(folder, "design.json"), []byte(`{"list":[{"color":"}"}]}`), 0o600)
	again = &Server{SettingsFile: settings}
	again.loadDesign()
	if _, err := os.Stat(filepath.Join(folder, "design.json.damaged")); err != nil || len(again.designs.List) != 0 {
		t.Error("damaged designs are used or lost")
	}
}

func TestWebPage(t *testing.T) {
	s, _ := opened(t)
	core := fstest.MapFS{"core/styles/icons.woff2": {Data: []byte("font")}}
	for _, name := range strings.Fields(coreStyles) {
		core["core/styles/"+name] = &fstest.MapFile{Data: []byte(`a{src:url("icons.woff2?x#y")}`)}
	}
	for _, name := range strings.Fields(coreScripts) {
		core["core/js/"+name] = &fstest.MapFile{Data: []byte(`x = "</script><!--"; for (i = 0; i<scripts.length; i++);`)}
	}
	s.frames.vendor = core
	target := filepath.Join(t.TempDir(), "quiz")
	s.AskPage = func(string) (string, error) { return target, nil }
	if w := request(s, "POST", "/api/edits", `[{"path":["question"],"value":"</script><b>"}]`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := request(s, "POST", "/api/page", `{}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"file":"quiz.html"`) {
		t.Fatal(w.Body)
	}
	raw, err := os.ReadFile(target + ".html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(raw)
	if open, closed := strings.Count(page, "<script>")+strings.Count(page, "<script type="), strings.Count(page, "</script>"); open != closed {
		t.Errorf("%d scripts start, %d end", open, closed)
	}
	for _, want := range []string{"let quiz;", `data-file="core/styles/icons.woff2"`, "url(" + pageBase + "core/styles/icons.woff2)", `"\x3c/script>\x3c!--"; for (i = 0; i<scripts.length`} {
		if !strings.Contains(page, want) {
			t.Errorf("%s is missing", want)
		}
	}
	if strings.Contains(page, `data-file="content/images/a.png"`) {
		t.Error("a file that the exercise does not use is in the page")
	}
	// A failed export keeps what was there.
	s.frames.vendor = fstest.MapFS{}
	target += ".html"
	if w := request(s, "POST", "/api/page", `{}`); w.Code != 422 {
		t.Errorf("%d", w.Code)
	}
	if after, _ := os.ReadFile(target); string(after) != page {
		t.Error("the old page is gone")
	}
}

func TestScorm(t *testing.T) {
	s, _ := opened(t)
	s.frames.vendor = emptyCore()
	s.pkg.Manifest.Title = "Tom &amp; <b>"
	if w := request(s, "POST", "/api/edits", `[{"path":["question"],"value":"<img src=\"images/a.png\">"}]`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	target := filepath.Join(t.TempDir(), "quiz")
	s.AskPage = func(name string) (string, error) {
		if !strings.HasSuffix(name, ".zip") {
			t.Error(name)
		}
		return target, nil
	}
	if w := request(s, "POST", "/api/scorm", `{}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"file":"quiz.zip"`) {
		t.Fatal(w.Body)
	}
	archive, err := zip.OpenReader(target + ".zip")
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	read := func(name string) string {
		raw, err := fs.ReadFile(archive, name)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	manifest := read("imsmanifest.xml")
	var parsed struct {
		Title string `xml:"organizations>organization>item>title"`
	}
	if err := xml.Unmarshal([]byte(manifest), &parsed); err != nil || parsed.Title != "Tom & <b>" {
		t.Errorf("%v %q", err, parsed.Title)
	}
	if read("files/1.png") != "picture" || !strings.Contains(manifest, `<file href="files/1.png"/>`) || !strings.Contains(read("index.html"), `{"content/images/a.png":"files/1.png"}`) {
		t.Error("the picture is not beside the page")
	}
	if page := read("index.html"); !strings.Contains(page, "ask('Initialize'") || strings.Contains(page, "window.scorm2004 = true") || strings.Contains(page, `data-file="content/`) || len(archive.File) != 3 {
		t.Error("the page does not report to the platform")
	}
}

func TestScorm2004(t *testing.T) {
	s, _ := opened(t)
	s.frames.vendor = emptyCore()
	target := filepath.Join(t.TempDir(), "quiz.zip")
	s.AskPage = func(string) (string, error) { return target, nil }
	if w := request(s, "POST", "/api/scorm2004", `{}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	archive, err := zip.OpenReader(target)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	manifest, _ := fs.ReadFile(archive, "imsmanifest.xml")
	page, _ := fs.ReadFile(archive, "index.html")
	if err := xml.Unmarshal(manifest, new(struct{})); err != nil || !bytes.Contains(manifest, []byte("2004 3rd Edition")) || !bytes.Contains(page, []byte("window.scorm2004 = true")) {
		t.Errorf("%v\n%s", err, manifest)
	}
}

// A web page with a very large video becomes an archive with the video beside it.
func TestLargePage(t *testing.T) {
	s, _ := opened(t)
	s.frames.vendor = emptyCore()
	if err := s.pkg.AddMedia("videos/big.mp4", make([]byte, maxPage)); err != nil {
		t.Fatal(err)
	}
	if w := request(s, "POST", "/api/edits", `[{"path":["question"],"value":"<img src=\"images/a.png\"> videos/big.mp4"}]`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	folder := t.TempDir()
	s.AskPage = func(name string) (string, error) { return filepath.Join(folder, name), nil }
	w := request(s, "POST", "/api/page", `{}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"packed":true`) {
		t.Fatal(w.Body)
	}
	files, _ := filepath.Glob(filepath.Join(folder, "*.zip"))
	archive, err := zip.OpenReader(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if len(archive.File) != 2 || archive.File[0].Name != "files/1.mp4" || archive.File[1].Name != "index.html" {
		t.Error(archive.File)
	}
}

func emptyCore() fstest.MapFS {
	core := fstest.MapFS{}
	for _, name := range append(strings.Fields(coreStyles), strings.Fields(coreScripts)...) {
		core["core/styles/"+name], core["core/js/"+name] = &fstest.MapFile{}, &fstest.MapFile{}
	}
	return core
}
