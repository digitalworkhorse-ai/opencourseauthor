package h5p

import (
	"encoding/json"
	"html"
	"maps"
	"slices"
	"strings"
	"sync"
)

// form is the form of a content type with its translations.
type form struct {
	once      sync.Once
	fields    []field
	languages map[string][]translated // same order as fields
}

func (l *Library) translations() *form {
	f := &l.formCache
	f.once.Do(func() {
		raw, _ := l.ReadText("semantics.json")
		json.Unmarshal([]byte(raw), &f.fields) // without a form there is nothing to translate
		f.languages = map[string][]translated{}
		for _, name := range l.Languages() {
			raw, ok := l.ReadText("language/" + name + ".json")
			var file struct {
				Semantics []translated `json:"semantics"`
			}
			if ok && json.Unmarshal([]byte(raw), &file) == nil {
				f.languages[name] = file.Semantics
			}
		}
	})
	return f
}

// builtIn is a text in the content that still is a text of the content type,
// such as the label of a button.
type builtIn struct {
	path  []any
	value string
	texts map[string]string // by language
}

// builtInTexts finds the texts in value, which was made with the form of lib.
func builtInTexts(lib *Library, value any, all Libraries, found func(builtIn)) {
	f := lib.translations()
	object, ok := value.(map[string]any)
	if !ok {
		return
	}
	for i, field := range f.fields {
		visit(field, pick(f.languages, func(texts []translated) *translated { return at(texts, i) }), object[field.Name], []any{field.Name}, all, found)
	}
}

func at(texts []translated, i int) *translated {
	if i < len(texts) {
		return &texts[i]
	}
	return nil
}

// pick goes one step down in all languages.
func pick[T any](languages map[string]T, step func(T) *translated) map[string]translated {
	next := make(map[string]translated, len(languages))
	for name, texts := range languages {
		if t := step(texts); t != nil {
			next[name] = *t
		}
	}
	return next
}

func visit(f field, languages map[string]translated, value any, path []any, all Libraries, found func(builtIn)) {
	if f.Type == "group" && len(f.Fields) == 1 && !f.IsSubContent { // stored without the object around it
		visit(f.Fields[0], pick(languages, func(t translated) *translated { return at(t.Fields, 0) }), value, path, all, found)
		return
	}
	switch value := value.(type) {
	case string:
		var english string
		if f.Type != "text" || value == "" || json.Unmarshal(f.Default, &english) != nil || english == "" {
			return
		}
		texts := map[string]string{"en": english}
		for name, t := range languages {
			var text string
			if json.Unmarshal(t.Default, &text) == nil && text != "" {
				texts[name] = text
			}
		}
		for _, text := range texts {
			if sameText(text, value) {
				found(builtIn{path: slices.Clone(path), value: value, texts: texts})
				return
			}
		}
		return
	case []any:
		if f.Type == "list" && f.Field != nil {
			inner := pick(languages, func(t translated) *translated { return t.Field })
			for i, item := range value {
				visit(*f.Field, inner, item, append(slices.Clip(path), i), all, found)
			}
			return
		}
	case map[string]any:
		if name, ok := value["library"].(string); ok && f.Type == "library" {
			if lib := all[name]; lib != nil {
				builtInTexts(lib, value["params"], all, func(b builtIn) {
					b.path = append(append(slices.Clone(path), "params"), b.path...)
					found(b)
				})
			}
			return
		}
	}
	if object, ok := value.(map[string]any); ok && f.Type == "group" {
		for i, inner := range f.Fields {
			visit(inner, pick(languages, func(t translated) *translated { return at(t.Fields, i) }), object[inner.Name], append(slices.Clip(path), inner.Name), all, found)
		}
	}
}

// The H5P editor writes some characters in another way, for example &nbsp;.
func sameText(a, b string) bool {
	return a == b || strings.TrimSpace(html.UnescapeString(a)) == strings.TrimSpace(html.UnescapeString(b))
}

// Language returns the language of the buttons and messages in the exercise.
// It looks at the texts, because many files name a wrong language.
func (p *Package) Language(main *Library, all Libraries) string {
	var named struct {
		Language        string `json:"language"`
		DefaultLanguage string `json:"defaultLanguage"`
	}
	json.Unmarshal(p.docs[manifestName], &named)
	content, err := decode(p.docs[contentName])
	if err != nil {
		return "en"
	}
	var found []builtIn
	texts, english := map[string]int{}, map[string]int{}
	builtInTexts(main, content, all, func(b builtIn) {
		found = append(found, b)
		for name, text := range b.texts {
			texts[name]++
			if sameText(text, b.texts["en"]) {
				english[name]++
			}
		}
	})
	matches := map[string]int{}
	for _, b := range found {
		var same []string
		copies, agreeing := 0, 0 // translations that are mostly English
		for name, text := range b.texts {
			isCopy := name != "en" && 2*english[name] > texts[name]
			if isCopy {
				copies++
			}
			if sameText(text, b.value) {
				same = append(same, name)
				if isCopy {
					agreeing++
				}
			}
		}
		// The form of a content type can have a wrong English text. If most of
		// those copies agree on another one, that is English too and says
		// nothing about the language.
		if !sameText(b.value, b.texts["en"]) && agreeing > 2 && 2*agreeing > copies {
			continue
		}
		for _, name := range same {
			matches[name]++
		}
	}
	best := "en"
	for _, name := range append([]string{named.DefaultLanguage, named.Language}, slices.Sorted(maps.Keys(matches))...) {
		if matches[name] > matches[best] || matches[name] == matches[best] && best == "en" && name == named.DefaultLanguage && name != "" {
			best = name
		}
	}
	return best
}

// Translate changes the buttons and messages in the exercise to another
// language. Texts that somebody wrote or changed stay as they are.
func (p *Package) Translate(language string, main *Library, all Libraries) error {
	content, err := decode(p.docs[contentName])
	if err != nil {
		return err
	}
	var edits []Edit
	builtInTexts(main, content, all, func(b builtIn) {
		text, ok := b.texts[language]
		if !ok {
			text = b.texts["en"]
		}
		if !sameText(text, b.value) {
			value, _ := json.Marshal(text)
			edits = append(edits, Edit{Path: b.path, Value: value})
		}
	})
	if err := p.Apply(edits...); err != nil {
		return err
	}
	value, err := json.Marshal(language)
	if err != nil {
		return err
	}
	return p.apply(manifestName, []Edit{{Path: []any{"defaultLanguage"}, Value: value}})
}
