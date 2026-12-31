package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

// fakeCommons says what testCommons does with a search: "busy", "nothing",
// "document", "hang" or, if empty, two usable pictures.
type fakeCommons struct {
	mu       sync.Mutex
	answer   func(search string) string
	searches []string
}

func (f *fakeCommons) asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.searches)
}

// testCommons answers like Wikimedia Commons. The second picture has a license
// that H5P does not know.
func testCommons(t *testing.T, s *Server) *fakeCommons {
	fake := &fakeCommons{}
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
		how := ""
		fake.mu.Lock()
		fake.searches = append(fake.searches, r.FormValue("gsrsearch"))
		if fake.answer != nil {
			how = fake.answer(r.FormValue("gsrsearch"))
			tired.Store(false)
		}
		fake.mu.Unlock()
		if how == "hang" {
			<-r.Context().Done()
			return
		}
		if how == "busy" || tired.CompareAndSwap(true, false) {
			w.Write([]byte(`{"error":{"code":"cirrussearch-too-busy-error"}}`))
			return
		}
		if how == "nothing" || strings.HasPrefix(r.FormValue("gsrsearch"), "nothing") {
			w.Write([]byte(`{"batchcomplete":true}`))
			return
		}
		page := func(index int, title, license string) map[string]any {
			return map[string]any{"index": index, "title": title, "imageinfo": []any{map[string]any{
				"width": 4000, "mime": "image/png", "url": web.URL + "/a.png", "thumburl": web.URL + "/330px-a.png", "descriptionurl": "https://example.org/a",
				"extmetadata": map[string]any{"Artist": map[string]any{"value": `<a href="x">Ada &amp; Co</a>`}, "License": map[string]any{"value": license}, "LicenseShortName": map[string]any{"value": "CC BY-SA 3.0"}},
			}}}
		}
		if how == "document" { // the title search finds other files too
			w.Write([]byte(`{"query":{"pages":[{"index":1,"title":"File:D.pdf","imageinfo":[{"mime":"application/pdf","url":"x","thumburl":"x","extmetadata":{"License":{"value":"cc0"}}}]}]}}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"query": map[string]any{"pages": []any{page(3, "File:C.png", "cc0"), page(2, "File:B.png", "gfdl"), page(1, "File:A.png", "cc-by-sa-3.0-de")}}})
	}))
	t.Cleanup(web.Close)
	s.commons.api = web.URL + "/api"
	return fake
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
	steps = step("nothing")
	if err := s.findPictures(t.Context(), steps, files, nil); err != nil {
		t.Fatal(err)
	}
	if why := lacking(steps, files).why; len(why) != 1 || !strings.Contains(why[0], `"nothing"`) {
		t.Error("nobody says that there is no such picture", why)
	}
}

func newPictured(t *testing.T, library string) (*Server, *fakeCommons) {
	t.Helper()
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	fake := testCommons(t, s)
	request(s, "POST", "/api/new", `{"library":"`+library+`","title":"T","language":"de"}`)
	return s, fake
}

// busyFor is overloaded for every search that has the word.
func busyFor(word string) func(string) string {
	return func(search string) string {
		if strings.Contains(search, word) {
			return "busy"
		}
		return ""
	}
}

func TestPicturesTitleSearch(t *testing.T) {
	s, fake := newPictured(t, "H5P.Dialogcards 1.9")
	fake.answer = func(search string) string {
		switch {
		case strings.Contains(search, "filetype:"):
			return "busy"
		case strings.HasPrefix(search, `intitle:"`):
			return "document"
		}
		return ""
	}
	w := request(s, "POST", "/api/pictures/search", `{"words":"human \"heart\" intitle:diagram -cat"}`)
	var found struct{ Pictures []picture }
	json.Unmarshal(w.Body.Bytes(), &found)
	if len(found.Pictures) != 2 || found.Pictures[0].ID != "File:A.png" {
		t.Fatal(w.Body)
	}
	want := []string{`human "heart" intitle:diagram -cat filetype:bitmap|drawing`, `intitle:"human heart diagram"`, `intitle:human intitle:heart intitle:diagram`}
	if got := fake.asked(); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

func TestPicturesBusyOrOffline(t *testing.T) {
	s, fake := newPictured(t, "H5P.Dialogcards 1.9")
	search := func() string {
		t.Helper()
		var answer struct{ Reason string }
		w := request(s, "POST", "/api/pictures/search", `{"words":"cat"}`)
		json.Unmarshal(w.Body.Bytes(), &answer)
		if w.Code != 502 {
			t.Fatal(w.Code, w.Body)
		}
		return answer.Reason
	}
	fake.answer = func(string) string { return "busy" }
	if reason := search(); reason != "busy" || len(fake.asked()) != 2 {
		t.Error(reason, fake.asked())
	}
	fake.answer = func(string) string { return "hang" }
	s.commons.patience = 500 * time.Millisecond
	start := time.Now()
	if reason := search(); reason != "busy" || time.Since(start) > 2*time.Second {
		t.Error("a server that hangs", reason, time.Since(start))
	}
	gone := httptest.NewServer(nil)
	gone.Close()
	s.commons.api = gone.URL
	if reason := search(); reason != "offline" {
		t.Error("without a connection", reason)
	}
	// Loading a chosen picture tells the two apart as well.
	overloaded := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	t.Cleanup(overloaded.Close)
	for address, want := range map[string]string{overloaded.URL: "busy", gone.URL: "offline"} {
		s.commons.found["File:A.png"] = picture{large: address}
		if w := request(s, "POST", "/api/pictures/use", `{"id":"File:A.png"}`); !strings.Contains(w.Body.String(), `"reason":"`+want+`"`) {
			t.Error(want, w.Body)
		}
	}
}

// answers gives one answer after the other, the last one again and again.
type answers struct {
	list   []string
	inputs []string
}

func (*answers) Check(context.Context) error { return nil }
func (a *answers) Complete(_ context.Context, _, input string, _ map[string]any) (string, error) {
	a.inputs = append(a.inputs, input)
	return a.list[min(len(a.inputs), len(a.list))-1], nil
}

func steps(list ...string) string {
	var out []ai.Step
	for i := 0; i < len(list); i += 3 {
		out = append(out, ai.Step{Op: list[i], Path: list[i+1], Value: list[i+2]})
	}
	raw, _ := json.Marshal(map[string]any{"note": "Done", "steps": out})
	return string(raw)
}

func askForChange(t *testing.T, s *Server, client *answers) (missing string) {
	t.Helper()
	if s.assistant.client == nil {
		s.UseAI(memory{"claude": "x"}, nil)
		s.settings.AI = "claude"
	}
	s.assistant.client = func(string, string) (ai.Client, error) { return client, nil }
	w := request(s, "POST", "/api/ai/change", `{"task":"animals"}`)
	var result struct{ Missing string }
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	return result.Missing
}

const threeCards = `[{"image":{"search":"cat"},"description":"one"},{"image":{"search":"dog"},"description":"two"},{"image":{"search":"cow"},"description":"three"}]`

func TestOnePictureMissing(t *testing.T) {
	// The assistant may say the same again, give up or answer nonsense. The
	// two pictures stay in every case.
	for name, second := range map[string]string{"same": "", "gives up": steps(), "nonsense": "no", "leaves it out": steps("set", "cards", `[{"image":{"search":"cat"}},{"image":{"search":"cow"}}]`)} {
		t.Run(name, func(t *testing.T) {
			s, fake := newPictured(t, "H5P.MemoryGame 1.3")
			fake.answer = busyFor("dog")
			client := &answers{list: []string{steps("set", "cards", threeCards)}}
			if second != "" {
				client.list = append(client.list, second)
			}
			if missing := askForChange(t, s, client); missing != "busy" {
				t.Error("the user is not told:", missing)
			}
			content := string(s.pkg.Content())
			if strings.Count(content, `"path":"images/`) != 2 || strings.Contains(content, "search") || strings.Contains(content, h5p.Missing) || strings.Contains(content, "two") {
				t.Error(content)
			}
			if len(client.inputs) != 2 || !strings.Contains(client.inputs[1], `no picture for "dog"`) {
				t.Error("the assistant is not told", len(client.inputs))
			}
			dogs := 0
			for _, search := range fake.asked() {
				if strings.Contains(search, "dog") {
					dogs++
				}
			}
			if dogs != 2 { // the usual search and the one in titles, once
				t.Error(fake.asked())
			}
		})
	}
}

func TestPicturesAlwaysBusy(t *testing.T) {
	s, fake := newPictured(t, "H5P.Dialogcards 1.9")
	fake.answer = func(string) string { return "busy" }
	client := &answers{list: []string{steps("set", "dialogs", `[{"text":"<p>A</p>","answer":"<p>B</p>","image":{"search":"cat"}}]`)}}
	if missing := askForChange(t, s, client); missing != "busy" || !strings.Contains(string(s.pkg.Content()), "<p>A</p>") || strings.Contains(string(s.pkg.Content()), `"image"`) {
		t.Error(missing, string(s.pkg.Content()))
	}
	// The folder and other assistants keep the exercise too, and say what it lacks.
	libraries, _ := s.kinds(used{})
	lib := s.types[libraries["Dialogcards"]]
	pkg, missing, err := s.make(t.Context(), client, lib, ai.Choice{Title: "T", Language: "de"}, "cats", used{})
	if err != nil || missing != "busy" {
		t.Fatal(missing, err)
	}
	pkg.Close()
	call, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "create_exercise", "arguments": map[string]any{
		"type": "Dialogcards", "title": "T", "language": "de", "steps": []ai.Step{{Op: "set", Path: "dialogs", Value: `[{"text":"A","answer":"B","image":{"search":"cat"}}]`}}}}})
	var out bytes.Buffer
	if err := s.ServeTools(t.Context(), bytes.NewReader(append(call, '\n')), &out, t.TempDir()); err != nil || !strings.Contains(out.String(), "T.h5p") || !strings.Contains(out.String(), "Saved without these pictures") {
		t.Error(err, out.String())
	}
}

