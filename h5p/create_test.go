package h5p

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"testing"
)

func TestDefaults(t *testing.T) {
	const form = `[
		{"name":"empty","type":"text"},
		{"name":"label","type":"text","default":"Check"},
		{"name":"yes","type":"boolean","default":true},
		{"name":"single","type":"group","fields":[{"name":"inner","type":"list","field":{"name":"range","type":"group","fields":[{"name":"from","type":"number","min":0.1,"default":0},{"name":"to","type":"number","default":100}]}}]},
		{"name":"answers","type":"list","min":1,"defaultNum":2,"field":{"name":"answer","type":"group","fields":[{"name":"text","type":"text"},{"name":"tip","type":"text","default":"Tip"}]}},
		{"name":"lines","type":"list","min":1,"field":{"name":"line","type":"text"}},
		{"name":"parts","type":"list","field":{"name":"part","type":"library"}}
	]`
	const german = `{"semantics":[{},{"default":"Prüfen"},{"default":"wrong"},{},{"field":{"fields":[{},{"default":"Tipp"}]}}]}`
	got, err := Defaults([]byte(form), []byte(german))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"answers":[{"tip":"Tipp"},{"tip":"Tipp"}],"label":"Prüfen","lines":[""],"parts":[],"single":[{"from":0,"to":100}],"yes":true}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestTranslate(t *testing.T) {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, f := range [][2]string{
		{"Outer-1.0/library.json", `{"machineName":"Outer","majorVersion":1,"minorVersion":0,"runnable":1}`},
		{"Outer-1.0/semantics.json", `[{"name":"title","type":"text"},
			{"name":"l10n","type":"group","fields":[{"name":"check","type":"text","default":"Check"},{"name":"retry","type":"text","default":"Retry"}]},
			{"name":"one","type":"group","fields":[{"name":"inner","type":"text","default":"Go &amp; see"}]},
			{"name":"parts","type":"list","field":{"name":"part","type":"library"}}]`},
		{"Outer-1.0/language/de.json", `{"semantics":[{},{"fields":[{"default":"Prüfen"},{"default":"Nochmal"}]},{"fields":[{"default":"Los"}]},{}]}`},
		{"Outer-1.0/language/fr.json", `{"semantics":[{},{"fields":[{"default":"Vérifier"}]}]}`},
		{"Inner-1.0/library.json", `{"machineName":"Inner","majorVersion":1,"minorVersion":0}`},
		{"Inner-1.0/semantics.json", `[{"name":"ok","type":"text","default":"OK then"}]`},
		{"Inner-1.0/language/de.json", `{"semantics":[{"default":"Na gut"}]}`},
	} {
		w, _ := z.Create(f[0])
		io.WriteString(w, f[1])
	}
	z.Close()
	archive, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	all, err := ReadLibraries(archive.File)
	if err != nil {
		t.Fatal(err)
	}
	main := all["Outer 1.0"]
	p := &Package{docs: map[string][]byte{
		manifestName: []byte(`{"title":"T","language":"en"}`), // a wrong language, as in many files
		contentName:  []byte(`{"title":"Prüfen","l10n":{"check":"Prüfen","retry":"My own"}, "one":"Los","parts":[{"library":"Inner 1.0","params":{"ok":"Na gut"}}]}`),
	}, dirty: map[string]bool{}}
	if got := p.Language(main, all); got != "de" {
		t.Errorf("language %q, want de", got)
	}
	if err := p.Translate("fr", main, all); err != nil {
		t.Fatal(err)
	}
	// Without a French text it is the English one. Own texts stay.
	want := `{"title":"Prüfen","l10n":{"check":"Vérifier","retry":"My own"}, "one":"Go \u0026amp; see","parts":[{"library":"Inner 1.0","params":{"ok":"OK then"}}]}`
	if got := string(p.Content()); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A text with a formula brings the library that shows it, and only then.
func TestFormula(t *testing.T) {
	z, err := zip.OpenReader("../third_party/h5p/content-types.zip")
	if err != nil {
		t.Skip("run scripts/fetch-h5p.sh first")
	}
	defer z.Close()
	all, err := ReadLibraries(z.File)
	if err != nil {
		t.Fatal(err)
	}
	var main *Library
	for _, lib := range all.Newest() {
		if lib.MachineName == "H5P.MultiChoice" {
			main = lib
		}
	}
	p, err := Create("T", "de", main, all)
	if err != nil {
		t.Fatal(err)
	}
	has := func() (listed, shown, inside bool) {
		is := func(d Dependency) bool { return d.MachineName == "H5P.MathDisplay" }
		deps, _ := p.Dependencies()
		more, _ := p.Shown(all)
		return slices.ContainsFunc(deps, is), slices.ContainsFunc(more, is), p.File("H5P.MathDisplay-1.0/library.json") != nil
	}
	for text, want := range map[string]bool{`"5 $ or 10 $"`: false, `"\\(x^2\\)"`: true, `"$$x$$"`: true, `"\\[x\\]"`: true} {
		if err := p.Apply(Edit{Path: []any{"question"}, Value: json.RawMessage(text)}); err != nil {
			t.Fatal(err)
		}
		if _, shown, _ := has(); shown != want {
			t.Errorf("%s: %v", text, shown)
		}
	}
	if listed, _, inside := has(); listed || inside {
		t.Error("the library is there too early")
	}
	p.Apply(Edit{Path: []any{"question"}, Value: json.RawMessage(`"\\(x\\)"`)})
	if err := p.AddLibraries(all); err != nil {
		t.Fatal(err)
	}
	if listed, shown, inside := has(); !listed || !shown || !inside {
		t.Error(listed, shown, inside)
	}
}
