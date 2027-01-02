package h5p

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Step is one change that an assistant proposes. Nothing in it is trusted.
type Step struct {
	Op    string          // set, insert or remove
	Path  string          // for example "answers/0/text"
	Value json.RawMessage // not for remove
}

// Change returns the content after all steps. Every value must fit the form of
// the content type. What no step names keeps its exact bytes, and a rewritten
// part its subContentId and metadata if it is clear which one it was. files are
// new pictures that the steps may use.
func (l *Library) Change(content []byte, steps []Step, language string, all Libraries, files ...map[string]any) ([]byte, error) {
	before, err := decode(content)
	if err != nil {
		return nil, err
	}
	c := changer{doc: content, language: language, all: all, media: map[string]any{}, unknown: unknownParts(content, all), made: map[string]origin{}}
	c.findMedia(before)
	for _, file := range files {
		c.findMedia(file)
	}
	missing := cutter{filesIn(content)}
	for i, step := range steps {
		was := c.doc
		if err := c.apply(l, step); err != nil {
			return nil, fmt.Errorf("step %d, %s %q: %w", i+1, step.Op, step.Path, err)
		}
		if missing.loses(l.MachineName, step.Value, was, c.doc) {
			c.doc = was
		}
	}
	// Compared with the start, because one step may remove what another replaces.
	c.doc = missing.restore(content, c.doc, l.MachineName, "")
	after, err := decode(c.doc)
	if err != nil {
		return nil, err
	}
	if len(steps) > 0 {
		if err := c.place(l, after); err != nil {
			return nil, err
		}
	}
	old := problems(l, before, all)
	for _, problem := range problems(l, after, all) {
		if !slices.Contains(old, problem) {
			return nil, errors.New(problem)
		}
	}
	done, _, _ := missing.cut(c.doc, l.MachineName, "")
	return c.keepOrigins(content, done)
}

type changer struct {
	doc      []byte
	language string
	all      Libraries
	media    map[string]any // files in the content by path

	unknown []unknownPart          // parts of the content whose library is not there
	free    []unknownPart          // those that the current value may bring back
	brought map[string]unknownPart // by the text that stands for them in the value

	made map[string]origin // new parts by their subContentId
}

func (c *changer) findMedia(value any) {
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			c.findMedia(item)
		}
	case map[string]any:
		if path, ok := v["path"].(string); ok && v["mime"] != nil {
			c.media[path] = v
		}
		for _, item := range v {
			c.findMedia(item)
		}
	}
}

// place is a position in the form.
type place struct {
	field *field // nil: the fields of a library
	lib   *Library
	texts translated
}

func (c *changer) texts(lib *Library) translated {
	return translated{Fields: lib.translations().languages[c.language]}
}

func (p place) plain() place {
	for p.field != nil && p.field.Type == "group" && len(p.field.Fields) == 1 && !p.field.IsSubContent {
		p.field = &p.field.Fields[0]
		p.texts = textsAt(p.texts.Fields, 0)
	}
	return p
}

func textsAt(texts []translated, i int) translated {
	if t := at(texts, i); t != nil {
		return *t
	}
	return translated{}
}

func (c *changer) apply(main *Library, step Step) error {
	names := strings.Split(strings.Trim(step.Path, "/"), "/")
	if names[0] == "" { // the whole exercise
		var values map[string]json.RawMessage
		if step.Op != "set" || json.Unmarshal(step.Value, &values) != nil {
			return errors.New("name a field")
		}
		for _, f := range main.translations().fields { // in a fixed order
			if value, ok := values[f.Name]; ok {
				if err := c.apply(main, Step{Op: "set", Path: f.Name, Value: value}); err != nil {
					return fmt.Errorf("%s: %w", f.Name, err)
				}
				delete(values, f.Name)
			}
		}
		for name := range values {
			return fmt.Errorf("there is no field %q", name)
		}
		return nil
	}
	here := place{lib: main, texts: c.texts(main)}
	var path []any
	for i, name := range names {
		last := i == len(names)-1
		if here.field != nil && here.field.Type == "list" && here.field.Field != nil {
			count := c.count(path)
			n, err := strconv.Atoi(name)
			if name == "-" {
				n, err = count, nil
			}
			if err != nil || n < 0 || n > count || n == count && !(last && step.Op == "insert") {
				return fmt.Errorf("%q is no position in a list of %d", name, count)
			}
			list := here
			here = place{field: here.field.Field}
			if list.texts.Field != nil {
				here.texts = *list.texts.Field
			}
			here = here.plain()
			if last && step.Op != "set" {
				return c.splice(list.field, here, path, n, step)
			}
			path = append(path, n)
			continue
		}
		next, err := c.child(here, name, path)
		if err != nil {
			return err
		}
		here = next
		path = append(path, name)
	}
	if step.Op != "set" {
		return errors.New("only entries of a list can be inserted or removed")
	}
	value, err := decode(step.Value)
	if err != nil {
		return errors.New("the value is not valid JSON")
	}
	raw, err := c.fitted(here, value, path)
	if err != nil {
		return err
	}
	return c.write(path, raw)
}

