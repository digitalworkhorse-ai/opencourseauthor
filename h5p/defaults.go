package h5p

import "encoding/json"

// field is one entry of semantics.json, the form of a content type.
type field struct {
	Name         string          `json:"name"`
	Type         string          `json:"type"`
	Default      json.RawMessage `json:"default"`
	Fields       []field         `json:"fields"`
	Field        *field          `json:"field"`
	Min          *float64        `json:"min"`
	DefaultNum   *float64        `json:"defaultNum"`
	IsSubContent bool            `json:"isSubContent"`
}

// translated is the part of a translation that changes default values. It has
// the same order as the fields.
type translated struct {
	Default json.RawMessage `json:"default"`
	Fields  []translated    `json:"fields"`
	Field   *translated     `json:"field"`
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
