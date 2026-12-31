package app

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

type object = map[string]any

// sources are a finished exercise of each type that can be turned.
var sources = map[string]string{
	"Blanks": `{
		"media": {"type": {"library": "H5P.Image 1.1", "params": {"file": {"path": "images/a.png", "mime": "image/png"}, "alt": "A map"}, "subContentId": "1", "metadata": {"license": "U", "contentType": "Image"}}, "disableImageZooming": true},
		"text": "<p>Fill in <strong>all</strong> gaps.</p>\n",
		"questions": ["<p>Oslo is in *Norway: north &amp; cold*.</p>\n<p>\\(a &lt; b\\) &amp; R&amp;D, it&#39;s *Tom's*&nbsp;*&lt;b&gt;*.</p>\n", "Plain *one*"],
		"overallFeedback": [{"from": 0, "to": 50, "feedback": "Try @score of @total"}, {"from": 51, "to": 100, "feedback": "Good"}],
		"behaviour": {"enableRetry": false, "enableSolutionsButton": false, "autoCheck": true, "caseSensitive": false},
		"checkAnswer": "Look", "showSolutions": "Tell me"}`,
	"DragText": `{
		"media": {"type": {"library": "H5P.Image 1.1", "params": {"file": {"path": "images/a.png", "mime": "image/png"}, "alt": "A map"}, "subContentId": "1", "metadata": {"license": "U", "contentType": "Image"}}},
		"taskDescription": "<p>Drag <em>each</em> word.</p>\n",
		"textField": "Oslo is in *Norway:north*.\n\n\\(a &lt; b\\) & R&D, *Tom&#039;s*\n",
		"distractors": "",
		"overallFeedback": [{"from": 0, "to": 100, "feedback": "Good"}],
		"behaviour": {"enableRetry": false, "enableSolutionsButton": true, "instantFeedback": true},
		"tryAgain": "Once more", "showSolution": "Tell me"}`,
	"SingleChoiceSet": `{
		"choices": [
			{"subContentId": "1", "question": "<p>Capital of <strong>Norway</strong>?</p>\n", "answers": ["<p>Oslo</p>\n", "<p>Bergen / Voss</p>\n", "<p>\\(a*b\\)</p>\n"]},
			{"question": "<p>2 + 2</p>", "answers": ["4", "5"]}],
		"overallFeedback": [{"from": 0, "to": 100, "feedback": "Done"}],
		"behaviour": {"autoContinue": true, "enableRetry": false, "enableSolutionsButton": false, "passPercentage": 80, "soundEffectsEnabled": false}}`,
	"Dialogcards": `{
		"title": "",
		"description": "<p style=\"text-align: center;\">Animals &amp; more</p>\n",
		"dialogs": [
			{"text": "<p style=\"text-align: center;\">The dog &lt;b&gt; &amp;amp; \"co\"</p>\n", "answer": "<p style=\"text-align:center\">km/h &amp; R&amp;D&nbsp;x&nbsp;</p>\n",
				"image": {"path": "images/a.png", "mime": "image/png", "copyright": {"license": "CC BY", "author": "Bo"}}, "imageAltText": "A &quot;dog&quot;",
				"tips": {"front": "It barks &amp; runs", "back": ""}, "audio": []},
			{"text": "<p>cat</p>", "answer": "die Katze", "tips": {"front": "<p> </p>"}},
			{"text": "<p style=\"text-align: center;\"></p>", "answer": "<p style=\"text-align: center;\"></p>", "tips": {}}],
		"behaviour": {"enableRetry": true, "disableBackwardsNavigation": false, "scaleTextNotCard": false, "randomCards": true, "maxProficiency": 7, "quickProgression": true},
		"mode": "normal", "next": "Go on", "prev": "Go back", "answer": "Turn", "progressText": "@card / @total"}`,
	"Flashcards": `{
		"description": "Animals &amp; &lt;co&gt;",
		"cards": [
			{"text": "R&amp;D &lt;b&gt; \"x\" &amp;copy;", "answer": "km\\/h", "tip": "<p>Speed &amp;amp; &lt;more&gt;</p>\n",
				"image": {"path": "images/a.png", "mime": "image/png", "copyright": {"license": "CC BY", "author": "Bo"}}, "imageAltText": "A &quot;dog&quot;"},
			{"text": "Cat", "answer": " Katze "}],
		"randomCards": true, "caseSensitive": false, "showSolutionsRequiresInput": false, "next": "Go on", "previous": "Go back", "progressText": "@card / @total"}`,
}

