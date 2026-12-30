package h5p

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testContent = "{\n  \"unknown\": {\"big\": 12345678901234567890, \"html\": \"<p>a &amp; b</p>\"},\n" +
	"  \"questions\": [ {\"params\": {\"question\": \"Old?\", \"x\": 1.0}}, {\"params\": {\"question\": \"Second\"}} ]\n}\n"

type file struct{ name, body string }

func fixture(t *testing.T, files ...file) string {
	t.Helper()
	if files == nil {
		files = []file{
			{"h5p.json", `{"title":"Quiz","mainLibrary":"H5P.QuestionSet","extra":true}`},
			{"content/content.json", testContent},
			{"content/videos/clip.mp4", strings.Repeat("video", 50000)},
			{"H5P.QuestionSet-1.20/library.json", `{}`},
		}
	}
	path := filepath.Join(t.TempDir(), "quiz.h5p")
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, f := range files {
		dst, err := w.Create(f.name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(dst, f.body)
	}
	w.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o640); err != nil {
		t.Fatal(err)
	}
	return path
}

func open(t *testing.T, path string) *Package {
	t.Helper()
	p, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	return p
}

func contents(t *testing.T, path string) map[string]string {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	all := map[string]string{}
	for _, f := range r.File {
		src, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(src)
		if err != nil {
			t.Fatal(err)
		}
		src.Close()
		all[f.Name] = string(body)
	}
	return all
}

func onlyFile(t *testing.T, path string) {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("temporary files left behind: %v", entries)
	}
}

func TestEditChangesNothingElse(t *testing.T) {
	path := fixture(t)
	want := contents(t, path)
	p := open(t, path)
	if err := p.SetText("Neu: „ä“ <b>?", "questions", 0, "params", "question"); err != nil {
		t.Fatal(err)
	}
	if err := p.Save(path); err != nil {
		t.Fatal(err)
	}
	got := contents(t, path)
	if len(got) != len(want) {
		t.Fatalf("got %d files, want %d", len(got), len(want))
	}
	want[contentName] = strings.Replace(testContent, `"Old?"`, `"Neu: „ä“ \u003cb\u003e?"`, 1)
	for name, body := range want {
		if got[name] != body {
			t.Errorf("%s differs", name)
		}
		if strings.Contains(got[name], filepath.Dir(path)) {
			t.Errorf("%s contains a local path", name)
		}
	}
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
		t.Errorf("file mode changed to %v", info.Mode())
	}
	onlyFile(t, path)

	// The same package can be edited and saved again.
	if err := p.SetText("Zwei", "questions", 1, "params", "question"); err != nil {
		t.Fatal(err)
	}
	if err := p.Save(path); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(open(t, path).Content()), `"Zwei"`) {
		t.Error("second save is missing")
	}
}

func TestSaveAsKeepsOriginal(t *testing.T) {
	path := fixture(t)
	before, _ := os.ReadFile(path)
	p := open(t, path)
	p.SetText("New", "questions", 0, "params", "question")
	copied := filepath.Join(t.TempDir(), "copy.h5p")
	if err := p.Save(copied); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Error("original changed")
	}
	if !strings.Contains(contents(t, copied)[contentName], `"New"`) {
		t.Error("copy has no change")
	}
}

