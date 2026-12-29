package app

import (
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

func TestDesign(t *testing.T) {
	s, _ := opened(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	s.UseSettings(settings)
	for _, bad := range []string{`{"color":"red;}</style>"}`, `{"font":"x}"}`, `{"font":"own"}`} {
		if w := request(s, "POST", "/api/design", bad); w.Code != 400 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
	logo := filepath.Join(t.TempDir(), "logo.png")
	os.WriteFile(logo, []byte("picture"), 0o600)
	s.AskAsset = func(string) (string, error) { return logo, nil }
	if w := request(s, "POST", "/api/design/pick", `{"kind":"font"}`); w.Code != 422 {
		t.Errorf("a picture as a font: %d", w.Code)
	}
	if w := request(s, "POST", "/api/design/pick", `{"kind":"logo"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := request(s, "POST", "/api/design", `{"color":"#FFD400","font":"Georgia","logo":true}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"color":"#ffd400"`) {
		t.Fatal(w.Body)
	}
	again := &Server{SettingsFile: settings}
	again.loadDesign()
	if again.design.Color != "#ffd400" || again.design.Font != "Georgia" || again.design.Logo == nil {
		t.Errorf("not kept: %+v", again.design)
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