var targets = map[string]string{"Blanks": "DragText", "DragText": "Blanks", "SingleChoiceSet": "QuestionSet", "Dialogcards": "Flashcards", "Flashcards": "Dialogcards"}

// about is all that h5p.json can say about an exercise, besides the title and
// the language.
const about = `{"a11yTitle":"Read me","license":"CC BY-SA","licenseVersion":"4.0","licenseExtras":"Ask us","yearFrom":2001,"yearTo":2002,
	"source":"https://example.org/a","authors":[{"name":"Ann","role":"Author"}],"changes":[{"date":"01-02-24 10:00:00","author":"Bo","log":"Shorter"}],"authorComments":"Check again"}`

// sameAbout reports whether the metadata says the same as about.
func sameAbout(t *testing.T, where string, metadata any) {
	t.Helper()
	var want object
	json.Unmarshal([]byte(about), &want)
	got, _ := metadata.(object)
	for name, value := range want {
		wanted, _ := json.Marshal(value)
		if raw, _ := json.Marshal(got[name]); !bytes.Equal(raw, wanted) {
			t.Errorf("%s: %s is %s, want %s", where, name, raw, wanted)
		}
	}
}

func answered[T any](t *testing.T, s *Server, method, url, body string) T {
	t.Helper()
	w := request(s, method, url, body)
	var value T
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &value) != nil {
		t.Fatalf("%s: %d %s", url, w.Code, w.Body)
	}
	return value
}

type turnState struct {
	Library string
	Content object
	Turns   []string
}

func library(s *Server, name string) string {
	for _, lib := range s.types.Newest() {
		if lib.MachineName == "H5P."+name {
			return lib.String()
		}
	}
	return ""
}

// opensExercise saves an exercise of the kind with the changes, and opens it.
func opensExercise(t *testing.T, kind string, change func(object)) (*Server, string, turnState) {
	t.Helper()
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	answered[turnState](t, s, "POST", "/api/new", `{"library":"`+library(s, kind)+`","title":"T","language":"en"}`)
	var content, values object
	json.Unmarshal(s.pkg.Content(), &content)
	if err := json.Unmarshal([]byte(sources[kind]), &values); err != nil {
		t.Fatal(err)
	}
	maps.Copy(content, values)
	if change != nil {
		change(content)
	}
	if err := s.pkg.AddMedia("images/a.png", []byte("picture")); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(content)
	if err := s.pkg.SetContent(raw); err != nil {
		t.Fatal(err)
	}
	if err := s.pkg.SetMetadata([]byte(about)); err != nil {
		t.Fatal(err)
	}
	if err := s.pkg.AddLibraries(s.types); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "source.h5p")
	if err := s.pkg.Save(file); err != nil {
		t.Fatal(err)
	}
	if err := s.Open(file); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.pkg.Close() })
	return s, file, answered[turnState](t, s, "GET", "/api/state", "")
}

