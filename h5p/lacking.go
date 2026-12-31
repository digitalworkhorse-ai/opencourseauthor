package h5p

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// Missing starts the path of a file that stands for a picture which could not be
// had. Change takes such files out again, together with what cannot be without
// them, so that the rest of the steps stays.
const Missing = "missing:"

// Entries of these lists cannot be without these pictures.
var pictured = map[string][]string{
	"H5P.MemoryGame cards":               {"image", "match"}, // one alone would make another pair
	"H5P.ImagePair cards":                {"image", "match"},
	"H5P.ImageSequencing sequenceImages": {"image"},
	"H5P.Agamotto items":                 {"image"},
	"H5P.Column content":                 {"content"},
	"H5P.CoursePresentation elements":    {"action"},
}

// Parts that are nothing without this field.
var holding = map[string]string{"H5P.Image": "file", "H5P.ImageSlide": "image"}

// filesIn collects the paths of the files in a value, without the missing ones.
func filesIn(raw []byte) map[string]bool {
	found := map[string]bool{}
	var look func(any)
	look = func(value any) {
		switch v := value.(type) {
		case []any:
			for _, item := range v {
				look(item)
			}
		case map[string]any:
			if path, ok := v["path"].(string); ok && !strings.HasPrefix(path, Missing) {
				found[path] = true
			}
			for _, item := range v {
				look(item)
			}
		}
	}
	if value, err := decode(raw); err == nil {
		look(value)
	}
	return found
}

type cutter struct {
	had map[string]bool // files before the change, their entries stay
}

// cut removes the missing files. kind is the content type around raw and name
// the field that it is in. gone says that nothing is left of raw, lost names the
// fields that an object no longer has. Other parts keep their exact bytes.
func (c cutter) cut(raw json.RawMessage, kind, name string) (out json.RawMessage, gone bool, lost []string) {
	if !bytes.Contains(raw, []byte(`"`+Missing)) {
		return raw, false, nil
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) == nil {
		kept := []json.RawMessage{}
		for _, item := range items {
			next, gone, lost := c.cut(item, kind, name)
			needed := func(field string) bool { return slices.Contains(pictured[kind+" "+name], field) }
			if gone || slices.ContainsFunc(lost, needed) && !c.old(next) {
				continue
			}
			kept = append(kept, next)
		}
		out, _ = encode(kept)
		return out, false, nil
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil {
		return raw, false, nil
	}
	var text string
	if json.Unmarshal(object["path"], &text) == nil && strings.HasPrefix(text, Missing) {
		return nil, true, nil
	}
	if json.Unmarshal(object["library"], &text) == nil && object["params"] != nil {
		inner, _, _ := strings.Cut(text, " ")
		params, _, lost := c.cut(object["params"], inner, "")
		if slices.Contains(lost, holding[inner]) {
			return nil, true, nil
		}
		object["params"] = params
	} else {
		for key, value := range object {
			next, gone, inside := c.cut(value, kind, key)
			switch {
			case gone:
				delete(object, key)
				lost = append(lost, key)
			default:
				object[key] = next
				// A group loses what its fields lose.
				lost = append(lost, inside...)
			}
		}
	}
	out, _ = encode(object)
	return out, false, lost
}

// old tells whether an entry has a file that was there before.
func (c cutter) old(entry json.RawMessage) bool {
	for path := range filesIn(entry) {
		if c.had[path] {
			return true
		}
	}
	return false
}

// loses tells whether a step brought nothing but missing pictures and would take
// away a file that was there. Then what was there stays.
func (c cutter) loses(main string, step, before, after []byte) bool {
	if !bytes.Contains(step, []byte(`"`+Missing)) || len(filesIn(step)) > 0 {
		return false
	}
	next, _, _ := c.cut(after, main, "")
	left := filesIn(next)
	for path := range filesIn(before) {
		if !left[path] {
			return true
		}
	}
	return false
}