func (c *changer) child(here place, name string, path []any) (place, error) {
	var fields []field
	switch {
	case here.lib != nil:
		fields = here.lib.translations().fields
	case here.field.Type == "group":
		fields = here.field.Fields
	case here.field.Type == "library" && name == "params":
		var part struct {
			Library string `json:"library"`
		}
		if start, end, err := locate(c.doc, path); err == nil {
			json.Unmarshal(c.doc[start:end], &part)
		}
		lib := c.all[part.Library]
		if lib == nil {
			return place{}, errors.New("there is nothing in this place yet")
		}
		return place{lib: lib, texts: c.texts(lib)}, nil
	}
	for i := range fields {
		if fields[i].Name == name {
			return place{field: &fields[i], texts: textsAt(here.texts.Fields, i)}.plain(), nil
		}
	}
	return place{}, fmt.Errorf("there is no field %q", name)
}

func (c *changer) list(path []any) []json.RawMessage {
	var items []json.RawMessage
	if start, end, err := locate(c.doc, path); err == nil {
		json.Unmarshal(c.doc[start:end], &items)
	}
	return items
}

func (c *changer) count(path []any) int { return len(c.list(path)) }

// splice inserts or removes an entry. The others keep their bytes.
func (c *changer) splice(list *field, entry place, path []any, n int, step Step) error {
	items := c.list(path)
	switch step.Op {
	case "insert":
		value, err := decode(step.Value)
		if err != nil {
			return errors.New("the value is not valid JSON")
		}
		raw, err := c.fitted(entry, value, nil)
		if err != nil {
			return err
		}
		items = slices.Insert(items, n, json.RawMessage(raw))
	case "remove":
		items = slices.Delete(items, n, n+1)
	default:
		return errors.New("unknown operation")
	}
	if err := counts(list, len(items)); err != nil {
		return err
	}
	parts := make([][]byte, len(items))
	for i, item := range items {
		parts[i] = item
	}
	return c.write(path, slices.Concat([]byte("["), bytes.Join(parts, []byte(",")), []byte("]")))
}

func counts(list *field, n int) error {
	if list.Max != nil && n > int(*list.Max) {
		return fmt.Errorf("at most %v entries", *list.Max)
	}
	if list.Min != nil && n < int(*list.Min) {
		return fmt.Errorf("at least %v entries", *list.Min)
	}
	return nil
}

func (c *changer) set(path []any, value any) error {
	raw, err := encode(value)
	if err != nil {
		return err
	}
	return c.write(path, raw)
}

// write makes the objects around a value that does not exist yet.
func (c *changer) write(path []any, raw []byte) error {
	for len(path) > 1 {
		if _, _, err := locate(c.doc, path[:len(path)-1]); err == nil {
			break
		}
		name, ok := path[len(path)-1].(string)
		if !ok {
			return fmt.Errorf("%v not found", path)
		}
		key, _ := json.Marshal(name)
		raw = slices.Concat([]byte("{"), key, []byte(":"), raw, []byte("}"))
		path = path[:len(path)-1]
	}
	next, err := replace(c.doc, path, raw)
	if err == nil {
		c.doc = next
	}
	return err
}

// encode keeps the signs of HTML readable, as H5P does.
func encode(value any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	err := enc.Encode(value)
	return bytes.TrimSpace(out.Bytes()), err
}

// fit checks a value against the form and adds the defaults it leaves out.
func (c *changer) fit(here place, value any) (any, error) {
	if here.lib != nil {
		return c.fitObject(here.lib.translations().fields, here.texts.Fields, value)
	}
	f := here.field
	if f.media() {
		return c.fitMedia(f, value)
	}
	switch f.Type {
	case "group":
		return c.fitObject(f.Fields, here.texts.Fields, value)
	case "list":
		items, ok := value.([]any)
		if !ok || f.Field == nil {
			return nil, errors.New("this is a list")
		}
		entry := place{field: f.Field}
		if here.texts.Field != nil {
			entry.texts = *here.texts.Field
		}
		entry = entry.plain()
		fitted := make([]any, len(items))
		for i, item := range items {
			var err error
			if fitted[i], err = c.fit(entry, item); err != nil {
				return nil, fmt.Errorf("entry %d: %w", i, err)
			}
		}
		return fitted, counts(f, len(items))
	case "library":
		return c.fitPart(f, value)
	case "boolean":
		switch value {
		case true, "true":
			return true, nil
		case false, "false":
			return false, nil
		}
		return nil, errors.New("this is true or false")
	case "number":
		n, err := strconv.ParseFloat(fmt.Sprint(value), 64)
		if err != nil {
			return nil, errors.New("this is a number")
		}
		if f.Min != nil && n < float64(*f.Min) || f.Max != nil && n > float64(*f.Max) {
			return nil, errors.New("the number is out of range")
		}
		return json.Number(strconv.FormatFloat(n, 'f', -1, 64)), nil
	case "select":
		text := fmt.Sprint(value)
		var usual string // some content types have a default that is no choice
		json.Unmarshal(f.Default, &usual)
		if values := f.choices(); len(values) > 0 && !slices.Contains(values, text) && (text != usual || usual == "") {
			return nil, fmt.Errorf("choose one of %s", strings.Join(values, ", "))
		}
		return plainText(text), nil
	case "text":
		text, ok := value.(string)
		if n, isNumber := value.(json.Number); isNumber {
			text, ok = n.String(), true
		}
		if !ok {
			return nil, errors.New("this is a text")
		}
		if f.formatted() {
			return safeHTML(text, f.Tags), nil
		}
		return plainText(text), nil
	}
	return nil, fmt.Errorf("a %s cannot be written", f.Type)
}