func TestFailedSaveKeepsFile(t *testing.T) {
	path := fixture(t)
	p := open(t, path)
	p.SetText("New", "questions", 0, "params", "question")
	// Damage the stored video, so that the check after writing must fail.
	raw, _ := os.ReadFile(path)
	for _, f := range p.archive.File {
		if strings.HasSuffix(f.Name, ".mp4") {
			off, _ := f.DataOffset()
			raw[off+20] ^= 0xff
		}
	}
	os.WriteFile(path, raw, 0o640)
	if err := p.Save(path); err == nil {
		t.Fatal("save must report the damaged file")
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(raw, after) {
		t.Error("existing file was touched")
	}
	onlyFile(t, path)
	if err := p.Save(filepath.Join(t.TempDir(), "missing", "a.h5p")); err == nil {
		t.Error("missing folder must be an error")
	}
}

func TestSetTextRejectsWrongTarget(t *testing.T) {
	p := open(t, fixture(t))
	for _, path := range [][]any{{"nope"}, {"questions", 9}, {"questions"}, {"unknown", "big"}, {"questions", 0, "params", "question", "deeper"}} {
		if err := p.SetText("x", path...); err == nil {
			t.Errorf("%v must be rejected", path)
		}
	}
	if string(p.Content()) != testContent {
		t.Error("content changed")
	}
}

func TestOpenRejectsBrokenFiles(t *testing.T) {
	manifest := file{"h5p.json", `{"mainLibrary":"H5P.Test"}`}
	content := file{contentName, `{}`}
	for name, files := range map[string][]file{
		"no manifest": {content},
		"no content":  {manifest},
		"bad json":    {manifest, {contentName, `{"a":`}},
		"no library":  {{"h5p.json", `{}`}, content},
		"path escape": {manifest, content, {"../evil", ""}},
		"backslash":   {manifest, content, {`..\evil`, ""}},
		"absolute":    {manifest, content, {"/evil", ""}},
		"duplicate":   {manifest, content, content},
	} {
		t.Run(name, func(t *testing.T) {
			if p, err := Open(fixture(t, files...)); err == nil {
				p.Close()
				t.Error("must be rejected")
			}
		})
	}
}

func TestApplyIsAllOrNothing(t *testing.T) {
	p := open(t, fixture(t))
	good := Edit{Path: []any{"questions"}, Value: []byte(`[]`)}
	if err := p.Apply(good, Edit{Path: []any{"nope", "deep"}, Value: []byte(`1`)}); err == nil || p.Dirty() {
		t.Fatal("a failing edit must undo all edits")
	}
	if err := p.Apply(Edit{Path: []any{"new"}, Value: []byte(`{}`)}, Edit{Path: []any{"new", "a"}, Value: []byte(`true`)}); err != nil {
		t.Fatal(err)
	}
	if want := `{"new":{"a":true},` + testContent[1:]; string(p.Content()) != want {
		t.Errorf("got %s", p.Content())
	}
}

func TestFullContentAndMetadata(t *testing.T) {
	path := fixture(t)
	p := open(t, path)
	// The H5P editor sends the same data with other spacing: no change.
	same := []byte(strings.Join(strings.Fields(testContent), " "))
	if err := p.SetContent(same); err != nil || p.Dirty() {
		t.Fatalf("err %v, dirty %v", err, p.Dirty())
	}
	if err := p.SetContent([]byte(`[]`)); err == nil {
		t.Error("a list is no content")
	}
	if err := p.SetMetadata([]byte(`{"title":"Neu","authors":[],"source":null,"mainLibrary":"Evil"}`)); err != nil {
		t.Fatal(err)
	}
	if err := p.Save(path); err != nil {
		t.Fatal(err)
	}
	if got, want := contents(t, path)["h5p.json"], `{"title":"Neu","mainLibrary":"H5P.QuestionSet","extra":true}`; got != want {
		t.Errorf("got %s", got)
	}
	if p.Dirty() || p.Manifest.Title != "Neu" {
		t.Error("state after save is wrong")
	}
}

func TestLibraryOrder(t *testing.T) {
	p := open(t, fixture(t,
		file{"h5p.json", `{"mainLibrary":"A","preloadedDependencies":[{"machineName":"A","majorVersion":"1","minorVersion":"0"}]}`},
		file{contentName, `{}`},
		file{"A-1.0.3/library.json", `{"machineName":"A","majorVersion":1,"minorVersion":0,"preloadedJs":[{"path":"a.js"}],"preloadedDependencies":[{"machineName":"B","majorVersion":1,"minorVersion":2}],"editorDependencies":[{"machineName":"E","majorVersion":1,"minorVersion":0}]}`},
		file{"B-1.2/library.json", `{"machineName":"B","majorVersion":1,"minorVersion":2,"preloadedDependencies":[{"machineName":"A","majorVersion":1,"minorVersion":0}]}`},
		file{"E-1.0/library.json", `{"machineName":"E","majorVersion":1,"minorVersion":0}`},
	))
	libs, err := p.Libraries()
	if err != nil {
		t.Fatal(err)
	}
	deps, err := p.Dependencies()
	if err != nil {
		t.Fatal(err)
	}
	order := libs.Order(deps)
	if len(order) != 2 || order[0].MachineName != "B" || order[1].MachineName != "A" {
		t.Errorf("wrong order: %v", order)
	}
	if js, _ := order[1].Assets(); js[0] != "A-1.0.3/a.js" {
		t.Errorf("wrong asset path: %v", js)
	}
	if e := libs.EditorOrder(libs["A 1.0"]); len(e) != 1 || e[0].MachineName != "E" {
		t.Errorf("wrong editor libraries: %v", e)
	}
}

// Lumi stores where the file is on the computer of the author.
func TestSaveLeavesOutLocalPath(t *testing.T) {
	for config, kept := range map[string]bool{`{"path":"C:\\Users\\someone\\quiz.h5p"}`: false, `{"steps":[1]}`: true} {
		path := fixture(t, file{"h5p.json", `{"title":"Quiz","mainLibrary":"H5P.QuestionSet"}`},
			file{"content/content.json", testContent}, file{"content/config.json", config}, file{"content/images/a.png", "picture"})
		p := open(t, path)
		for range 2 { // the second time it is already gone
			if err := p.Save(path); err != nil {
				t.Fatal(err)
			}
		}
		got := contents(t, path)
		if _, ok := got["content/config.json"]; ok != kept || got["content/images/a.png"] != "picture" {
			t.Errorf("%s: kept %v", config, ok)
		}
	}
}
