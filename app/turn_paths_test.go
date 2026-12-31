package app

// Every way to turn an exercise into another type, clicked in the real page:
// what the new exercise says about authors and license, and that the content
// arrives. Skipped without Chromium, see richtext_test.go.

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

func TestTurningInThePage(t *testing.T) {
	part := func(s *Server, kind string, params object) object {
		return object{"library": library(s, kind), "params": params, "subContentId": "11111111-1111-4111-8111-111111111111",
			"metadata": object{"contentType": kind, "license": "U", "title": "Inner"}}
	}
	for name, path := range map[string]struct {
		from, to, button string
		// where the old content is in the new one, and what must be there
		content, part func(object) any
		want          string
	}{
		"MultiChoice into a quiz": {from: "MultiChoice", to: "QuestionSet", button: "Quiz",
			part:    func(c object) any { return c["questions"].([]any)[0] },
			content: func(p object) any { return p["question"] }, want: `"<p>Which one?</p>\n"`},
		"Dialogcards onto a page": {from: "Dialogcards", to: "Column", button: "Page",
			part:    func(c object) any { return c["content"].([]any)[0].(object)["content"] },
			content: func(p object) any { return p["dialogs"].([]any)[1].(object)["answer"] }, want: `"die Katze"`},
		"Column into a book": {from: "Column", to: "InteractiveBook", button: "Interactive book",
			part:    func(c object) any { return c["chapters"].([]any)[0] },
			content: func(p object) any { return p["content"].([]any)[0].(object)["content"].(object)["params"] }, want: `{"text":"<p>Hello</p>\n"}`},
		"Dialogcards into Flashcards": {from: "Dialogcards", to: "Flashcards", button: "Flashcards",
			content: func(c object) any { return c["cards"].([]any)[1] }, want: `{"answer":"die Katze","text":"cat","tip":""}`},
		"Flashcards into Dialogcards": {from: "Flashcards", to: "Dialogcards", button: "Dialog cards",
			content: func(c object) any { return c["dialogs"].([]any)[1].(object)["answer"] }, want: `"<p style=\"text-align: center;\">Katze</p>\n"`},
		"Blanks into DragText": {from: "Blanks", to: "DragText", button: "Drag the words",
			content: func(c object) any { return c["taskDescription"] }, want: `"<p>Fill in <strong>all</strong> gaps.</p>\n"`},
		"DragText into Blanks": {from: "DragText", to: "Blanks", button: "Fill in the blanks",
			content: func(c object) any { return c["text"] }, want: `"<p>Drag <em>each</em> word.</p>\n"`},
		"SingleChoiceSet into a quiz": {from: "SingleChoiceSet", to: "QuestionSet", button: "Quiz",
			part:    func(c object) any { return c["questions"].([]any)[1] },
			content: func(p object) any { return p["question"] }, want: `"<p>2 + 2</p>"`},
	} {
		t.Run(name, func(t *testing.T) {
			b := startBrowser(t)
			switch path.from {
			case "MultiChoice":
				sources[path.from] = `{"question": "<p>Which one?</p>\n", "answers": [{"text": "<div>a</div>", "correct": true}]}`
			case "Column":
				sources[path.from] = `{}`
			}
			var change func(object)
			if path.from == "Column" {
				types, err := New(h5passets.Files, h5passets.ContentTypes)
				if err != nil {
					t.Fatal(err)
				}
				change = func(c object) {
					c["content"] = []any{object{"useSeparator": "auto", "content": part(types, "AdvancedText", object{"text": "<p>Hello</p>\n"})}}
				}
			}
			s, file, _ := opensExercise(t, path.from, change)
			before, _ := os.ReadFile(file)
			server := httptest.NewServer(s)
			t.Cleanup(server.Close)
			var target struct{ TargetID, SessionID string }
			json.Unmarshal(b.send("Target.createTarget", map[string]any{"url": server.URL}), &target)
			json.Unmarshal(b.send("Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}), &target)
			b.session = target.SessionID
			b.wait(`document.readyState === 'complete' && typeof state === 'object' && !!state.open`)
			const link = `[...document.querySelectorAll('button')].find((one) => one.textContent === t.paths.turn)`
			b.wait(`!!` + link)
			b.eval(link + `.click()`)
			b.eval(`[...document.querySelectorAll('dialog.turns .kinds button')].find((one) => one.textContent === ` + quoted(path.button) + `).click()`)
			b.wait(`queue.then(() => state.library.startsWith('H5P.` + path.to + ` '))`)

			saved := filepath.Join(t.TempDir(), "turned.h5p")
			s.mu.Lock()
			err := s.pkg.Save(saved)
			s.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			if after, _ := os.ReadFile(file); !bytes.Equal(before, after) {
				t.Error("the saved file has changed")
			}
			var manifest, content object
			json.Unmarshal([]byte(entry(t, saved, "h5p.json")), &manifest)
			json.Unmarshal([]byte(entry(t, saved, "content/content.json")), &content)
			sameAbout(t, "h5p.json", manifest)
			same(t, manifest["title"], `"T"`)
			if path.part != nil {
				found := path.part(content).(object)
				sameAbout(t, "part", found["metadata"])
				content = found["params"].(object)
			}
			same(t, path.content(content), path.want)
		})
	}
}
