package h5p

// Turning an exercise into a type that stores it in another way. It is only
// done if nothing gets lost: everything in the content has to be taken over, so
// whatever is not known here keeps the exercise as it is.

import (
	"encoding/json"
	"html"
	"regexp"
	"slices"
	"strings"
)

var turnings = map[string]string{
	"H5P.Blanks":          "H5P.DragText",
	"H5P.DragText":        "H5P.Blanks",
	"H5P.SingleChoiceSet": "H5P.QuestionSet",
	"H5P.Dialogcards":     "H5P.Flashcards",
	"H5P.Flashcards":      "H5P.Dialogcards",
}

// TurnsTo returns the type that Turn can make from the type, or "".
func TurnsTo(machine string) string { return turnings[machine] }

// Turn returns the content of a new exercise of type to with everything from
// content, which has the type from. It reports false if something would get
// lost or change its meaning. metadata is that of the exercise, for the parts of
// the new one. all are the types that come with the program.
func Turn(content []byte, metadata map[string]json.RawMessage, from, to *Library, language string, all Libraries) (json.RawMessage, bool) {
	if turnings[from.MachineName] != to.MachineName {
		return nil, false
	}
	defaults, err := to.Defaults(language)
	if err != nil {
		return nil, false
	}
	t := turning{from: from, to: to, all: all, language: language, metadata: metadata}
	if json.Unmarshal(content, &t.source) != nil || json.Unmarshal(defaults, &t.target) != nil {
		return nil, false
	}
	var ok bool
	switch from.MachineName {
	case "H5P.Blanks":
		ok = t.blanksToDragText()
	case "H5P.DragText":
		ok = t.dragTextToBlanks()
	case "H5P.Dialogcards":
		ok = t.dialogCardsToFlashcards()
	case "H5P.Flashcards":
		ok = t.flashcardsToDialogCards()
	default:
		ok = t.singleChoiceToQuiz()
	}
	// Anything that is still there would get lost.
	if !ok || !allEmpty(t.source) {
		return nil, false
	}
	result, err := encode(t.target)
	return result, err == nil
}

type turning struct {
	from, to *Library
	all      Libraries
	language string
	metadata map[string]json.RawMessage
	source   object_ // what is not taken over yet
	target   object_
}

type object_ = map[string]json.RawMessage

// take removes a value from o and reads it into a T. A missing value is not an
// error, it leaves fallback.
func take[T any](o object_, name string, fallback T) (T, bool) {
	raw, found := o[name]
	if !found {
		return fallback, true
	}
	delete(o, name)
	value := fallback
	return value, json.Unmarshal(raw, &value) == nil
}

// move takes a value over as it is.
func move(from object_, name string, to object_, as string) {
	if raw, found := from[name]; found {
		to[as] = raw
		delete(from, name)
	}
}

func put(o object_, name string, value any) {
	o[name], _ = encode(value) // only texts, numbers, lists and objects of them
}

func allEmpty(o object_) bool {
	for _, raw := range o {
		switch string(raw) {
		case `null`, `""`, `[]`, `{}`:
		default:
			return false
		}
	}
	return true
}

// media takes over the picture, video or recording above the task.
func (t *turning) media() bool {
	var media struct {
		Type struct {
			Library string `json:"library"`
		} `json:"type"`
	}
	raw, found := t.source["media"]
	if !found {
		return true
	}
	if json.Unmarshal(raw, &media) != nil {
		return false
	}
	name := media.Type.Library
	if name != "" && (!slices.Contains(t.to.Parts(), name) || t.all[name] == nil) {
		return false
	}
	move(t.source, "media", t.target, "media")
	return true
}

// texts takes over the labels of buttons and messages. Those that nobody
// changed come in the new exercise anyway. A changed one needs a field with the
// same meaning, given in same.
func (t *turning) texts(same map[string]string) {
	for _, f := range t.from.translations().fields {
		raw, found := t.source[f.Name]
		if !f.Common || !found {
			continue
		}
		if t.unchanged(f.Name, raw) {
			delete(t.source, f.Name)
		} else if as, ok := same[f.Name]; ok {
			move(t.source, f.Name, t.target, as)
		}
	}
}

