package h5p

import (
	"bytes"
	"encoding/json"
	"html"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// restore gives back what a change would lose only because a new picture could
// not be had: the old file in an entry that is still there, or the whole old
// entry if it cannot be told which new one it became. before and after are the
// same place in the content, kind and name are as in cut.
func (c cutter) restore(before, after json.RawMessage, kind, name string) json.RawMessage {
	if !lacks(after) {
		return after
	}
	var items, olds []json.RawMessage
	if json.Unmarshal(after, &items) == nil {
		if json.Unmarshal(before, &olds) != nil {
			return after
		}
		out, _ := encode(c.entries(olds, items, kind, name))
		return out
	}
	var object, old map[string]json.RawMessage
	if json.Unmarshal(after, &object) != nil || json.Unmarshal(before, &old) != nil {
		return after
	}
	var path string
	if json.Unmarshal(object["path"], &path) == nil && strings.HasPrefix(path, Missing) {
		if len(filesIn(before)) > 0 {
			return before
		}
		return after
	}
	if library := machineOf(object); library != "" {
		was := machineOf(old)
		// The texts of a picture belong to it, so the old part stays whole.
		// A part of another kind stays if nothing would be left in its place.
		_, gone, _ := c.cut(after, kind, name)
		if was == library && library == "H5P.Image" && len(filesIn(before)) > 0 || was != library && gone && len(filesIn(before)) > 0 {
			return before
		}
		if was != library {
			return after
		}
		object["params"] = c.restore(old["params"], object["params"], library, "")
	} else {
		for _, key := range slices.Sorted(maps.Keys(object)) {
			if !lacks(object[key]) {
				continue
			}
			object[key] = c.restore(old[key], object[key], kind, key)
			if bytes.Equal(object[key], old[key]) { // and what describes it
				for _, text := range []string{key + "Alt", key + "AltText"} {
					if old[text] != nil {
						object[text] = old[text]
					}
				}
			}
		}
	}
	out, _ := encode(object)
	return out
}

func lacks(raw []byte) bool { return bytes.Contains(raw, []byte(`"`+Missing)) }

func machineOf(object map[string]json.RawMessage) string {
	var library string
	json.Unmarshal(object["library"], &library)
	machine, _, _ := strings.Cut(library, " ")
	return machine
}

// entries restores a list. An assistant may reorder it and change the texts, so
// the place of an entry does not tell which old one it is.
func (c cutter) entries(olds, items []json.RawMessage, kind, name string) []json.RawMessage {
	was := match(olds, items) // for each new entry the old one, or -1
	claimed := make([]bool, len(olds))
	for _, o := range was {
		if o >= 0 {
			claimed[o] = true
		}
	}
	stand := make([][]json.RawMessage, len(items)) // old entries instead of a new one
	var failed []int
	for i, item := range items {
		switch {
		case !lacks(item):
		case was[i] >= 0:
			items[i] = c.restore(olds[was[i]], item, kind, name)
		case inList(item):
			// A slide or chapter: the entries inside are looked at one by one.
			if i < len(olds) && !claimed[i] {
				claimed[i] = true
				items[i] = c.restore(olds[i], item, kind, name)
			}
		default:
			failed = append(failed, i)
		}
	}
	// What would be gone and had a picture.
	var left []int
	for o, old := range olds {
		if !claimed[o] && len(filesIn(old)) > 0 {
			left = append(left, o)
		}
	}
	var unsure []int
	for _, i := range failed {
		if o := closest(items[i], olds, left); o >= 0 {
			stand[i] = []json.RawMessage{olds[o]}
			left = slices.DeleteFunc(left, func(other int) bool { return other == o })
		} else {
			unsure = append(unsure, i)
		}
	}
	// Nobody can tell which of the others was meant, so all of them stay.
	for n, i := range unsure {
		take := min(1, len(left))
		if n == len(unsure)-1 {
			take = len(left)
		}
		for _, o := range left[:take] {
			stand[i] = append(stand[i], olds[o])
		}
		left = left[take:]
	}
	kept := []json.RawMessage{}
	for i, item := range items {
		if stand[i] != nil {
			kept = append(kept, stand[i]...)
		} else {
			kept = append(kept, item)
		}
	}
	return kept
}

// inList tells whether the missing picture is in a list inside of the entry.
func inList(raw []byte) bool {
	value, err := decode(raw)
	if err != nil {
		return false
	}
	var look func(any) bool
	look = func(value any) bool {
		switch v := value.(type) {
		case []any:
			raw, _ := encode(v)
			return lacks(raw)
		case map[string]any:
			for _, item := range v {
				if look(item) {
					return true
				}
			}
		}
		return false
	}
	return look(value)
}

// marks are the files and texts of an entry, by which it is known again.
func marks(raw []byte) map[string]bool {
	found := map[string]bool{}
	for path := range filesIn(raw) {
		found["file:"+path] = true
	}
	var look func(any)
	look = func(value any) {
		switch v := value.(type) {
		case string:
			text := html.UnescapeString(anyTag.ReplaceAllString(v, " "))
			if text = strings.Join(strings.Fields(strings.ToLower(text)), " "); text != "" {
				found["text:"+text] = true
			}
		case []any:
			for _, item := range v {
				look(item)
			}
		case map[string]any:
			for key, item := range v {
				switch key {
				case "path", "mime", "copyright", "metadata", "library", "subContentId":
				default:
					look(item)
				}
			}
		}
	}
	if value, err := decode(raw); err == nil {
		look(value)
	}
	return found
}

// match pairs new entries with old ones. First those that stayed the same, then
// those that share more files and texts with each other than with any other.
func match(olds, items []json.RawMessage) []int {
	before, after := make([]map[string]bool, len(olds)), make([]map[string]bool, len(items))
	inOld, inNew := map[string]int{}, map[string]int{}
	for o, old := range olds {
		before[o] = marks(old)
		for mark := range before[o] {
			inOld[mark]++
		}
	}
	for i, item := range items {
		after[i] = marks(item)
		for mark := range after[i] {
			inNew[mark]++
		}
	}
	was := make([]int, len(items))
	taken := make([]bool, len(olds))
	for i, item := range items {
		was[i] = -1
		for o := range olds {
			if !taken[o] && !lacks(item) && len(after[i]) > 0 && maps.Equal(before[o], after[i]) {
				was[i], taken[o] = o, true
				break
			}
		}
	}
	// A text that several entries have says nothing about which one it is.
	score := func(o, i int) (n int) {
		for mark := range after[i] {
			if before[o][mark] && inOld[mark] == 1 && inNew[mark] == 1 {
				n++
			}
		}
		return n
	}
	for again := true; again; {
		again = false
		for i := range items {
			if was[i] >= 0 {
				continue
			}
			best := unique(len(olds), func(o int) int {
				if taken[o] {
					return 0
				}
				return score(o, i)
			})
			if best < 0 {
				continue
			}
			if unique(len(items), func(other int) int {
				if was[other] >= 0 {
					return 0
				}
				return score(best, other)
			}) == i {
				was[i], taken[best], again = best, true, true
			}
		}
	}
	return was
}

// unique returns the number below n with the highest score above zero, or -1 if
// there is none or more than one.
func unique(n int, score func(int) int) int {
	best, high := -1, 0
	for i := range n {
		switch s := score(i); {
		case s > high:
			best, high = i, s
		case s == high:
			best = -1
		}
	}
	return best
}

// closest returns the one of the old entries that has the most words of item,
// or -1. It only chooses which entry stays whole, never which picture goes where.
func closest(item []byte, olds []json.RawMessage, among []int) int {
	words := func(raw []byte) map[string]bool {
		found := map[string]bool{}
		for mark := range marks(raw) {
			if text, ok := strings.CutPrefix(mark, "text:"); ok {
				for _, word := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
					if utf8.RuneCountInString(word) > 3 {
						found[word] = true
					}
				}
			}
		}
		return found
	}
	mine := words(item)
	best := unique(len(among), func(i int) (n int) {
		for word := range words(olds[among[i]]) {
			if mine[word] {
				n++
			}
		}
		return n
	})
	if best < 0 {
		return -1
	}
	return among[best]
}
