package h5p

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// number is a number that some content types write as a text.
type number float64

func (n *number) UnmarshalJSON(raw []byte) error {
	value, err := strconv.ParseFloat(strings.Trim(string(raw), `"`), 64)
	*n = number(value)
	return err
}

// field is one entry of semantics.json, the form of a content type.
type field struct {
	Name         string          `json:"name"`
	Type         string          `json:"type"`
	Default      json.RawMessage `json:"default"`
	Fields       []field         `json:"fields"`
	Field        *field          `json:"field"`
	Min          *number         `json:"min"`
	DefaultNum   *number         `json:"defaultNum"`
	IsSubContent bool            `json:"isSubContent"`
	Options      json.RawMessage `json:"options"` // names of libraries, if the type is library
	Label        string          `json:"label"`
	Description  string          `json:"description"`
	Importance   string          `json:"importance"`
	Optional     loose           `json:"optional"`
	Common       bool            `json:"common"` // texts of buttons, the same in every exercise
	Widget       string          `json:"widget"`
	Tags         []string        `json:"tags"` // allowed in a text with formatting
	Max          *number         `json:"max"`
}

// translated is the part of a translation that changes default values. It has
// the same order as the fields.
type translated struct {
	Default json.RawMessage `json:"default"`
	Fields  []translated    `json:"fields"`
	Field   *translated     `json:"field"`
}

// loose also reads "true" in quotes, as the crossword has it.
type loose bool

func (l *loose) UnmarshalJSON(raw []byte) error {
	*l = string(raw) == "true" || string(raw) == `"true"`
	return nil
}

// Defaults returns the content that an empty form stands for, with the default
// texts from the translation if there is one.
func Defaults(semantics, translation []byte) (json.RawMessage, error) {
	var fields []field
	if err := json.Unmarshal(semantics, &fields); err != nil {
		return nil, err
	}
	var texts struct {
		Semantics []translated `json:"semantics"`
	}
	if len(translation) > 0 {
		if err := json.Unmarshal(translation, &texts); err != nil {
			return nil, err
		}
	}
	return json.Marshal(object(fields, texts.Semantics))
}

// Defaults returns the content of a new exercise of this type.
func (l *Library) Defaults(language string) (json.RawMessage, error) {
	fields, ok := l.ReadText("semantics.json")
	if !ok {
		return nil, fmt.Errorf("%s has no form", l)
	}
	translation, _ := l.ReadText("language/" + language + ".json")
	content, err := Defaults([]byte(fields), []byte(translation))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", l, err)
	}
	return content, nil
}

// Parts returns the libraries that exercises of this type may contain.
func (l *Library) Parts() []string {
	var names []string
	var visit func(field)
	visit = func(f field) {
		var options []string
		if f.Type == "library" && json.Unmarshal(f.Options, &options) == nil {
			names = append(names, options...)
		}
		for _, inner := range f.Fields {
			visit(inner)
		}
		if f.Field != nil {
			visit(*f.Field)
		}
	}
	for _, f := range l.translations().fields {
		visit(f)
	}
	return names
}

func object(fields []field, texts []translated) map[string]any {
	values := map[string]any{}
	for i, f := range fields {
		var text translated
		if i < len(texts) {
			text = texts[i]
		}
		if v := value(f, text); v != nil {
			values[f.Name] = v
		}
	}
	return values
}

// value returns nil if the field stays empty.
func value(f field, text translated) any {
	switch {
	case f.Type == "group":
		values := object(f.Fields, text.Fields)
		if len(f.Fields) == 1 && !f.IsSubContent {
			// H5P stores such a group without the object around it.
			return values[f.Fields[0].Name]
		}
		return values
	case given(f.Default):
		if f.Type == "text" && given(text.Default) {
			return text.Default
		}
		return f.Default
	case f.Type == "list" && f.Field != nil:
		count := 1
		if f.DefaultNum != nil {
			count = int(*f.DefaultNum)
		} else if f.Min != nil {
			count = int(*f.Min)
		}
		var inner translated
		if text.Field != nil {
			inner = *text.Field
		}
		items := []any{}
		for range count {
			item := value(*f.Field, inner)
			if item == nil {
				if f.Field.Type != "text" {
					break
				}
				item = ""
			}
			items = append(items, item)
		}
		return items
	}
	return nil
}

func given(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }
