package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

// testCommons answers like Wikimedia Commons. The second picture has a license
// that H5P does not know.
func testCommons(t *testing.T, s *Server) {
	var web *httptest.Server
	var busy, tired atomic.Bool
	busy.Store(true)
	tired.Store(true)
	web = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".png") {
			if busy.CompareAndSwap(true, false) { // the first one has to be asked for again
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			png.Encode(w, image.NewRGBA(image.Rect(0, 0, 8, 4)))
			return
		}
		if tired.CompareAndSwap(true, false) {
			w.Write([]byte(`{"error":{"code":"cirrussearch-too-busy-error"}}`))
			return
		}
		if strings.HasPrefix(r.FormValue("gsrsearch"), "nothing") {
			w.Write([]byte(`{"batchcomplete":true}`))
			return
		}
		page := func(index int, title, license string) map[string]any {
			return map[string]any{"index": index, "title": title, "imageinfo": []any{map[string]any{
				"width": 4000, "mime": "image/png", "url": web.URL + "/a.png", "thumburl": web.URL + "/330px-a.png", "descriptionurl": "https://example.org/a",
				"extmetadata": map[string]any{"Artist": map[string]any{"value": `<a href="x">Ada &amp; Co</a>`}, "License": map[string]any{"value": license}, "LicenseShortName": map[string]any{"value": "CC BY-SA 3.0"}},
			}}}
		}
		json.NewEncoder(w).Encode(map[string]any{"query": map[string]any{"pages": []any{page(3, "File:C.png", "cc0"), page(2, "File:B.png", "gfdl"), page(1, "File:A.png", "cc-by-sa-3.0-de")}}})
	}))
	t.Cleanup(web.Close)
	s.commons.api = web.URL + "/api"
}

func TestPictures(t *testing.T) {
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	testCommons(t, s)
	request(s, "POST", "/api/new", `{"library":"H5P.Dialogcards 1.9","title":"T","language":"de"}`)
	var found struct{ Pictures []picture }
	json.Unmarshal(request(s, "POST", "/api/pictures/search", `{"words":"cat"}`).Body.Bytes(), &found)
	if len(found.Pictures) != 2 || found.Pictures[0].ID != "File:A.png" || found.Pictures[0].Author != "Ada & Co" || !strings.HasPrefix(found.Pictures[0].Preview, "data:image/png") {
		t.Fatalf("%+v", found.Pictures)
	}
	w := request(s, "POST", "/api/pictures/use", `{"id":"File:A.png"}`)
	for _, want := range []string{`"license":"CC BY-SA"`, `"version":"3.0"`, `"width":8`, `"source":"https://example.org/a"`, `"path":"images/`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s is missing in %s", want, w.Body)
		}
	}
	if w := request(s, "POST", "/api/pictures/use", `{"id":"https://example.org/x.png"}`); w.Code != 404 {
		t.Error("the page can name any address")
	}
}

func TestPicturesForAssistant(t *testing.T) {
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	testCommons(t, s)
	request(s, "POST", "/api/new", `{"library":"H5P.Dialogcards 1.9","title":"T","language":"de"}`)
	main, content := s.mainLibrary(), s.pkg.Content()
	step := func(words string) []h5p.Step {
		return []h5p.Step{{Op: "set", Path: "dialogs", Value: json.RawMessage(`[{"text":"<p>A</p>","answer":"<p>B</p>","image":{"search":"` + words + `"},"imageAltText":"A cat"}]`)}}
	}
	files, steps := map[string]wished{}, step("cat")
	if err := s.findPictures(t.Context(), steps, files, nil); err != nil {
		t.Fatal(err)
	}
	next, err := main.Change(content, steps, "de", s.libs, files["cat"].file)
	if err != nil || !bytes.Contains(next, []byte(files["cat"].file["path"].(string))) || !bytes.Contains(next, []byte(`"CC BY-SA"`)) {
		t.Fatal(err, string(next))
	}
	if err := s.findPictures(t.Context(), step("nothing"), files, nil); err == nil {
		t.Error("nobody says that there is no such picture")
	}
}
