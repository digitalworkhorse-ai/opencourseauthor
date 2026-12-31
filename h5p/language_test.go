package h5p

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"
)

// The form of a content type can have a wrong English text. Translations that
// are mostly English then have one more match than English itself.
func TestLanguageIgnoresWrongEnglishInTheForm(t *testing.T) {
	// Only the label is translated, the default texts are English.
	const copied = `{"semantics":[{"label":"x","default":"Begin"},{"default":"Verify"},{"default":"Points"},{"default":"shared by"},{"default":"DONE"}]}`
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, f := range [][2]string{
		{"Sum-1.0/library.json", `{"machineName":"Sum","majorVersion":1,"minorVersion":0,"runnable":1}`},
		{"Sum-1.0/semantics.json", `[{"name":"begin","type":"text","default":"Begin"},
			{"name":"verify","type":"text","default":"Verify"},
			{"name":"points","type":"text","default":"Points"},
			{"name":"divide","type":"text","default":"delt med"},
			{"name":"done","type":"text","default":"DONE"}]`},
		{"Sum-1.0/language/ar.json", copied},
		{"Sum-1.0/language/da.json", copied},
		{"Sum-1.0/language/hu.json", copied},
		{"Sum-1.0/language/de.json", `{"semantics":[{"default":"Anfangen"},{"default":"Prüfen"},{"default":"Punkte"},{"default":"geteilt durch"},{"default":"FERTIG"}]}`},
		// Mostly English, but the rest is its own.
		{"Sum-1.0/language/ja.json", `{"semantics":[{"default":"Begin"},{"default":"確認"},{"default":"Points"},{"default":"shared by"},{"default":"DONE"}]}`},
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
	const english = `{"begin":"Begin","verify":"Verify","points":"Points","divide":"shared by","done":"Done"}`
	for _, c := range []struct{ manifest, content, want string }{
		{`{"language":"und","defaultLanguage":"en"}`, english, "en"},
		{`{}`, english, "en"},
		{`{"defaultLanguage":"ar"}`, english, "ar"},
		{`{"defaultLanguage":"en"}`, `{"begin":"Anfangen","verify":"Prüfen","points":"Punkte","divide":"geteilt durch","done":"Done"}`, "de"},
		{`{"defaultLanguage":"en"}`, `{"begin":"Begin","verify":"確認","points":"Points","divide":"shared by","done":"Done"}`, "ja"},
	} {
		p := &Package{docs: map[string][]byte{manifestName: []byte(c.manifest), contentName: []byte(c.content)}}
		if got := p.Language(all["Sum 1.0"], all); got != c.want {
			t.Errorf("%s %s: language %q, want %q", c.manifest, c.content, got, c.want)
		}
	}
}