// unchanged reports whether all texts in the field are those of the content
// type, in any language.
func (t *turning) unchanged(name string, raw json.RawMessage) bool {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	known := map[string]bool{}
	for _, lib := range []*Library{t.from, t.all[t.from.String()]} {
		if lib == nil {
			continue
		}
		builtInTexts(lib, map[string]any{name: value}, t.all, func(b builtIn) {
			path, _ := encode(b.path)
			known[string(path)] = true
		})
	}
	var all func(any, []any) bool
	all = func(value any, path []any) bool {
		switch v := value.(type) {
		case string:
			at, _ := encode(path)
			return v == "" || known[string(at)]
		case map[string]any:
			for key, inner := range v {
				if !all(inner, append(slices.Clip(path), key)) {
					return false
				}
			}
			return true
		}
		return value == nil
	}
	return all(value, []any{name})
}

var sharedTexts = []string{"checkAnswer", "submitAnswer", "tryAgain", "tipLabel", "scoreBarLabel", "a11yCheck", "a11yShowSolution", "a11yRetry"}

func same(names []string, more ...string) map[string]string {
	m := map[string]string{}
	for _, name := range names {
		m[name] = name
	}
	for i := 0; i < len(more); i += 2 {
		m[more[i]] = more[i+1]
	}
	return m
}

/* Gaps */

// A gap is written as *word:tip* by both types.
type gap struct{ word, tip string }

var (
	formula  = regexp.MustCompile(`\\\(.*?\\\)|\\\[.*?\\\]|\$\$.*?\$\$`)
	block    = regexp.MustCompile(`^<(?:p|div)>((?:[^<]|<br\s*/?>)*)</(?:p|div)>\s*`)
	newLine  = regexp.MustCompile(`<br\s*/?>`)
	breaks   = regexp.MustCompile(`[ \t]*[\r\n\f][ \t\r\n\f]*`)
	tagStart = regexp.MustCompile(`<[A-Za-z/!?]`)
)

// shownText returns the text that a browser shows for HTML without tags. It reports
// false if that would turn an entity into a sign with a meaning of its own.
func shownText(raw string) (string, bool) {
	text := html.UnescapeString(raw)
	for _, sign := range []string{"*", ":"} {
		if strings.Count(text, sign) != strings.Count(raw, sign) {
			return "", false
		}
	}
	return breaks.ReplaceAllString(text, " "), true
}

// plainLines returns the lines of HTML that only has plain paragraphs.
func plainLines(source string) (lines []string, ok bool) {
	var parts []string
	rest := strings.TrimSpace(source)
	if !strings.Contains(rest, "<") {
		parts, rest = []string{rest}, ""
	}
	for rest != "" {
		found := block.FindStringSubmatch(rest)
		if found == nil {
			return nil, false
		}
		parts = append(parts, newLine.Split(found[1], -1)...)
		rest = rest[len(found[0]):]
	}
	for _, part := range parts {
		line, ok := shownText(part)
		if !ok {
			return nil, false
		}
		lines = append(lines, line)
	}
	return lines, true
}