func (c *changer) fitObject(fields []field, texts []translated, value any) (any, error) {
	given, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("this is an object")
	}
	fitted := object(fields, texts)
	left := len(given)
	for i := range fields {
		v, ok := given[fields[i].Name]
		if !ok {
			continue
		}
		left--
		if v == nil {
			continue
		}
		v, err := c.fit(place{field: &fields[i], texts: textsAt(texts, i)}.plain(), v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", fields[i].Name, err)
		}
		fitted[fields[i].Name] = v
	}
	if left > 0 {
		for name := range given {
			if !slices.ContainsFunc(fields, func(f field) bool { return f.Name == name }) {
				return nil, fmt.Errorf("there is no field %q", name)
			}
		}
	}
	return fitted, nil
}

// fitMedia accepts only files that are already in the content.
func (c *changer) fitMedia(f *field, value any) (any, error) {
	if items, ok := value.([]any); ok && (f.Type == "video" || f.Type == "audio") {
		fitted := make([]any, len(items)) // several versions of one recording
		for i, item := range items {
			var err error
			if fitted[i], err = c.known(f, item); err != nil {
				return nil, err
			}
		}
		return fitted, nil
	}
	known, err := c.known(f, value)
	if err == nil && (f.Type == "video" || f.Type == "audio") {
		return []any{known}, nil
	}
	return known, err
}

func (c *changer) known(f *field, value any) (any, error) {
	path, _ := value.(string)
	if v, ok := value.(map[string]any); ok {
		path, _ = v["path"].(string)
	}
	if known, ok := c.media[path].(map[string]any); ok && strings.HasPrefix(fmt.Sprint(known["mime"]), f.Type+"/") {
		return known, nil
	}
	return nil, fmt.Errorf("this %s does not exist, leave it out", f.Type)
}

func (c *changer) fitPart(f *field, value any) (any, error) {
	given, _ := value.(map[string]any)
	name, _ := given["library"].(string)
	if token, ok := c.bring(name, given); ok {
		return token, nil
	}
	var lib *Library
	for _, choice := range f.choices() {
		if choice == name || strings.HasPrefix(choice, name+" ") && name != "" {
			lib = c.all[choice]
		}
	}
	if lib == nil || slices.Contains(unwritable, lib.MachineName) {
		return nil, fmt.Errorf("%q cannot be used here", name)
	}
	params, ok := given["params"]
	if !ok {
		params = map[string]any{}
	}
	fitted, err := c.fitObject(lib.translations().fields, c.texts(lib).Fields, params)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", lib.MachineName, err)
	}
	id := newID()
	c.made[id] = origin{}
	return map[string]any{
		"library": lib.String(), "params": fitted, "subContentId": id,
		"metadata": map[string]any{"contentType": lib.Title, "license": "U", "title": lib.Title, "authors": []any{}, "changes": []any{}},
	}, nil
}

func newID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// H5P stores text without formatting like this.
var plainText = func() func(string) string {
	signs := strings.NewReplacer("<", "&lt;", ">", "&gt;", "'", "&#039;", `"`, "&quot;")
	known := strings.NewReplacer("&lt;", "<", "&gt;", ">", "&#039;", "'", "&#39;", "'", "&quot;", `"`)
	return func(text string) string { return signs.Replace(known.Replace(text)) }
}()

var (
	tagPattern  = regexp.MustCompile(`^<(/?)([a-zA-Z][a-zA-Z0-9]*)(?:\s[^<>]*)?/?>`)
	linkPattern = regexp.MustCompile(`(?i)\shref\s*=\s*"(https?://[^"\s<>]+|mailto:[^"\s<>]+)"`)
)