func turned(t *testing.T, kind string, change func(object)) (*Server, turnState) {
	t.Helper()
	s, file, state := opensExercise(t, kind, change)
	to := targets[kind]
	if !slices.Contains(state.Turns, to) {
		t.Fatal("not offered", state.Turns)
	}
	before, _ := os.ReadFile(file)
	state = answered[turnState](t, s, "POST", "/api/new", `{"library":"`+library(s, to)+`","title":"T","language":"en","turn":true}`)
	target := filepath.Join(t.TempDir(), "turned.h5p")
	if err := s.pkg.Save(target); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(file); !bytes.Equal(before, after) {
		t.Error("the saved file has changed")
	}
	if kind != "SingleChoiceSet" && entry(t, target, "content/images/a.png") != "picture" {
		t.Error("the picture is missing")
	}
	manifest := entry(t, target, "h5p.json")
	var written object
	json.Unmarshal([]byte(manifest), &written)
	sameAbout(t, "h5p.json", written)
	return s, state
}

// same compares a value of the content with JSON.
func same(t *testing.T, value any, want string) {
	t.Helper()
	var expected any
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(value)
	wanted, _ := json.Marshal(expected)
	if !bytes.Equal(got, wanted) {
		t.Errorf("got  %s\nwant %s", got, wanted)
	}
}

func sourceValue(kind, name string) string {
	var values map[string]json.RawMessage
	json.Unmarshal([]byte(sources[kind]), &values)
	return string(values[name])
}

func TestBlanksIntoDragText(t *testing.T) {
	_, state := turned(t, "Blanks", nil)
	c := state.Content
	same(t, c["textField"], `"Oslo is in *Norway: north & cold*.\n\\(a &lt; b\\) & R&D, it's *Tom's*`+"\u00a0"+`*&lt;b&gt;*.\nPlain *one*"`)
	same(t, c["taskDescription"], sourceValue("Blanks", "text"))
	same(t, c["media"], sourceValue("Blanks", "media"))
	same(t, c["overallFeedback"], sourceValue("Blanks", "overallFeedback"))
	same(t, c["behaviour"], `{"enableRetry":false,"enableSolutionsButton":false,"enableCheckButton":true,"instantFeedback":true}`)
	same(t, []any{c["checkAnswer"], c["showSolution"], c["tryAgain"]}, `["Look","Tell me","Retry"]`)
}

func TestDragTextIntoBlanks(t *testing.T) {
	_, state := turned(t, "DragText", nil)
	c := state.Content
	same(t, c["questions"], `["<p>Oslo is in *Norway:north*.</p>\n","<p>&nbsp;</p>\n<p>\\(a &lt; b\\) &amp; R&amp;D, *Tom's*</p>\n"]`)
	same(t, c["text"], sourceValue("DragText", "taskDescription"))
	same(t, c["media"], sourceValue("DragText", "media"))
	same(t, c["overallFeedback"], sourceValue("DragText", "overallFeedback"))
	behaviour := c["behaviour"].(object)
	same(t, []any{behaviour["enableRetry"], behaviour["enableSolutionsButton"], behaviour["autoCheck"], behaviour["caseSensitive"]}, `[false,true,true,true]`)
	same(t, []any{c["tryAgain"], c["showSolutions"], c["checkAnswer"]}, `["Once more","Tell me","Check"]`)
}

func TestSingleChoiceSetIntoQuestionSet(t *testing.T) {
	s, state := turned(t, "SingleChoiceSet", nil)
	c := state.Content
	for _, question := range c["questions"].([]any) {
		metadata := question.(object)["metadata"]
		sameAbout(t, "question", metadata)
		same(t, metadata.(object)["title"], `"Multiple Choice"`)
	}
	questions := c["questions"].([]any)
	if len(questions) != 2 {
		t.Fatal(questions)
	}
	first := questions[0].(object)
	params := first["params"].(object)
	same(t, first["library"], `"`+library(s, "MultiChoice")+`"`)
	same(t, params["question"], `"<p>Capital of <strong>Norway</strong>?</p>\n"`)
	var answers []string
	for _, answer := range params["answers"].([]any) {
		a := answer.(object)
		raw, _ := json.Marshal([]any{a["correct"], a["text"]})
		answers = append(answers, string(raw))
	}
	same(t, answers, `["[true,\"\\u003cp\\u003eOslo\\u003c/p\\u003e\\n\"]","[false,\"\\u003cp\\u003eBergen / Voss\\u003c/p\\u003e\\n\"]","[false,\"\\u003cp\\u003e\\\\(a*b\\\\)\\u003c/p\\u003e\\n\"]"]`)
	behaviour := params["behaviour"].(object)
	same(t, []any{behaviour["type"], behaviour["singlePoint"], behaviour["randomAnswers"], behaviour["enableRetry"], behaviour["enableSolutionsButton"]}, `["single",true,true,false,false]`)
	same(t, c["passPercentage"], `80`)
	end := c["endGame"].(object)
	same(t, []any{end["showRetryButton"], end["showSolutionButton"], end["overallFeedback"]}, `[false,false,`+sourceValue("SingleChoiceSet", "overallFeedback")+`]`)
}

