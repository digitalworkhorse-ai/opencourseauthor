package lang

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var placeholder = regexp.MustCompile(`\{\w+\}`)

// Every language must have the same texts with the same placeholders.
func TestLanguagesAreComplete(t *testing.T) {
	read := func(code string) any {
		raw, err := files.ReadFile(code + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	var compare func(path string, want, got any)
	compare = func(path string, want, got any) {
		if reflect.TypeOf(want) != reflect.TypeOf(got) {
			t.Errorf("%s: missing or of another kind", path)
			return
		}
		switch want := want.(type) {
		case map[string]any:
			got := got.(map[string]any)
			for key := range want {
				compare(path+"/"+key, want[key], got[key])
			}
			for key := range got {
				if _, ok := want[key]; !ok {
					t.Errorf("%s/%s: not in en.json", path, key)
				}
			}
		case []any:
			got := got.([]any)
			if len(want) != len(got) {
				t.Errorf("%s: %d texts, want %d", path, len(got), len(want))
				return
			}
			for i := range want {
				compare(path, want[i], got[i])
			}
		case string:
			if got.(string) == "" || !slices.Equal(placeholder.FindAllString(want, -1), placeholder.FindAllString(got.(string), -1)) {
				t.Errorf("%s: %q does not fit %q", path, got, want)
			}
		}
	}
	for _, language := range All() {
		compare(language.Code, read("en"), read(language.Code))
	}
}

// How many exercises are used and free can be one. The texts have no plural
// forms, so these numbers stand after a colon, where no word has to agree.
func TestFolderLimitFitsOneExercise(t *testing.T) {
	for _, language := range All() {
		text := Get(language.Code).AI["fromLimit"]
		for _, number := range []string{": {used}", ": {free}"} {
			if !strings.Contains(text, number) {
				t.Errorf("%s: %q lacks %q", language.Code, text, number)
			}
		}
	}
}

func TestPick(t *testing.T) {
	for want, wanted := range map[string][]string{"de": {"de-AT", "fr"}, "fr": {"xx", "fr"}, "en": {"", "xx-YY"}, "pt-br": {"pt-PT"}, "cs": {"pt-PT", "cs-CZ"}} {
		if got := Pick(wanted...); got != want {
			t.Errorf("Pick(%q) = %q, want %q", wanted, got, want)
		}
	}
}
