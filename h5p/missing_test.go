package h5p

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// The English texts must be those of the content types that we ship.
func TestMissing(t *testing.T) {
	z, err := zip.OpenReader("../third_party/h5p/content-types.zip")
	if err != nil {
		t.Skip("run scripts/fetch-h5p.sh first")
	}
	defer z.Close()
	all, err := ReadLibraries(z.File)
	if err != nil {
		t.Fatal(err)
	}
	forms := map[string]string{} // of all versions of a content type
	for _, lib := range all {
		form, _ := lib.ReadText("semantics.json")
		var plain any
		json.Unmarshal([]byte(form), &plain)
		var text bytes.Buffer // without \u for signs like 🎄
		write := json.NewEncoder(&text)
		write.SetEscapeHTML(false)
		write.Encode(plain)
		forms[lib.MachineName] += text.String()
	}
	for name, languages := range missing() {
		for language, texts := range languages {
			for english := range texts {
				var quoted bytes.Buffer
				write := json.NewEncoder(&quoted)
				write.SetEscapeHTML(false)
				write.Encode(english)
				if !strings.Contains(forms[name], strings.TrimSpace(quoted.String())) {
					t.Errorf("%s %s: no text %s", name, language, english)
				}
			}
		}
	}
	for _, lib := range all {
		for language := range missing()[lib.MachineName] {
			content, err := lib.Defaults(language)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(content), `"Check"`) || strings.Contains(string(content), `"Retry"`) {
				t.Errorf("%s %s: %s", lib, language, content)
			}
		}
	}
}

// Gaps in a translation are filled, its own texts stay.
func TestWithMissing(t *testing.T) {
	z, err := zip.OpenReader("../third_party/h5p/content-types.zip")
	if err != nil {
		t.Skip("run scripts/fetch-h5p.sh first")
	}
	defer z.Close()
	all, err := ReadLibraries(z.File)
	if err != nil {
		t.Fatal(err)
	}
	var text string
	for _, lib := range all.Newest() {
		if lib.MachineName == "H5P.QuestionSet" {
			text, _ = lib.ReadText("language/de.json")
		}
	}
	if !strings.Contains(text, "Frage zum Anzeigen auswählen") || strings.Contains(text, "Choose question to display") || !strings.Contains(text, `"label"`) {
		t.Error(text)
	}
}