func TestDialogcardsIntoFlashcards(t *testing.T) {
	_, state := turned(t, "Dialogcards", nil)
	c := state.Content
	cards, _ := json.Marshal(c["cards"])
	same(t, json.RawMessage(cards), `[
		{"text": "The dog &lt;b&gt; &amp;amp; &quot;co&quot;", "answer": "km\\/h & R&D x", "tip": "<p>It barks &amp; runs</p>\n",
			"image": {"path": "images/a.png", "mime": "image/png", "copyright": {"license": "CC BY", "author": "Bo"}}, "imageAltText": "A &quot;dog&quot;"},
		{"text": "cat", "answer": "die Katze", "tip": ""},
		{"tip": ""}]`)
	same(t, []any{c["description"], c["randomCards"], c["caseSensitive"]}, `["Animals & more",true,false]`)
	same(t, []any{c["next"], c["previous"], c["progressText"], c["checkAnswerText"]}, `["Go on","Go back","@card / @total","Check"]`)
}

func TestDialogcardsHeadingIntoFlashcards(t *testing.T) {
	_, state := turned(t, "Dialogcards", func(c object) { c["title"], c["description"] = "<p>1 &lt; 2 &amp;copy;</p>\n", "" })
	same(t, state.Content["description"], `"1 &lt; 2 &amp;copy;"`)
}

func TestFlashcardsIntoDialogcards(t *testing.T) {
	_, state := turned(t, "Flashcards", nil)
	c := state.Content
	same(t, c["dialogs"], `[
		{"text": "<p style=\"text-align: center;\">R&amp;D &lt;b&gt; \"x\" &amp;copy;</p>\n", "answer": "<p style=\"text-align: center;\">km/h</p>\n", "tips": {"front": "Speed &amp;amp; &lt;more&gt;"},
			"image": {"path": "images/a.png", "mime": "image/png", "copyright": {"license": "CC BY", "author": "Bo"}}, "imageAltText": "A &quot;dog&quot;"},
		{"text": "<p style=\"text-align: center;\">Cat</p>\n", "answer": "<p style=\"text-align: center;\">Katze</p>\n", "tips": {}}]`)
	same(t, c["description"], `"<p>Animals &amp; &lt;co&gt;</p>\n"`)
	same(t, c["behaviour"].(object)["randomCards"], `true`)
	same(t, []any{c["mode"], c["next"], c["prev"], c["progressText"], c["answer"]}, `["normal","Go on","Go back","@card / @total","Turn"]`)
}

