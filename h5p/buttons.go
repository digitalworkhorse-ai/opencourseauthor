package h5p

import (
	"encoding/json"
	"slices"
)

// Buttons says which buttons of learners an exercise is made without. The zero
// value leaves everything as H5P has it.
type Buttons struct {
	NoRetry, NoSolution bool
}

// The switches that the content types have for these buttons. Some types name
// them in their own way. The choices with which a quiz, a presentation or a
// video overrules all its parts are not set: they would defeat the switch of a
// single part.
var (
	retrySwitches    = []string{"enableRetry", "allowRetry", "showRetryButton", "summarySlideRetryButton"}
	solutionSwitches = []string{"enableSolutionsButton", "enableSolution", "enableShowSolution", "showSolutionButton", "summarySlideSolutionButton"}
)

// Off returns content of type lib with the buttons off, also in all its parts.
// Only fields that the type of an exercise knows are set. all must contain the
// types of the parts. If nothing changes, the content is returned as it is.
func (b Buttons) Off(content []byte, lib *Library, all Libraries) ([]byte, error) {
	if b == (Buttons{}) {
		return content, nil
	}
	value, err := decode(content)
	if err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return content, nil
	}
	before, err := json.Marshal(object)
	if err != nil {
		return nil, err
	}
	b.object(lib.translations().fields, object, all)
	after, err := json.Marshal(object)
	if err != nil || string(before) == string(after) {
		return content, err
	}
	return after, nil
}

func (b Buttons) object(fields []field, values map[string]any, all Libraries) {
	for _, f := range fields {
		old, had := values[f.Name]
		if next := b.value(f, old, all); had || next != nil {
			values[f.Name] = next
		}
	}
}

// value returns what the field holds with the buttons off. v is nil if it is
// empty.
func (b Buttons) value(f field, v any, all Libraries) any {
	switch f.Type {
	case "boolean":
		if b.NoRetry && slices.Contains(retrySwitches, f.Name) || b.NoSolution && slices.Contains(solutionSwitches, f.Name) {
			return false
		}
	case "group":
		// H5P stores a group with one field without the object around it.
		if len(f.Fields) == 1 && !f.IsSubContent {
			return b.value(f.Fields[0], v, all)
		}
		group, ok := v.(map[string]any)
		if !ok {
			if v != nil {
				return v
			}
			group = map[string]any{}
		}
		b.object(f.Fields, group, all)
		if len(group) > 0 {
			return group
		}
	case "list":
		if items, ok := v.([]any); ok && f.Field != nil {
			for i := range items {
				items[i] = b.value(*f.Field, items[i], all)
			}
		}
	case "library":
		if part, ok := v.(map[string]any); ok {
			name, _ := part["library"].(string)
			if params, ok := part["params"].(map[string]any); ok && all[name] != nil {
				b.object(all[name].translations().fields, params, all)
			}
		}
	}
	return v
}
