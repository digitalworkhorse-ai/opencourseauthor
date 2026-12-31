package h5p

// Dialog Cards and Flashcards. Both show text, answer and tip as HTML. In Dialog
// Cards the sides are formatted texts that learners only look at. In
// Flashcards they are plain fields, and learners type the answer: it is compared
// without case (unless set), and a slash separates accepted answers.

import (
	"encoding/json"
	"html"
	"regexp"
	"slices"
	"strings"
)

var (
	// The only look that a new dialog card has is centred text.
	plainParagraph = regexp.MustCompile(`^<(?:p|div)(?: style="text-align: ?center;?")?>([^<]*)</(?:p|div)>$`)
	// Empty lines, which show nothing.
	emptyHTML = regexp.MustCompile(`^(?:\s|&nbsp;|</?(?:p|div|br)(?: style="text-align: ?[a-z]+;?")? ?/?>)*$`)
	spaces    = regexp.MustCompile(`[ \t\r\n\f]+`)
)

// shownLine returns the text that a browser shows for a plain field.
func shownLine(raw string) string {
	text := html.UnescapeString(strings.Trim(spaces.ReplaceAllString(raw, " "), " "))
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return text
}

// paragraphLine returns the text of HTML that is at most one plain paragraph.
func paragraphLine(raw string) (string, bool) {
	if emptyHTML.MatchString(raw) {
		return "", true
	}
	raw = strings.Trim(raw, " \t\r\n\f")
	if found := plainParagraph.FindStringSubmatch(raw); found != nil {
		raw = found[1]
	}
	return shownLine(raw), !strings.Contains(raw, "<")
}

// fieldLine returns the text of a plain field of Flashcards. A tag in it would
// be shown as formatting.
func fieldLine(raw string) (string, bool) {
	return shownLine(raw), !tagStart.MatchString(raw)
}

// plainValue writes a text for a plain field, as the simple editor does.
func plainValue(text string) string {
	escape := strings.NewReplacer("<", "&lt;", ">", "&gt;", "'", "&#039;", `"`, "&quot;").Replace
	if value := escape(text); html.UnescapeString(value) == text {
		return value
	}
	return escape(strings.ReplaceAll(text, "&", "&amp;"))
}

func paragraph(open, text string) string {
	return open + escapeHTML(text) + "</p>\n"
}

const centred = `<p style="text-align: center;">`

// group returns the fields of a group in the new exercise.
func (t *turning) group(name string) object_ {
	group := object_{}
	json.Unmarshal(t.target[name], &group)
	return group
}

