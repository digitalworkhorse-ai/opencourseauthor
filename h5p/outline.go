package h5p

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Outline describes the fields of a content type and of everything that can be
// put into it, as short text for an assistant. Fields that nobody needs to
// write are left out, such as the texts of buttons.
func (l *Library) Outline(all Libraries) string {
	var out strings.Builder
	seen := map[string]bool{l.String(): true}
	waiting := []*Library{l}
	for len(waiting) > 0 {
		lib := waiting[0]
		waiting = waiting[1:]
		fmt.Fprintf(&out, "\n%s (%s)\n", lib, lib.Title)
		if advice := advices[lib.MachineName]; advice != "" {
			fmt.Fprintf(&out, "  %s\n", advice)
		}
		for _, f := range lib.translations().fields {
			outline(&out, f, 1, all, func(name string) {
				if part := all[name]; part != nil && !seen[name] {
					seen[name] = true
					waiting = append(waiting, part)
				}
			})
		}
	}
	return out.String()
}

// An assistant cannot make these new, because they need places on a picture, a
// video or somebody else's page. It can still change their texts.
var unwritable = []string{"H5P.DragQuestion", "H5P.ImageHotspotQuestion", "H5P.InteractiveVideo", "H5P.MultiMediaChoice", "H5P.TwitterUserFeed", "H5P.IFrameEmbed"}

// What the form does not say.
var advices = map[string]string{
	"H5P.CoursePresentation": "The program finds the place of everything on a slide. The first element of a slide is an H5P.AdvancedText with nothing but <h2>heading</h2>. " +
		"Below it one or two elements: a text of at most 50 words with only <p> and <ul>, or one question. Never leave a slide without them. " +
		"If there is already a slide with only the title, keep it as the first one and write a fitting title. Leave keywords out.",
	"H5P.ImageHotspots": "You do not see the picture. Leave position out, the program puts the points into rows on the picture. " +
		"Say in the note that the points still have to be moved to the right places. Each point has a header and one H5P.Text.",
	"H5P.MemoryGame":       "Every card needs a picture. Two equal cards make a pair, leave match out unless the task asks for two different pictures.",
	"H5P.ImagePair":        "Every card needs image and match: two different pictures that belong together, such as an animal and what it eats.",
	"H5P.ImageSequencing":  "Every entry needs a picture and a description that says which step it shows. Write them in the right order, the program mixes them.",
	"H5P.InteractiveVideo": "The program finds the place of everything on the video. You do not see the video, so only use times that the task, the content or subtitles in the MATERIAL name. Without a video there is no exercise: take one from the MATERIAL for interactiveVideo/video/files.",
}

// written tells whether an assistant should know the field.
func (f *field) written() bool {
	switch {
	case f.Common, f.Widget == "none", f.Widget == "colorSelector", f.Type == "file":
		return false
	case f.Type == "text" && f.Importance == "low":
		return !given(f.Default) || string(f.Default) == `""`
	}
	return true
}

func (f *field) media() bool {
	return f.Type == "image" || f.Type == "audio" || f.Type == "video" || f.Type == "file"
}

func (f *field) formatted() bool { return f.Widget == "html" || len(f.Tags) > 0 }

// plain follows groups that H5P stores without the object around them.
func (f *field) plain() *field {
	for f.Type == "group" && len(f.Fields) == 1 && !f.IsSubContent {
		f = &f.Fields[0]
	}
	return f
}

// choices returns the values of a select or the names of the libraries.
func (f *field) choices() []string {
	var names []string
	if json.Unmarshal(f.Options, &names) == nil {
		return names
	}
	var values []struct {
		Value any `json:"value"`
	}
	names = nil
	json.Unmarshal(f.Options, &values) // some lists are only made in the H5P editor
	for _, v := range values {
		names = append(names, fmt.Sprint(v.Value))
	}
	return names
}

func outline(out *strings.Builder, f field, depth int, all Libraries, used func(string)) {
	if !f.written() {
		return
	}
	fmt.Fprintf(out, "%s%s: ", strings.Repeat("  ", depth), f.Name)
	outlineType(out, *f.plain(), f, depth, all, used)
}

