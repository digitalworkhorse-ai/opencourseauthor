package h5p_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

// A part whose library is not there, written as no encoder would write it, so
// that every changed byte shows.
func unknownPart(text, author string) string {
	return `{ "library": "H5P.MultiChoice 1.99", "params": {"question":"<p>` + text + `<\/p>","list":[{"library":"H5P.Text 1.1","params":{},"metadata":{"authors":[{"name":"` + author + `"}]}}]},` +
		` "subContentId": "id-` + text + `", "metadata": {"title":"T & <b>","authors":[{"name":"` + author + `"}]} }`
}

const bareName = `{"library":"H5P.MultiChoice 1.99"}`

func column(parts ...string) string {
	for i, part := range parts {
		parts[i] = `{"content":` + part + `,"useSeparator":"auto"}`
	}
	return `[` + strings.Join(parts, ",") + `]`
}

const textPart = `{"library":"H5P.AdvancedText 1.1","params":{"text":"<p>A</p>"}}`

func TestBriefUnknownPart(t *testing.T) {
	all := realTypes(t)
	lib := newest(t, all, "H5P.Column")
	part := unknownPart("One", "Jane Doe")
	for name, content := range map[string]string{
		"part":              `{"content":` + column(part) + `}`,
		"nested":            `{"content":` + column(`{"library":"`+newest(t, all, "H5P.Column").String()+`","params":{"content":`+column(part)+`}}`) + `}`,
		"list for a part":   `{"content":[{"content":[` + part + `]}]}`,
		"object for a list": `{"content":{"a":` + part + `}}`,
		"part for a list":   `{"content":` + part + `}`,
		"list for a group":  `{"content":[[` + part + `]]}`,
		"params not object": `{"content":` + column(`{"library":"`+lib.String()+`","params":[`+part+`]}`) + `}`,
		"content a list":    `[` + part + `]`,
	} {
		brief, err := lib.Brief([]byte(content), all)
		if err != nil || strings.Contains(string(brief), "Jane") || strings.Contains(string(brief), "id-One") || !strings.Contains(string(brief), "H5P.MultiChoice 1.99") {
			t.Errorf("%s: %s %v", name, brief, err)
		}
	}
}

func TestChangeKeepsUnknownPart(t *testing.T) {
	all := realTypes(t)
	lib := newest(t, all, "H5P.Column")
	one, two := unknownPart("One", "Jane Doe"), unknownPart("Two", "John Roe")
	content := []byte(`{"content":` + column(one, textPart) + `}`)
	insert := func(path, value string) h5p.Step {
		return h5p.Step{Op: "insert", Path: path, Value: json.RawMessage(value)}
	}
	remove := func(path string) h5p.Step { return h5p.Step{Op: "remove", Path: path} }

	brief, _ := lib.Brief(content, all)
	var read map[string]json.RawMessage
	json.Unmarshal(brief, &read)
	for name, steps := range map[string][]h5p.Step{
		"whole exercise":  {set("", string(brief))},
		"list":            {set("content", string(read["content"]))},
		"another order":   {set("content", column(textPart, bareName))},
		"entry":           {set("content/0", `{"content":`+bareName+`,"useSeparator":"auto"}`)},
		"part":            {set("content/0/content", bareName)},
		"empty params":    {set("content/0/content", `{"library":"H5P.MultiChoice 1.99","params":{}}`)},
		"insert before":   {insert("content/0", `{"content":`+textPart+`}`)},
		"remove next":     {remove("content/1")},
		"moved":           {remove("content/0"), insert("content/-", `{"content":`+bareName+`}`)},
		"set after moved": {remove("content/0"), set("content", column(textPart, bareName))},
	} {
		next, err := lib.Change(content, steps, "de", all)
		if err != nil || strings.Count(string(next), one) != 1 {
			t.Errorf("%s: %s %v", name, next, err)
		}
	}

	both := []byte(`{"content":` + column(one, two) + `}`)
	for name, steps := range map[string][]h5p.Step{
		"both":          {set("content", column(bareName, bareName))},
		"one removed":   {remove("content/0"), set("content", column(bareName))},
		"one as before": {set("content/1/content", bareName)},
	} {
		next, err := lib.Change(both, steps, "de", all)
		if err != nil || !strings.Contains(string(next), two) || strings.Contains(string(next), one) == (name == "one removed") {
			t.Errorf("%s: %s %v", name, next, err)
		}
	}

	for name, steps := range map[string][]h5p.Step{
		"which one":  {set("content", column(bareName))},
		"copy":       {insert("content/-", `{"content":`+bareName+`}`)},
		"twice":      {set("content", column(bareName, bareName, bareName))},
		"new params": {set("content/0/content", `{"library":"H5P.MultiChoice 1.99","params":{"question":"X"}}`)},
		"new":        {set("content/0/content", `{"library":"H5P.MultiChoice 1.98"}`)},
	} {
		content := content
		if slices.Contains([]string{"which one", "twice"}, name) {
			content = both
		}
		if next, err := lib.Change(content, steps, "de", all); err == nil {
			t.Errorf("%s: accepted %s", name, next)
		}
	}
}