func TestOtherWordsForPicture(t *testing.T) {
	s, _ := newPictured(t, "H5P.MemoryGame 1.3")
	client := &answers{list: []string{
		steps("set", "cards", `[{"image":{"search":"cat"}},{"image":{"search":"nothing"}}]`),
		steps("set", "cards", `[{"image":{"search":"cat"}},{"image":{"search":"dog"}}]`),
	}}
	if missing := askForChange(t, s, client); missing != "" || strings.Count(string(s.pkg.Content()), `"path":"images/`) != 2 {
		t.Error(missing, string(s.pkg.Content()))
	}
	// Without other words the card is left out and the user hears of it.
	s, _ = newPictured(t, "H5P.MemoryGame 1.3")
	client = &answers{list: client.list[:1]}
	if missing := askForChange(t, s, client); missing != "missing" || strings.Count(string(s.pkg.Content()), `"path":"images/`) != 1 {
		t.Error(missing, string(s.pkg.Content()))
	}
}

func TestPictureStaysIfNewOneIsMissing(t *testing.T) {
	for name, step := range map[string][]string{
		"the picture": {"set", "cards/0/image", `{"search":"dog"}`},
		"a second":    {"set", "cards/0/match", `{"search":"dog"}`},
		"the card":    {"set", "cards/0", `{"image":{"search":"dog"}}`},
		"all cards":   {"set", "cards", `[{"image":{"search":"dog"}},{"image":{"search":"dog"}}]`},
	} {
		t.Run(name, func(t *testing.T) {
			s, fake := newPictured(t, "H5P.MemoryGame 1.3")
			fake.answer = busyFor("dog")
			askForChange(t, s, &answers{list: []string{steps("set", "cards", `[{"image":{"search":"cat"}},{"image":{"search":"cow"}}]`)}})
			before := string(s.pkg.Content())
			if missing := askForChange(t, s, &answers{list: []string{steps(step...)}}); missing != "busy" || string(s.pkg.Content()) != before {
				t.Error(missing, before, string(s.pkg.Content()))
			}
		})
	}
}

