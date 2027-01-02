package h5p

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// An assistant reads neither the subContentId nor the metadata of a part, so it
// cannot write them back. A part that it rewrites gets both again from the
// original, but only if it is clear which one it was. Otherwise it is new, which
// is better than the name of another author on it.

// partAt is a part whose library is there.
type partAt struct {
	path    []any
	machine string
	object  map[string]json.RawMessage
	raw     json.RawMessage
}

// partsIn returns the parts of a value. It does not look into unknown ones.
func partsIn(raw json.RawMessage, all Libraries, path []any) (found []partAt) {
	var items []json.RawMessage
	var object map[string]json.RawMessage
	switch {
	case json.Unmarshal(raw, &items) == nil:
		for i, item := range items {
			found = append(found, partsIn(item, all, append(slices.Clone(path), i))...)
		}
	case json.Unmarshal(raw, &object) == nil:
		var name string
		if json.Unmarshal(object["library"], &name) == nil && name != "" {
			if all[name] == nil {
				return nil
			}
			machine, _, _ := strings.Cut(name, " ")
			found = []partAt{{path, machine, object, raw}}
		}
		for _, key := range slices.Sorted(maps.Keys(object)) {
			found = append(found, partsIn(object[key], all, append(slices.Clone(path), key))...)
		}
	}
	return found
}

func (p partAt) id() (id string) {
	json.Unmarshal(p.object["subContentId"], &id)
	return id
}

// key is what a part keeps while something inside of it is changed. An ID alone
// is not enough, because a file may have it on several parts. Parts with equal
// keys have the same ID and metadata, so it does not matter which one is meant.
func (p partAt) key() string {
	id, metadata := p.id(), p.object["metadata"]
	if id == "" && metadata == nil {
		return "raw " + string(p.raw)
	}
	return fmt.Sprintf("id %q metadata %s", id, metadata)
}

// origin is the original part whose place a new one has taken. direct says that
// the step named this place itself, not a list around it.
type origin struct {
	key    string // empty: none
	direct bool
}

// follow notes for the new parts in next which parts had their places in the
// value at path, which next is going to replace.
func (c *changer) follow(path []any, next []byte) {
	start, end, err := locate(c.doc, path)
	if err != nil {
		return
	}
	old := c.doc[start:end]
	before := map[string]partAt{}
	for _, p := range partsIn(old, c.all, nil) {
		before[fmt.Sprintf("%#v", p.path)] = p
	}
	// A list that has another length tells nothing about places.
	length := func(raw []byte, path []any) int {
		var items []json.RawMessage
		if start, end, err := locate(raw, path); err == nil {
			json.Unmarshal(raw[start:end], &items)
		}
		return len(items)
	}
	for _, p := range partsIn(next, c.all, nil) {
		was, ok := before[fmt.Sprintf("%#v", p.path)]
		if _, made := c.made[p.id()]; !made || !ok || was.machine != p.machine {
			continue
		}
		direct, same := true, true
		for i, step := range p.path {
			if _, index := step.(int); index {
				direct = false
				same = same && length(old, p.path[:i]) == length(next, p.path[:i])
			}
		}
		if !same {
			continue
		}
		from, made := c.made[was.id()]
		if !made {
			from = origin{was.key(), true}
		}
		c.made[p.id()] = origin{from.key, from.direct && direct}
	}
}

// look is what an assistant sees of a part, as fitting would write it.
type look struct {
	same  string          // equal for parts with the same content
	words map[string]bool // without those of an empty part
}

func (c *changer) look(p partAt) look {
	var name string
	json.Unmarshal(p.object["library"], &name)
	params, _ := decode(p.object["params"])
	texts, defaults := map[string]bool{}, map[string]bool{}
	seen := c.seen(c.all[name], params, texts, defaults)
	raw, _ := encode(seen)
	words := map[string]bool{}
	for text := range texts {
		if !defaults[text] {
			for _, word := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
				words[word] = true
			}
		}
	}
	return look{p.machine + " " + string(raw), words}
}