func (t *turning) dialogCardsToFlashcards() bool {
	cards, ok := take(t.source, "dialogs", []object_(nil))
	title, ok1 := take(t.source, "title", "")
	description, ok2 := take(t.source, "description", "")
	mode, ok3 := take(t.source, "mode", "normal")
	behaviour, ok4 := take(t.source, "behaviour", object_{})
	if !ok || !ok1 || !ok2 || !ok3 || !ok4 || len(cards) == 0 || mode != "normal" {
		return false
	}
	// Flashcards always offer to try again, and have no other settings.
	retry, ok := take(behaviour, "enableRetry", true)
	forwardOnly, ok1 := take(behaviour, "disableBackwardsNavigation", false)
	scale, ok2 := take(behaviour, "scaleTextNotCard", false)
	random, ok3 := take(behaviour, "randomCards", false)
	if !ok || !ok1 || !ok2 || !ok3 || !retry || forwardOnly || scale {
		return false
	}
	// Only for the mode "repetition".
	delete(behaviour, "maxProficiency")
	delete(behaviour, "quickProgression")
	put(t.target, "randomCards", random)

	// Flashcards have one text above the cards.
	heading, ok := paragraphLine(title)
	about, ok1 := paragraphLine(description)
	if !ok || !ok1 || heading != "" && about != "" {
		return false
	}
	// Without it they would show a question of their own.
	put(t.target, "description", plainValue(heading+about))

	var result []object_
	for _, card := range cards {
		text, ok := take(card, "text", "")
		answer, ok1 := take(card, "answer", "")
		tips, ok2 := take(card, "tips", object_{})
		front, ok3 := take(tips, "front", "")
		back, ok4 := take(tips, "back", "")
		if !ok || !ok1 || !ok2 || !ok3 || !ok4 {
			return false
		}
		question, ok := paragraphLine(text)
		solution, ok1 := paragraphLine(answer)
		tip, ok2 := paragraphLine(front)
		behind, ok3 := paragraphLine(back)
		// There is no back of a card that could have a tip.
		if !ok || !ok1 || !ok2 || !ok3 || behind != "" || !allEmpty(tips) {
			return false
		}
		// Learners have to type the answer: not a formula, and no special spaces.
		solution = strings.TrimSpace(strings.ReplaceAll(solution, "\u00a0", " "))
		_, pictured := card["image"]
		if formula.MatchString(solution) || strings.Contains(solution, `\/`) || solution == "" && (question != "" || pictured) {
			return false
		}
		out := object_{}
		if question != "" {
			put(out, "text", plainValue(question))
		}
		if solution != "" {
			put(out, "answer", plainValue(strings.ReplaceAll(solution, "/", `\/`)))
		}
		if tip != "" {
			put(out, "tip", paragraph("<p>", tip))
		}
		move(card, "image", out, "image")
		move(card, "imageAltText", out, "imageAltText")
		if !allEmpty(card) {
			return false
		}
		result = append(result, out)
	}
	// Flashcards give a card without the field the tip of the card before it.
	if slices.ContainsFunc(result, func(card object_) bool { return card["tip"] != nil }) {
		for _, card := range result {
			if card["tip"] == nil {
				put(card, "tip", "")
			}
		}
	}
	put(t.target, "cards", result)

	t.texts(same([]string{"next", "retry", "progressText"}, "prev", "previous"))
	return allEmpty(behaviour)
}

func (t *turning) flashcardsToDialogCards() bool {
	cards, ok := take(t.source, "cards", []object_(nil))
	description, ok1 := take(t.source, "description", "")
	random, ok2 := take(t.source, "randomCards", false)
	caseSensitive, ok3 := take(t.source, "caseSensitive", false)
	// Dialog Cards can always be turned, so this has nothing to say there.
	delete(t.source, "showSolutionsRequiresInput")
	about, ok4 := fieldLine(description)
	if !ok || !ok1 || !ok2 || !ok3 || !ok4 || len(cards) == 0 || caseSensitive {
		return false
	}
	if about != "" {
		put(t.target, "description", paragraph("<p>", about))
	}
	behaviour := t.group("behaviour")
	put(behaviour, "randomCards", random)
	put(t.target, "behaviour", behaviour)

	var result []object_
	for _, card := range cards {
		text, ok := take(card, "text", "")
		answer, ok1 := take(card, "answer", "")
		tip, ok2 := take(card, "tip", "")
		question, ok3 := fieldLine(text)
		solution, ok4 := fieldLine(answer)
		hint, ok5 := paragraphLine(tip)
		// A slash separates two accepted answers, unless it is escaped.
		if !ok || !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || strings.Contains(strings.ReplaceAll(solution, `\/`, ""), "/") {
			return false
		}
		out := object_{}
		put(out, "text", paragraph(centred, question))
		put(out, "answer", paragraph(centred, strings.TrimSpace(strings.ReplaceAll(solution, `\/`, "/"))))
		tips := map[string]string{}
		if hint != "" {
			tips["front"] = plainValue(hint)
		}
		put(out, "tips", tips)
		move(card, "image", out, "image")
		move(card, "imageAltText", out, "imageAltText")
		if !allEmpty(card) {
			return false
		}
		result = append(result, out)
	}
	put(t.target, "dialogs", result)

	t.texts(same([]string{"next", "retry", "progressText"}, "previous", "prev"))
	return true
}
