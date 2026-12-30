package app

import (
	"encoding/json"
	"strings"
	"testing"

	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

// Every content type can be started, and a book offers what fits on its pages.
func TestNewOfEveryType(t *testing.T) {
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	var list struct{ Types []string }
	json.Unmarshal(request(s, "GET", "/api/types", "").Body.Bytes(), &list)
	if len(list.Types) < 48 {
		t.Fatal(list.Types)
	}
	for _, library := range list.Types {
		w := request(s, "POST", "/api/new", `{"library":"`+library+`","title":"T","language":"de"}`)
		if w.Code != 200 {
			t.Errorf("%s: %s", library, w.Body)
		}
		if strings.HasPrefix(library, "H5P.InteractiveBook ") && !strings.Contains(w.Body.String(), `"H5P.MultiChoice `) {
			t.Error("a book has no questions to add")
		}
	}
}