func TestPartsWithoutPicture(t *testing.T) {
	s, fake := newPictured(t, "H5P.ImageSlider 1.1")
	fake.answer = busyFor("dog")
	slide := func(words string) string {
		return `{"library":"H5P.ImageSlide 1.1","params":{"image":{"library":"H5P.Image 1.1","params":{"file":{"search":"` + words + `"},"alt":"` + words + `"}}}}`
	}
	askForChange(t, s, &answers{list: []string{steps("set", "imageSlides", "["+slide("cat")+","+slide("dog")+"]")}})
	if content := string(s.pkg.Content()); strings.Count(content, "H5P.ImageSlide ") != 1 || strings.Contains(content, "dog") {
		t.Error(content)
	}
}

func TestPagesWithoutPicture(t *testing.T) {
	image := `{"library":"H5P.Image 1.1","params":{"file":{"search":"dog"},"alt":"A dog"}}`
	text := `{"library":"H5P.AdvancedText 1.1","params":{"text":"<p>Stays</p>"}}`
	for library, step := range map[string][]string{
		"H5P.Column 1.22":             {"set", "content", `[{"content":` + image + `},{"content":` + text + `}]`},
		"H5P.CoursePresentation 1.27": {"set", "presentation/slides", `[{"elements":[{"action":` + image + `},{"action":` + text + `}]}]`},
	} {
		s, fake := newPictured(t, library)
		fake.answer = busyFor("dog")
		askForChange(t, s, &answers{list: []string{steps(step...)}})
		if content := string(s.pkg.Content()); !strings.Contains(content, "Stays") || strings.Contains(content, "H5P.Image ") {
			t.Error(library, content)
		}
	}
}