// seen returns the params of a part with the fields that an assistant writes. It
// collects their texts and those that an empty part has.
func (c *changer) seen(lib *Library, params any, texts, defaults map[string]bool) any {
	var group func(fields []field, in []translated, value any) any
	var one func(f field, in translated, value any) any
	group = func(fields []field, in []translated, value any) any {
		given, ok := value.(map[string]any)
		if !ok {
			return bare(value)
		}
		var empty map[string]any
		raw, _ := json.Marshal(object(fields, in))
		if decoded, err := decode(raw); err == nil {
			empty, _ = decoded.(map[string]any)
		}
		out := map[string]any{}
		for i, f := range fields {
			if !f.written() {
				continue
			}
			v := given[f.Name]
			if usual := empty[f.Name]; usual != nil {
				if text, ok := usual.(string); ok {
					defaults[readable(text)] = true
				}
				if v == nil {
					v = usual
				}
			}
			if v != nil {
				out[f.Name] = one(*f.plain(), textsAt(in, i), v)
			}
		}
		return out
	}
	one = func(f field, in translated, value any) any {
		switch {
		case f.media():
			items, ok := value.([]any)
			if !ok {
				items = []any{value}
			}
			paths := []any{}
			for _, item := range items {
				if file, ok := item.(map[string]any); ok {
					item = file["path"]
				}
				paths = append(paths, item)
			}
			return paths
		case f.Type == "group":
			return group(f.Fields, in.Fields, value)
		case f.Type == "list" && f.Field != nil:
			items, ok := value.([]any)
			if !ok {
				break
			}
			var entry translated
			if in.Field != nil {
				entry = *in.Field
			}
			out := make([]any, len(items))
			for i, item := range items {
				out[i] = one(*f.Field.plain(), entry, item)
			}
			return out
		case f.Type == "library":
			part, _ := value.(map[string]any)
			name, _ := part["library"].(string)
			machine, _, _ := strings.Cut(name, " ")
			if inner := c.all[name]; inner != nil {
				return map[string]any{"library": machine, "params": c.seen(inner, part["params"], texts, defaults)}
			}
		case f.Type == "boolean":
			return fmt.Sprint(value) == "true"
		case f.Type == "number":
			if n, err := strconv.ParseFloat(fmt.Sprint(value), 64); err == nil {
				return n
			}
		case f.Type == "text" || f.Type == "select":
			text := fmt.Sprint(value)
			// Until it stays the same, as the assistant gets what was fitted before.
			for range 4 {
				if f.Type == "text" && f.formatted() {
					text = safeHTML(text, f.Tags)
				} else {
					text = plainText(text)
				}
			}
			if f.Type == "text" {
				texts[readable(text)] = true
			}
			return text
		}
		return bare(value)
	}
	return group(lib.translations().fields, c.texts(lib).Fields, params)
}

// readable is a text without its formatting.
func readable(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(plainText(anyTag.ReplaceAllString(text, " "))), " "))
}

// alike is the share of the words of two parts that both have.
func alike(a, b look) float64 {
	both := 0
	for word := range a.words {
		if b.words[word] {
			both++
		}
	}
	if both == 0 {
		return 0
	}
	return float64(both) / float64(len(a.words)+len(b.words)-both)
}