// What the other type cannot keep is not offered.
func TestNotTurnedWithLoss(t *testing.T) {
	set := func(name string, value any) func(object) { return func(c object) { c[name] = value } }
	sentence := func(html string) func(object) { return set("questions", []any{html}) }
	text := func(value string) func(object) { return set("textField", value) }
	behaviour := func(name string) func(object) {
		return func(c object) { c["behaviour"].(object)[name] = true }
	}
	card := func(list, name string, value any) func(object) {
		return func(c object) { c[list].([]any)[0].(object)[name] = value }
	}
	setting := func(name string, value any) func(object) {
		return func(c object) { c["behaviour"].(object)[name] = value }
	}
	choice := func(name string, value any) func(object) {
		return func(c object) { c["choices"].([]any)[0].(object)[name] = value }
	}
	for kind, changes := range map[string]map[string]func(object){
		"Blanks": {
			"alternatives":      sentence("<p>*a/b*</p>"),
			"formatting":        sentence("<p><strong>x</strong> *a*</p>"),
			"alignment":         sentence(`<p style="text-align:center">*a*</p>`),
			"text after":        sentence("<p>*a*</p> and more"),
			"a star":            sentence("<p>2 * 3 = *6*</p>"),
			"an encoded star":   sentence("<p>&#42; *6*</p>"),
			"formula in gap":    sentence(`<p>*\(x\)*</p>`),
			"gap in formula":    sentence(`<p>\(x = *5*\)</p>`),
			"formula in tip":    sentence(`<p>*a:\(x\)*</p>`),
			"entity as text":    sentence("<p>&amp;copy; *a*</p>"),
			"no gap":            sentence("<p>nothing</p>"),
			"case":              sentence("<p>*The* *the*</p>"),
			"separate lines":    behaviour("separateLines"),
			"confirmation":      behaviour("confirmCheckDialog"),
			"retry if right":    behaviour("allowRetryIfCorrect"),
			"own message":       set("notFilledOut", "Not yet!"),
			"own dialog":        set("confirmCheck", object{"header": "Sure?"}),
			"unknown setting":   set("extra", "value"),
			"unknown behaviour": behaviour("extra"),
		},
		"DragText": {
			"distractors":     set("distractors", "*Sweden*"),
			"slash":           text("*km/h*"),
			"right feedback":  text(`*a\+Yes*`),
			"wrong feedback":  text(`*a\-No*`),
			"a tag":           text("<strong>x</strong> *a*"),
			"a star":          text("2 * 3 = *6*"),
			"gap over lines":  text("*New\nYork*"),
			"double space":    text("*New  York*"),
			"hard space":      text("*New&nbsp;York*"),
			"empty tip":       text("*a:*"),
			"no gap":          text("nothing"),
			"own message":     set("correctText", "Well done"),
			"unknown setting": set("extra", "value"),
		},
		"Dialogcards": {
			"audio":            card("dialogs", "audio", []any{object{"path": "audios/a.mp3", "mime": "audio/mpeg"}}),
			"tip on the back":  card("dialogs", "tips", object{"back": "Woof"}),
			"formatted tip":    card("dialogs", "tips", object{"front": "<em>x</em>"}),
			"bold":             card("dialogs", "text", "<p><strong>dog</strong></p>"),
			"code":             card("dialogs", "answer", "<p><code>x</code></p>"),
			"aligned right":    card("dialogs", "text", `<p style="text-align: right;">dog</p>`),
			"two lines":        card("dialogs", "text", "<p>a<br>b</p>"),
			"two paragraphs":   card("dialogs", "answer", "<p>a</p><p>b</p>"),
			"formula answer":   card("dialogs", "answer", `<p>\(x^2\)</p>`),
			"escaped slash":    card("dialogs", "answer", `<p>a\/b</p>`),
			"no answer":        card("dialogs", "answer", ""),
			"unknown in card":  card("dialogs", "extra", "value"),
			"two headings":     set("title", "<p>Animals</p>"),
			"formatted title":  set("title", "<p><em>Animals</em></p>"),
			"repetition":       set("mode", "repetition"),
			"no retry":         setting("enableRetry", false),
			"forward only":     setting("disableBackwardsNavigation", true),
			"scaled text":      setting("scaleTextNotCard", true),
			"unknown behavior": setting("extra", true),
			"own turn button":  set("answer", "Flip it"),
			"own tip label":    set("tipButtonLabel", "Help"),
			"own dialog":       set("confirmStartingOver", object{"header": "Sure?"}),
			"unknown setting":  set("extra", "value"),
		},
		"Flashcards": {
			"alternatives":    card("cards", "answer", "colour/color"),
			"hidden slash":    card("cards", "answer", "colour&#47;color"),
			"case sensitive":  set("caseSensitive", true),
			"tag in text":     card("cards", "text", "<b>x</b>"),
			"tag in answer":   card("cards", "answer", "<p>x</p>"),
			"formatted tip":   card("cards", "tip", "<p><strong>x</strong></p>"),
			"long tip":        card("cards", "tip", "<p>a</p><p>b</p>"),
			"unknown in card": card("cards", "extra", "value"),
			"own check":       set("checkAnswerText", "Try"),
			"own feedback":    set("correctAnswerText", "Yes!"),
			"unknown setting": set("extra", "value"),
		},
		"SingleChoiceSet": {
			"one answer":      choice("answers", []any{"a"}),
			"empty answer":    choice("answers", []any{"a", "<p>&nbsp;</p>"}),
			"no question":     choice("question", ""),
			"unknown in item": choice("extra", "value"),
			"own message":     set("l10n", object{"correctText": "Well done"}),
		},
	} {
		// As it is, it is offered. Each change alone takes that away.
		if _, _, state := opensExercise(t, kind, nil); !slices.Contains(state.Turns, targets[kind]) {
			t.Fatal(kind, "not offered", state.Turns)
		}
		for name, change := range changes {
			t.Run(kind+" "+name, func(t *testing.T) {
				s, _, state := opensExercise(t, kind, change)
				to := targets[kind]
				if slices.Contains(state.Turns, to) {
					t.Fatal("offered")
				}
				w := request(s, "POST", "/api/new", `{"library":"`+library(s, to)+`","title":"T","language":"en","turn":true}`)
				if w.Code == 200 || s.mainLibrary().MachineName != "H5P."+kind {
					t.Error("turned", w.Code)
				}
			})
		}
	}
}