func outlineType(out *strings.Builder, f, named field, depth int, all Libraries, used func(string)) {
	about := func() {
		text := strings.Join(strings.Fields(named.Label+". "+named.Description), " ")
		if text = strings.Trim(text, ". "); text != "" {
			if letters := []rune(text); len(letters) > 200 {
				text = string(letters[:200]) + "…"
			}
			fmt.Fprintf(out, " (%s)", text)
		}
		if named.Optional {
			out.WriteString(" optional")
		}
		out.WriteString("\n")
	}
	switch {
	case f.media():
		if f.Type == "image" {
			out.WriteString(`image, {"search": "words"} finds one`)
		} else {
			fmt.Fprintf(out, "%s, only one that is already there or named in the MATERIAL", f.Type)
		}
		about()
	case f.Type == "group":
		out.WriteString("object")
		about()
		for _, inner := range f.Fields {
			outline(out, inner, depth+1, all, used)
		}
	case f.Type == "list" && f.Field != nil:
		out.WriteString("list")
		if f.Min != nil {
			fmt.Fprintf(out, ", at least %v", *f.Min)
		}
		if f.Max != nil {
			fmt.Fprintf(out, ", at most %v", *f.Max)
		}
		about()
		fmt.Fprintf(out, "%seach: ", strings.Repeat("  ", depth+1))
		outlineType(out, *f.Field.plain(), *f.Field, depth+1, all, used)
	case f.Type == "library":
		var names []string
		for _, name := range f.choices() {
			if all[name] != nil {
				if !slices.Contains(unwritable, all[name].MachineName) {
					names = append(names, name)
				}
				used(name)
			}
		}
		fmt.Fprintf(out, "part {\"library\": one of %s, \"params\": its fields}", strings.Join(names, " | "))
		about()
	case f.Type == "select":
		if values := f.choices(); len(values) > 0 && len(values) < 30 {
			fmt.Fprintf(out, "one of %s", strings.Join(values, " | "))
		} else {
			out.WriteString("text")
		}
		about()
	case f.Type == "number":
		out.WriteString("number")
		if f.Min != nil && f.Max != nil {
			fmt.Fprintf(out, " %v to %v", *f.Min, *f.Max)
		}
		about()
	case f.formatted():
		tags := allTags(f.Tags)
		fmt.Fprintf(out, "HTML with %s", strings.Join(tags, " "))
		about()
	default:
		out.WriteString(f.Type)
		about()
	}
}

// Brief returns the content without the fields that Outline leaves out.
func (l *Library) Brief(content []byte, all Libraries) (json.RawMessage, error) {
	value, err := decode(content)
	if err != nil {
		return nil, err
	}
	return json.Marshal(briefObject(l.translations().fields, value, all))
}

func briefObject(fields []field, value any, all Libraries) any {
	object, ok := value.(map[string]any)
	if !ok {
		return bare(value)
	}
	short := map[string]any{}
	for _, f := range fields {
		if v, ok := object[f.Name]; ok && f.written() {
			short[f.Name] = brief(*f.plain(), v, all)
		}
	}
	return short
}

func brief(f field, value any, all Libraries) any {
	switch v := value.(type) {
	case []any:
		if f.media() { // several versions of one recording
			items := make([]any, len(v))
			for i, item := range v {
				items[i] = brief(f, item, all)
			}
			return items
		}
		if f.Type == "list" && f.Field != nil {
			items := make([]any, len(v))
			for i, item := range v {
				items[i] = brief(*f.Field.plain(), item, all)
			}
			return items
		}
	case map[string]any:
		switch {
		case f.media():
			return map[string]any{"path": v["path"]}
		case f.Type == "group":
			return briefObject(f.Fields, v, all)
		case f.Type == "library":
			name, _ := v["library"].(string)
			if lib := all[name]; lib != nil {
				return map[string]any{"library": name, "params": briefObject(lib.translations().fields, v["params"], all)}
			}
			// Without the form, nothing tells what in it is personal.
			if _, ok := v["library"]; ok {
				return map[string]any{"library": name}
			}
		}
	}
	return bare(value)
}

// bare is for values that do not fit their field. Parts in them keep only the
// name of their library.
func bare(value any) any {
	switch v := value.(type) {
	case []any:
		items := make([]any, len(v))
		for i, item := range v {
			items[i] = bare(item)
		}
		return items
	case map[string]any:
		if _, ok := v["library"]; ok {
			name, _ := v["library"].(string)
			return map[string]any{"library": name}
		}
		short := map[string]any{}
		for key, item := range v {
			short[key] = bare(item)
		}
		return short
	}
	return value
}