// keepOrigins gives the rewritten parts in done the subContentId and metadata of
// the originals in content. It decides after all steps, because one step may
// bring back what another has taken out.
func (c *changer) keepOrigins(content, done []byte) ([]byte, error) {
	olds := partsIn(content, c.all, nil)
	var news []partAt
	var others []partAt // those that no step has rewritten
	for _, p := range partsIn(done, c.all, nil) {
		if _, made := c.made[p.id()]; made {
			news = append(news, p)
		} else {
			others = append(others, p)
		}
	}
	if len(news) == 0 {
		return done, nil
	}
	taken := make([]bool, len(olds))
	used := map[string]bool{}
	for _, p := range others {
		used[p.id()] = true
	}
	// Those that are still byte for byte there claim their originals first, then
	// those with changes inside.
	unchanged := func(old, p partAt) bool { return bytes.Equal(old.raw, p.raw) }
	changed := func(old, p partAt) bool { return old.key() == p.key() }
	for _, is := range []func(old, p partAt) bool{unchanged, changed} {
		others = slices.DeleteFunc(others, func(p partAt) bool {
			for o, old := range olds {
				if !taken[o] && is(old, p) {
					taken[o] = true
					return true
				}
			}
			return false
		})
	}
	before, after := make([]look, len(olds)), make([]look, len(news))
	inOld, inNew := map[string]bool{}, map[string]bool{}
	for o, old := range olds {
		before[o] = c.look(old)
		inOld[before[o].same] = true
	}
	for n, p := range news {
		after[n] = c.look(p)
		inNew[after[n].same] = true
	}
	was := slices.Repeat([]int{-1}, len(news))
	pair := func(n, o int) { was[n], taken[o] = o, true }
	from := func(n int) origin { return c.made[news[n].id()] }
	named := func(n, o int) bool { return from(n).key == olds[o].key() }

	// The same content in the place that a step named.
	for n := range news {
		for o := range olds {
			if was[n] < 0 && !taken[o] && from(n).direct && named(n, o) && before[o].same == after[n].same {
				pair(n, o)
			}
		}
	}
	// The same content somewhere else. If some of several equal parts are gone,
	// nobody can tell which ones.
	for n := range news {
		var equal, free []int
		for m := range news {
			if was[m] < 0 && after[m].same == after[n].same {
				equal = append(equal, m)
			}
		}
		for o := range olds {
			if !taken[o] && before[o].same == after[n].same {
				free = append(free, o)
			}
		}
		if was[n] >= 0 || len(free) > len(equal) {
			continue
		}
		free = slices.DeleteFunc(free, func(o int) bool {
			i := slices.IndexFunc(equal, func(m int) bool { return was[m] < 0 && named(m, o) })
			if i >= 0 {
				pair(equal[i], o)
			}
			return i >= 0
		})
		for _, m := range equal {
			if was[m] < 0 && len(free) > 0 {
				pair(m, free[0])
				free = free[1:]
			}
		}
	}
	// Changed content in its place. In a rewritten list half of the words must
	// still be there, and no other part may fit as well.
	const some, half = 1.0 / 3, 0.5
	for n := range news {
		for o := range olds {
			if was[n] >= 0 || taken[o] || !named(n, o) || inOld[after[n].same] || inNew[before[o].same] {
				continue
			}
			score := alike(before[o], after[n])
			rival := func(other float64) bool { return other >= some && other >= score }
			clear := from(n).direct || score >= half
			for i := range olds {
				clear = clear && (i == o || olds[i].machine != news[n].machine || !rival(alike(before[i], after[n])))
			}
			for i := range news {
				clear = clear && (i == n || news[i].machine != olds[o].machine || !rival(alike(before[o], after[i])))
			}
			if clear {
				pair(n, o)
			}
		}
	}
	// Inner parts first, so that the outer ones take them along.
	order := make([]int, len(news))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(len(news[b].path), len(news[a].path)) })
	for _, n := range order {
		if was[n] < 0 {
			continue
		}
		old := olds[was[n]]
		start, end, err := locate(done, news[n].path)
		if err != nil {
			return nil, err
		}
		var now map[string]json.RawMessage
		if err := json.Unmarshal(done[start:end], &now); err != nil {
			return nil, err
		}
		// Put together by hand, because encoding would change their bytes.
		id := old.object["subContentId"]
		if old.id() != "" && used[old.id()] {
			id = now["subContentId"]
		}
		used[old.id()] = true
		var part bytes.Buffer
		for _, entry := range []struct {
			name  string
			value json.RawMessage
		}{{"library", now["library"]}, {"metadata", old.object["metadata"]}, {"params", now["params"]}, {"subContentId", id}} {
			if entry.value != nil {
				fmt.Fprintf(&part, `,"%s":%s`, entry.name, entry.value)
			}
		}
		done = slices.Concat(done[:start], []byte("{"), part.Bytes()[1:], []byte("}"), done[end:])
	}
	return done, nil
}