// Exercises as the program makes them, in another language, can be turned: their
// labels and settings are all known. New cards can be turned right away, and
// with what the simple editor adds.
func TestNewExercisesCanBeTurned(t *testing.T) {
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	const side = `<p style=\"text-align:center;\">`
	for kind, edit := range map[string]string{
		"Blanks":          `[{"path":["questions"],"value":["<p>*a*</p>\n"]}]`,
		"DragText":        `[{"path":["textField"],"value":"*a*"}]`,
		"SingleChoiceSet": `[{"path":["choices"],"value":[{"question":"<p>q</p>\n","answers":["<p>a</p>\n","<p>b</p>\n"]}]}]`,
		"Dialogcards": `[{"path":["description"],"value":"<p>Animals</p>\n"},{"path":["dialogs"],"value":[{"text":"` + side + `dog</p>\n","answer":"` + side + `Hund</p>\n","tips":{"front":"barks"},
			"image":{"path":"images/a.png","mime":"image/png","width":2,"height":2,"copyright":{"license":"U"}},"imageAltText":"A dog"}]}]`,
		"Flashcards": `[{"path":["description"],"value":"Animals"},{"path":["cards"],"value":[{"text":"dog","answer":"Hund","tip":"<p><br></p>\n",
			"image":{"path":"images/a.png","mime":"image/png","width":2,"height":2,"copyright":{"license":"U"}},"imageAltText":"A dog"}]}]`,
	} {
		for _, language := range []string{"en", "de", "fr", "uk"} {
			state := answered[turnState](t, s, "POST", "/api/new", `{"library":"`+library(s, kind)+`","title":"T","language":"`+language+`"}`)
			if strings.HasSuffix(kind, "cards") && !slices.Contains(state.Turns, targets[kind]) {
				t.Error(kind, language, "not offered when new", state.Turns)
			}
			if state := answered[turnState](t, s, "POST", "/api/edits", edit); !slices.Contains(state.Turns, targets[kind]) {
				t.Error(kind, language, "not offered", state.Turns)
			}
		}
	}
}
