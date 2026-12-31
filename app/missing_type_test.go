package app

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/digitalworkhorse-ai/opencourseauthor/lang"
)

// A file with a content type that nobody knows says so in the language of the
// program.
func TestMissingMainTypeIsSaidInTheLanguageOfTheProgram(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unknown.h5p")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(out)
	for name, data := range map[string]string{
		"h5p.json":             `{"title":"T","mainLibrary":"H5P.Nobody","preloadedDependencies":[{"machineName":"H5P.Nobody","majorVersion":1,"minorVersion":0}]}`,
		"content/content.json": `{}`,
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, data)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	out.Close()

	s, err := New(fstest.MapFS{"core/js/h5p.js": {Data: []byte("core")}}, contentTypes(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Open(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	s.AskPage = func(name string) (string, error) { return filepath.Join(t.TempDir(), name), nil }
	request(s, "GET", "/api/texts?system=de", "")

	want := lang.Get("de").Dialogs["noMainType"]
	if want == "" {
		t.Fatal("no German text")
	}
	for _, c := range [][3]string{
		{"GET", "/play", ""},
		{"GET", "/edit", ""},
		{"POST", "/api/page", `{}`},
		{"POST", "/api/scorm", `{}`},
		{"POST", "/api/scorm2004", `{}`},
		{"POST", "/api/translate", `{"language":"de"}`},
	} {
		if w := request(s, c[0], c[1], c[2]); w.Code != 422 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s %s: %d %q, want %q", c[0], c[1], w.Code, w.Body, want)
		}
	}
}