// allTags adds what the content types do not name, but H5P allows as well.
func allTags(tags []string) []string {
	all := slices.Concat(tags, []string{"p", "br", "strong", "em"})
	if slices.Contains(tags, "ul") || slices.Contains(tags, "ol") {
		all = append(all, "li")
	}
	if slices.Contains(tags, "dl") {
		all = append(all, "dt", "dd")
	}
	if slices.Contains(tags, "table") {
		all = append(all, "thead", "tbody", "tfoot", "tr", "th", "td")
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// safeHTML keeps the allowed tags without their attributes, except links. All
// other signs become text.
func safeHTML(text string, tags []string) string {
	tags = allTags(tags)
	allowed := func(name string) bool {
		return !slices.Contains([]string{"script", "style", "iframe", "object", "embed", "svg", "math", "form"}, name) &&
			slices.Contains(tags, name)
	}
	var out strings.Builder
	var open []string
	for text != "" {
		i := strings.IndexByte(text, '<')
		if i < 0 {
			i = len(text)
		}
		out.WriteString(strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(html.UnescapeString(text[:i])))
		if text = text[i:]; text == "" {
			break
		}
		m := tagPattern.FindStringSubmatch(text)
		if m == nil {
			out.WriteString("&lt;")
			text = text[1:]
			continue
		}
		text = text[len(m[0]):]
		name := strings.ToLower(m[2])
		switch {
		case !allowed(name):
		case name == "br" || name == "hr":
			out.WriteString("<" + name + ">")
		case m[1] == "":
			out.WriteString("<" + name)
			if link := linkPattern.FindStringSubmatch(m[0]); name == "a" && link != nil {
				out.WriteString(` href="` + link[1] + `"`)
			}
			out.WriteString(">")
			open = append(open, name)
		default:
			// Close what is still open inside, and ignore what was never open.
			if at := slices.Index(open, name); at >= 0 {
				for len(open) > 0 {
					last := open[len(open)-1]
					open = open[:len(open)-1]
					out.WriteString("</" + last + ">")
					if last == name {
						break
					}
				}
			}
		}
	}
	for _, name := range slices.Backward(open) {
		out.WriteString("</" + name + ">")
	}
	return out.String()
}

// problems finds exercises that learners could not solve.
func problems(lib *Library, content any, all Libraries) []string {
	var found []string
	var check func(name string, params any)
	check = func(name string, params any) {
		values, _ := params.(map[string]any)
		kind, _, _ := strings.Cut(name, " ")
		switch kind {
		case "H5P.MultiChoice":
			answers, _ := values["answers"].([]any)
			correct := slices.ContainsFunc(answers, func(a any) bool {
				answer, _ := a.(map[string]any)
				return answer["correct"] == true
			})
			if len(answers) < 2 || !correct {
				found = append(found, fmt.Sprintf("H5P.MultiChoice %q needs two answers or more and a correct one", fmt.Sprint(values["question"])))
			}
		case "H5P.Image", "H5P.Video", "H5P.Audio":
			if values["file"] == nil && values["sources"] == nil && values["files"] == nil {
				found = append(found, kind+" has no file, leave this part out")
			}
		case "H5P.MemoryGame", "H5P.ImagePair", "H5P.ImageSequencing", "H5P.ImageHotspots", "H5P.GuessTheAnswer":
			missing := func(value any, names ...string) {
				if name, _ := dig(value, append(names, "path")...).(string); name == "" {
					raw, _ := json.Marshal(value) // so that it is not taken for an old one
					found = append(found, kind+" needs a picture in "+strings.Join(names, "/")+", missing in "+string(raw[:min(len(raw), 200)]))
				}
			}
			for list, names := range map[string][]string{"cards": {"image"}, "sequenceImages": {"image"}} {
				entries, _ := values[list].([]any)
				for _, entry := range entries {
					missing(entry, names...)
				}
			}
			if kind == "H5P.ImageHotspots" {
				missing(values, "image")
			}
			if kind == "H5P.GuessTheAnswer" && values["media"] == nil {
				missing(values, "media")
			}
		case "H5P.Blanks", "H5P.DragText", "H5P.MarkTheWords":
			raw, _ := encode(values)
			if n := bytes.Count(raw, []byte("*")); n == 0 || n%2 != 0 {
				found = append(found, fmt.Sprintf("%s %q needs words between stars, for example *word*", kind, fmt.Sprint(values["text"], values["taskDescription"])))
			}
		}
		walkParts(params, check)
	}
	check(lib.String(), content)
	return found
}

func walkParts(value any, found func(string, any)) {
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			walkParts(item, found)
		}
	case map[string]any:
		if name, ok := v["library"].(string); ok {
			found(name, v["params"])
			return
		}
		for _, item := range v {
			walkParts(item, found)
		}
	}
}