// cardsOf lists the entries of the exercise as "text=picture", where picture is
// the word of the earlier entry that had it.
func cardsOf(t *testing.T, s *Server, list, text, picture string, old map[string]string) (out []string) {
	t.Helper()
	var content map[string]any
	if err := json.Unmarshal(s.pkg.Content(), &content); err != nil {
		t.Fatal(err)
	}
	entries, _ := content[list].([]any)
	for _, entry := range entries {
		card, _ := entry.(map[string]any)
		file, _ := card[picture].(map[string]any)
		path, _ := file["path"].(string)
		name, ok := old[path]
		if !ok && path != "" {
			name = "new"
		}
		out = append(out, fmt.Sprint(card[text])+"="+name)
	}
	return out
}

func TestEntryStaysIfNewPictureIsMissing(t *testing.T) {
	card := func(words, text string) string {
		return `{"image":{"search":"` + words + `"},"description":"` + text + `"}`
	}
	list := func(cards ...string) []string { return []string{"set", "cards", "[" + strings.Join(cards, ",") + "]"} }
	for _, c := range []struct {
		name  string
		steps []string
		want  []string
	}{
		{"reviewer", list(card("cow", "Blanket"), card("pig", "Exit"), card("dog", "Extinguisher")),
			[]string{"Blanket=new", "Exit=new", "Extinguisher=A"}},
		{"reordered", list(card("cow", "Exit"), card("dog", "Extinguisher"), card("pig", "Blanket")),
			[]string{"Exit=new", "Extinguisher=A", "Blanket=new"}},
		{"new text", list(card("dog", "Red extinguisher"), card("cow", "Blanket"), card("pig", "Exit")),
			[]string{"Extinguisher=A", "Blanket=new", "Exit=new"}},
		{"other text", list(card("cow", "Blanket"), card("dog", "Hydrant"), card("pig", "Exit")),
			[]string{"Blanket=new", "Extinguisher=A", "Exit=new"}},
		{"removed and inserted", []string{"remove", "cards/0", "", "insert", "cards/0", card("dog", "Extinguisher")},
			[]string{"Extinguisher=A", "Blanket=B", "Exit=C"}},
		{"one removed on purpose", list(card("cow", "Blanket"), card("dog", "Extinguisher")),
			[]string{"Blanket=new", "Extinguisher=A"}},
		{"one removed, one renamed", list(card("cow", "Blanket"), card("dog", "Red extinguisher")),
			[]string{"Blanket=new", "Extinguisher=A"}},
		{"cannot tell which", list(card("cow", "Blanket"), card("dog", "Hydrant")),
			[]string{"Blanket=new", "Extinguisher=A", "Exit=C"}},
		{"a new one", list(card("cow", "Extinguisher"), card("cow", "Blanket"), card("pig", "Exit"), card("dog", "Hydrant")),
			[]string{"Extinguisher=new", "Blanket=new", "Exit=new"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, fake := newPictured(t, "H5P.MemoryGame 1.3")
			fake.answer = busyFor("dog")
			askForChange(t, s, &answers{list: []string{steps(list(card("cat", "Extinguisher"), card("cat two", "Blanket"), card("cat three", "Exit"))...)}})
			old := map[string]string{}
			var content struct {
				Cards []struct{ Image struct{ Path string } }
			}
			json.Unmarshal(s.pkg.Content(), &content)
			for i, card := range content.Cards {
				old[card.Image.Path] = string(rune('A' + i))
			}
			if missing := askForChange(t, s, &answers{list: []string{steps(c.steps...)}}); missing != "busy" {
				t.Error("the user is not told:", missing)
			}
			if got := cardsOf(t, s, "cards", "description", "image", old); !slices.Equal(got, c.want) {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

// Every list whose entries have a picture keeps the old one.
func TestEveryListKeepsOldPicture(t *testing.T) {
	part := func(library, params string) string { return `{"library":"` + library + `","params":` + params + `}` }
	heading := part("H5P.AdvancedText 1.1", `{"text":"<p>Stays</p>"}`)
	for _, c := range []struct {
		library, path string
		entry         func(words, text string) string
	}{
		{"H5P.ImagePair 1.4", "cards", func(w, text string) string {
			return `{"image":{"search":"` + w + `"},"imageAlt":"` + text + `","match":{"search":"match ` + text + `"}}`
		}},
		{"H5P.ImageSequencing 1.1", "sequenceImages", func(w, text string) string {
			return `{"image":{"search":"` + w + `"},"imageDescription":"` + text + `"}`
		}},
		{"H5P.Dialogcards 1.9", "dialogs", func(w, text string) string {
			return `{"text":"` + text + `","answer":"` + text + ` back","image":{"search":"` + w + `"}}`
		}},
		{"H5P.ImageSlider 1.1", "imageSlides", func(w, text string) string {
			return part("H5P.ImageSlide 1.1", `{"image":`+part("H5P.Image 1.1", `{"file":{"search":"`+w+`"},"alt":"`+text+`"}`)+`}`)
		}},
		{"H5P.Agamotto 1.6", "items", func(w, text string) string {
			return `{"image":` + part("H5P.Image 1.1", `{"file":{"search":"`+w+`"},"alt":"`+text+`"}`) + `,"description":"` + text + `"}`
		}},
		{"H5P.Column 1.22", "content", func(w, text string) string {
			return `{"content":` + part("H5P.Image 1.1", `{"file":{"search":"`+w+`"},"alt":"`+text+`"}`) + `}`
		}},
		{"H5P.CoursePresentation 1.27", "presentation/slides", func(w, text string) string {
			return `{"elements":[{"action":` + heading + `},{"action":` + part("H5P.Image 1.1", `{"file":{"search":"`+w+`"},"alt":"`+text+`"}`) + `}]}`
		}},
	} {
		t.Run(c.library, func(t *testing.T) {
			s, fake := newPictured(t, c.library)
			fake.answer = busyFor("dog")
			set := func(entries ...string) *answers {
				return &answers{list: []string{steps("set", c.path, "["+strings.Join(entries, ",")+"]")}}
			}
			askForChange(t, s, set(c.entry("cat", "one"), c.entry("cat two", "two"), c.entry("cat three", "three")))
			paths := regexp.MustCompile(`images/[^"]+`)
			before := paths.FindAllString(string(s.pkg.Content()), -1)
			// Reordered, two with a new picture that works, one without.
			askForChange(t, s, set(c.entry("cow", "two"), c.entry("pig", "three"), c.entry("dog", "one")))
			content := string(s.pkg.Content())
			after := paths.FindAllString(content, -1)
			// The entry "one" comes last now and has the picture that it had.
			last := len(after) - len(after)/3
			if len(before) == 0 || len(after) != len(before) || strings.Contains(content, h5p.Missing) || !slices.Contains(after[last:], before[0]) || slices.Contains(after[:last], before[0]) {
				t.Error(before, after, content)
			}
		})
	}
}

// The copyright of a picture has public domain only as a license with versions,
// see copyrightSemantics. The H5P editor cannot show anything else.
func TestLicenseCodesFitH5P(t *testing.T) {
	var form struct {
		Fields []struct {
			Name    string
			Options []struct {
				Value    string
				Versions []struct{ Value string }
			}
		}
	}
	if err := json.Unmarshal(semantics.Copyright, &form); err != nil {
		t.Fatal(err)
	}
	known := map[[2]string]bool{}
	for _, field := range form.Fields {
		for _, option := range field.Options {
			for _, version := range option.Versions {
				known[[2]string{option.Value, version.Value}] = true
			}
		}
	}
	for name, want := range map[string][2]string{
		"cc0": {"PD", "CC0 1.0"}, "CC-Zero": {"PD", "CC0 1.0"}, "pd": {"PD", "CC PDM"}, "pd-old-100": {"PD", "CC PDM"}, "cc-by-4.0": {"CC BY", "4.0"},
	} {
		code, version := licenseCode(name)
		if got := [2]string{code, version}; got != want || !known[got] {
			t.Errorf("%s is stored as %q", name, got)
		}
	}
}
