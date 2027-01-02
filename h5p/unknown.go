package h5p

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// A part whose library is not there has no form. An assistant only reads its
// name, and what it writes back under this name is the old part, byte for byte.
type unknownPart struct {
	library string
	raw     []byte
}

// unknownParts returns these parts in the order in which Brief shows them.
func unknownParts(raw []byte, all Libraries) (found []unknownPart) {
	var items []json.RawMessage
	var object map[string]json.RawMessage
	switch {
	case json.Unmarshal(raw, &items) == nil:
		for _, item := range items {
			found = append(found, unknownParts(item, all)...)
		}
	case json.Unmarshal(raw, &object) == nil:
		var name string
		if json.Unmarshal(object["library"], &name) == nil && name != "" && all[name] == nil {
			return []unknownPart{{name, raw}}
		}
		for _, key := range slices.Sorted(maps.Keys(object)) {
			found = append(found, unknownParts(object[key], all)...)
		}
	}
	return found
}

// without takes each of the parts in gone once out of parts.
func without(parts, gone []unknownPart) []unknownPart {
	left := slices.Clone(parts)
	for _, part := range gone {
		if i := slices.IndexFunc(left, func(p unknownPart) bool { return bytes.Equal(p.raw, part.raw) }); i >= 0 {
			left = slices.Delete(left, i, i+1)
		}
	}
	return left
}

// fitted fits and encodes a value that replaces what is at path, or is inserted
// if path is nil.
func (c *changer) fitted(here place, value any, path []any) ([]byte, error) {
	var replaced []unknownPart
	if path != nil {
		if start, end, err := locate(c.doc, path); err == nil {
			replaced = unknownParts(c.doc[start:end], c.all)
		}
	}
	// First those that are replaced, then those that an earlier step took out.
	present := unknownParts(c.doc, c.all)
	c.free = slices.Concat(replaced, without(c.unknown, present))
	c.brought = map[string]unknownPart{}
	value, err := c.fit(here, value)
	if err != nil {
		return nil, err
	}
	raw, err := encode(value)
	if err != nil {
		return nil, err
	}
	if path != nil {
		c.follow(path, raw)
	}
	// Parts with the same name look the same to the assistant. If only some of
	// those that it replaces come back, nobody can tell which ones were meant.
	for _, part := range replaced {
		same := func(p unknownPart) bool { return p.library == part.library }
		brought := 0
		for _, p := range c.brought {
			if same(p) {
				brought++
			}
		}
		if brought > 0 && brought < len(slices.DeleteFunc(slices.Clone(replaced), func(p unknownPart) bool { return !same(p) })) {
			return nil, fmt.Errorf("there are several %q that cannot be told apart, keep all of them or remove single entries", part.library)
		}
	}
	// Only now, because encoding would change their bytes.
	for token, part := range c.brought {
		raw = bytes.Replace(raw, []byte(`"`+token+`"`), part.raw, 1)
	}
	return raw, nil
}

// bring returns a text that stands for the old part, if given is nothing but
// the name of one that is free.
func (c *changer) bring(name string, given map[string]any) (string, bool) {
	for key, value := range given {
		params, ok := value.(map[string]any)
		if key != "library" && (key != "params" || value != nil && (!ok || len(params) > 0)) {
			return "", false
		}
	}
	i := slices.IndexFunc(c.free, func(p unknownPart) bool { return p.library == name })
	if i < 0 {
		return "", false
	}
	token := newID()
	c.brought[token] = c.free[i]
	c.free = slices.Delete(c.free, i, i+1)
	return token, true
}