// pieces cuts a line into text and gaps, in turns, and starts with text. check
// reports whether a gap can be taken over.
func pieces(line string, check func(gap, bool) bool) (texts []string, gaps []gap, ok bool) {
	for _, found := range formula.FindAllString(line, -1) {
		if strings.Contains(found, "*") {
			return nil, nil, false
		}
	}
	parts := strings.Split(line, "*")
	if len(parts)%2 == 0 {
		return nil, nil, false // a star on its own
	}
	for i, part := range parts {
		if i%2 == 0 {
			texts = append(texts, part)
			continue
		}
		word, tip, hasTip := strings.Cut(part, ":")
		g := gap{strings.TrimSpace(word), tip}
		if g.word == "" || strings.Contains(g.word, "/") || strings.Contains(part, `\`) || strings.Contains(g.word, "$$") || !check(g, hasTip) {
			return nil, nil, false
		}
		if strings.TrimSpace(g.tip) == "" {
			g.tip = ""
		}
		gaps = append(gaps, g)
	}
	return texts, gaps, true
}

func (g gap) write(escape func(string) string) string {
	if g.tip != "" {
		return "*" + escape(g.word) + ":" + escape(g.tip) + "*"
	}
	return "*" + escape(g.word) + "*"
}

func join(texts []string, gaps []gap, escape func(string) string) string {
	var line strings.Builder
	for i, text := range texts {
		line.WriteString(escape(text))
		if i < len(gaps) {
			line.WriteString(gaps[i].write(escape))
		}
	}
	return line.String()
}

// Drag the Words puts its text into the page as HTML.
var escapeDragText = strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace

var escapeHTML = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\u00a0", "&nbsp;").Replace

func (t *turning) blanksToDragText() bool {
	questions, ok := take(t.source, "questions", []string(nil))
	behaviour, okBehaviour := take(t.source, "behaviour", object_{})
	if !ok || !okBehaviour {
		return false
	}
	caseSensitive, ok1 := take(behaviour, "caseSensitive", true)
	autoCheck, ok2 := take(behaviour, "autoCheck", false)
	// How typed answers are compared does not matter for words that are dragged.
	for _, name := range []string{"acceptSpellingErrors", "showSolutionsRequiresInput"} {
		delete(behaviour, name)
	}
	// Settings that Drag the Words does not have, while they are off.
	for _, name := range []string{"allowRetryIfCorrect", "separateLines", "confirmCheckDialog", "confirmRetryDialog"} {
		if on, ok := take(behaviour, name, false); !ok || on {
			return false
		}
	}
	target := object_{}
	json.Unmarshal(t.target["behaviour"], &target)
	for _, name := range []string{"enableRetry", "enableSolutionsButton", "enableCheckButton"} {
		move(behaviour, name, target, name)
	}
	put(target, "instantFeedback", autoCheck)
	put(t.target, "behaviour", target)

	var lines []string
	words := map[string]string{} // by the word in small letters
	count := 0
	for _, question := range questions {
		if question == "" {
			continue // Fill in the Blanks leaves it out
		}
		paragraphs, ok := plainLines(question)
		if !ok {
			return false
		}
		for _, paragraph := range paragraphs {
			texts, gaps, ok := pieces(paragraph, func(g gap, _ bool) bool {
				// Without case, two such words were both right in both places.
				other, seen := words[strings.ToLower(g.word)]
				words[strings.ToLower(g.word)] = g.word
				return caseSensitive || !seen || other == g.word
			})
			if !ok {
				return false
			}
			// What looks like an entity would be shown as another sign.
			for _, text := range texts {
				if html.UnescapeString(text) != text {
					return false
				}
			}
			for _, g := range gaps {
				if html.UnescapeString(g.word+"\n"+g.tip) != g.word+"\n"+g.tip {
					return false
				}
			}
			count += len(gaps)
			lines = append(lines, join(texts, gaps, escapeDragText))
		}
	}
	put(t.target, "textField", strings.Join(lines, "\n"))
	delete(t.target, "distractors")

	move(t.source, "text", t.target, "taskDescription")
	move(t.source, "overallFeedback", t.target, "overallFeedback")
	t.texts(same(sharedTexts, "showSolutions", "showSolution"))
	return ok1 && ok2 && count > 0 && allEmpty(behaviour) && t.media()
}

func (t *turning) dragTextToBlanks() bool {
	text, ok := take(t.source, "textField", "")
	distractors, ok1 := take(t.source, "distractors", "")
	behaviour, ok2 := take(t.source, "behaviour", object_{})
	if !ok || !ok1 || !ok2 || strings.TrimSpace(distractors) != "" || tagStart.MatchString(text) {
		return false
	}
	instant, ok := take(behaviour, "instantFeedback", false)
	target := object_{}
	json.Unmarshal(t.target["behaviour"], &target)
	for _, name := range []string{"enableRetry", "enableSolutionsButton", "enableCheckButton"} {
		move(behaviour, name, target, name)
	}
	put(target, "autoCheck", instant)
	put(target, "caseSensitive", true) // a dragged word is always exact
	put(t.target, "behaviour", target)

	var questions []string
	blank, count := "", 0
	for _, raw := range strings.Split(strings.TrimRight(text, "\r\n"), "\n") {
		line, decoded := shownText(strings.TrimSuffix(raw, "\r"))
		texts, gaps, split := pieces(line, func(g gap, hasTip bool) bool {
			// Learners cannot type special or double spaces.
			return (!hasTip || strings.TrimSpace(g.tip) != "") && g.word == strings.Join(strings.Fields(g.word), " ")
		})
		if !decoded || !split {
			return false
		}
		if strings.TrimSpace(line) == "" {
			blank += "<p>&nbsp;</p>\n"
			continue
		}
		count += len(gaps)
		questions = append(questions, blank+"<p>"+join(texts, gaps, escapeHTML)+"</p>\n")
		blank = ""
	}
	put(t.target, "questions", questions)

	move(t.source, "taskDescription", t.target, "text")
	move(t.source, "overallFeedback", t.target, "overallFeedback")
	t.texts(same(sharedTexts, "showSolution", "showSolutions"))
	return ok && count > 0 && allEmpty(behaviour) && t.media()
}

/* Single Choice Set */

var anyTag = regexp.MustCompile(`<[^>]*>`)

func blankHTML(text string) bool {
	return strings.TrimSpace(html.UnescapeString(anyTag.ReplaceAllString(text, ""))) == ""
}

// singleChoiceToQuiz makes a Multiple Choice question from every question. The
// first answer is the right one.
func (t *turning) singleChoiceToQuiz() bool {
	var multipleChoice *Library
	for _, name := range t.to.Parts() {
		if strings.HasPrefix(name, "H5P.MultiChoice ") {
			multipleChoice = t.all[name]
		}
	}
	choices, ok := take(t.source, "choices", []object_(nil))
	behaviour, ok1 := take(t.source, "behaviour", object_{})
	if multipleChoice == nil || !ok || !ok1 || len(choices) == 0 {
		return false
	}
	retry, ok := take(behaviour, "enableRetry", true)
	solutions, ok1 := take(behaviour, "enableSolutionsButton", true)
	pass, ok2 := take(behaviour, "passPercentage", json.Number("100"))
	// How fast it goes on and how it sounds. A quiz has its own way.
	for _, name := range []string{"autoContinue", "timeoutCorrect", "timeoutWrong", "soundEffectsEnabled"} {
		delete(behaviour, name)
	}

	defaults, err := multipleChoice.Defaults(t.language)
	if err != nil {
		return false
	}
	var questions []any
	for _, choice := range choices {
		question, ok3 := take(choice, "question", "")
		answers, ok4 := take(choice, "answers", []string(nil))
		delete(choice, "subContentId")
		if !ok3 || !ok4 || !allEmpty(choice) || blankHTML(question) || len(answers) < 2 || slices.ContainsFunc(answers, blankHTML) {
			return false
		}
		params := object_{}
		if json.Unmarshal(defaults, &params) != nil {
			return false
		}
		list := []any{}
		for i, answer := range answers {
			list = append(list, map[string]any{"text": answer, "correct": i == 0,
				"tipsAndFeedback": map[string]string{"tip": "", "chosenFeedback": "", "notChosenFeedback": ""}})
		}
		own := object_{}
		json.Unmarshal(params["behaviour"], &own)
		put(own, "type", "single")
		put(own, "singlePoint", true)
		put(own, "randomAnswers", true)
		put(own, "enableRetry", false) // every question is answered once
		put(own, "enableSolutionsButton", solutions)
		put(params, "behaviour", own)
		put(params, "question", question)
		put(params, "answers", list)
		metadata := PartMetadata(t.metadata)
		metadata["contentType"], metadata["title"] = multipleChoice.Title, multipleChoice.Title
		questions = append(questions, map[string]any{"library": multipleChoice.String(), "params": params, "subContentId": newID(),
			"metadata": metadata})
	}
	put(t.target, "questions", questions)
	put(t.target, "passPercentage", pass)

	end := object_{}
	json.Unmarshal(t.target["endGame"], &end)
	put(end, "showRetryButton", retry)
	put(end, "showSolutionButton", solutions)
	move(t.source, "overallFeedback", end, "overallFeedback")
	put(t.target, "endGame", end)

	t.texts(nil)
	return ok && ok1 && ok2 && allEmpty(behaviour)
}
