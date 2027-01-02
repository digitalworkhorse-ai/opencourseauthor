package h5p_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

// Written as no encoder would write it, so that every changed byte shows.
func credits(author string) string {
	return `{ "title": "T & <b>", "license": "CC BY", "authors": [{"name":"` + author + `","role":"Author"}] }`
}

type quiz struct {
	t       *testing.T
	all     h5p.Libraries
	lib     *h5p.Library
	version string // of the questions
}

func newQuiz(t *testing.T) quiz {
	all := realTypes(t)
	lib := newest(t, all, "H5P.QuestionSet")
	i := slices.IndexFunc(lib.Parts(), func(name string) bool { return strings.HasPrefix(name, "H5P.MultiChoice ") })
	return quiz{t, all, lib, lib.Parts()[i]}
}

// question is a part as the assistant writes it.
func (q quiz) question(text string) string {
	return `{"library":"` + q.version + `","params":{"question":"<p>` + text + `</p>","answers":[{"text":"<div>Yes, ` + text + `</div>","correct":true},{"text":"<div>No</div>","correct":false}]}}`
}

// own is a part of the file of a user. Its ID and author are called like name.
func (q quiz) own(text, name string) string {
	return strings.TrimSuffix(q.question(text), "}") + `,"subContentId":"id-` + name + `","metadata":` + credits(name) + `}`
}

func list(parts ...string) string { return "[" + strings.Join(parts, ",") + "]" }

func content(parts ...string) []byte { return []byte(`{"questions":` + list(parts...) + `}`) }

func insert(path, value string) h5p.Step {
	return h5p.Step{Op: "insert", Path: path, Value: json.RawMessage(value)}
}

func remove(path string) h5p.Step { return h5p.Step{Op: "remove", Path: path} }

// owners tells for each question whose ID and metadata it has, "" for a new one.
func (q quiz) owners(next []byte, names []string) []string {
	var read struct{ Questions []map[string]json.RawMessage }
	if err := json.Unmarshal(next, &read); err != nil {
		q.t.Fatal(err)
	}
	var owners []string
	seen := map[string]bool{}
	for _, part := range read.Questions {
		id := strings.Trim(string(part["subContentId"]), `"`)
		if seen[id] {
			q.t.Errorf("%s is there twice", id)
		}
		seen[id] = true
		owner := ""
		for _, name := range names {
			if id == "id-"+name || string(part["metadata"]) == credits(name) {
				if id != "id-"+name || string(part["metadata"]) != credits(name) {
					q.t.Errorf("only half of %s: %s %s", name, id, part["metadata"])
				}
				owner = name
			}
		}
		if owner == "" && (len(id) != 36 || !strings.Contains(string(part["metadata"]), `"license":"U"`)) {
			q.t.Errorf("not a new part: %s %s", id, part["metadata"])
		}
		owners = append(owners, owner)
	}
	return owners
}

func TestChangeKeepsOrigins(t *testing.T) {
	q := newQuiz(t)
	const france, spain, italy = "What is the capital of France", "Which river flows through Madrid", "Name a volcano near Naples"
	const france2 = "What is the capital city of France"
	A, B, C := q.own(france, "a"), q.own(spain, "b"), q.own(italy, "c")
	a, b, c := q.question(france), q.question(spain), q.question(italy)
	other := q.question("How many legs has a spider")
	all := func(parts ...string) h5p.Step { return set("questions", list(parts...)) }
	abc := content(A, B, C)
	for _, test := range []struct {
		name  string
		from  []byte
		steps []h5p.Step
		want  string // the owner of each question, - for new
	}{
		{"the same list", abc, []h5p.Step{all(a, b, c)}, "a b c"},
		{"moved", abc, []h5p.Step{all(c, a, b)}, "c a b"},
		{"the whole exercise", abc, []h5p.Step{set("", `{"questions":`+list(c, a, b)+`}`)}, "c a b"},
		{"changed in a list", abc, []h5p.Step{all(a, q.question("Which river flows through the city of Madrid"), c)}, "a b c"},
		{"changed in place", abc, []h5p.Step{set("questions/1", other)}, "a b c"},
		{"changed twice", abc, []h5p.Step{set("questions/1", other), set("questions/1", q.question("Why"))}, "a b c"},
		{"inside and then whole", abc, []h5p.Step{set("questions/0/params/question", `"Other"`), set("questions/0", other)}, "a b c"},
		{"swapped", abc, []h5p.Step{set("questions/0", b), set("questions/1", a)}, "b a c"},
		{"swapped and changed", abc, []h5p.Step{set("questions/0", q.question(spain+" now")), set("questions/1", q.question(france2))}, "- - c"},
		{"list reordered and changed", abc, []h5p.Step{all(q.question(spain+" now"), q.question(france2), c)}, "- - c"},
		{"one replaced in a list", abc, []h5p.Step{all(a, other, c)}, "a - c"},
		{"one removed", abc, []h5p.Step{all(a, c)}, "a c"},
		{"one removed, one changed", abc, []h5p.Step{all(q.question(france2), c)}, "- c"},
		{"one added", abc, []h5p.Step{all(other, a, b, c)}, "- a b c"},
		{"removed and inserted", abc, []h5p.Step{remove("questions/0"), insert("questions/0", q.question(france2))}, "- b c"},
		{"moved by steps", abc, []h5p.Step{remove("questions/0"), insert("questions/-", a)}, "b c a"},
		{"set after moved", abc, []h5p.Step{remove("questions/0"), all(b, c, a)}, "b c a"},
		{"set over a removed one", abc, []h5p.Step{remove("questions/0"), set("questions/1", a)}, "b a"},
		{"set after shift", abc, []h5p.Step{remove("questions/0"), set("questions/0", q.question(spain+" now"))}, "b c"},
		{"insert shifts", abc, []h5p.Step{insert("questions/0", other), set("questions/1", q.question(france2))}, "- a b c"},
		{"a copy", abc, []h5p.Step{set("questions/1", a), remove("questions/2")}, "a -"},
		{"a copy that is changed", abc, []h5p.Step{set("questions/1", q.question(france2))}, "a - c"},
		{"another copy", abc, []h5p.Step{insert("questions/-", a)}, "a b c -"},
		{"equal parts", content(q.own(france, "a"), q.own(france, "b")), []h5p.Step{all(a, a)}, "a b"},
		{"one of equal parts gone", content(q.own(france, "a"), q.own(france, "b")), []h5p.Step{all(a)}, "-"},
		{"one of equal parts replaced", content(q.own(france, "a"), q.own(france, "b")), []h5p.Step{all(a, other)}, "- -"},
		{"one of equal parts set", content(q.own(france, "a"), q.own(france, "b")), []h5p.Step{remove("questions/0"), set("questions/0", a)}, "b"},
	} {
		next, err := q.lib.Change(test.from, test.steps, "en", q.all)
		if err != nil {
			t.Errorf("%s: %v", test.name, err)
			continue
		}
		got := q.owners(next, []string{"a", "b", "c"})
		for i := range got {
			got[i] = cmp(got[i], "-")
		}
		if strings.Join(got, " ") != test.want {
			t.Errorf("%s: %v, want %s", test.name, got, test.want)
		}
	}
}

func cmp(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

// What is missing in the original is not made up.
func TestChangeAddsNoOrigin(t *testing.T) {
	q := newQuiz(t)
	next, err := q.lib.Change(content(q.question("One")), []h5p.Step{set("questions", list(q.question("One")))}, "en", q.all)
	if err != nil || strings.Contains(string(next), "subContentId") || strings.Contains(string(next), "metadata") {
		t.Error(string(next), err)
	}
}

// The assistant may leave the version out, then the part gets the usual one.
func TestChangeKeepsOriginOfOtherVersion(t *testing.T) {
	q := newQuiz(t)
	other := strings.Replace(q.question("One"), q.version, "H5P.MultiChoice", 1)
	next, err := q.lib.Change(content(q.own("One", "a")), []h5p.Step{set("questions", list(other))}, "en", q.all)
	if err != nil || q.owners(next, []string{"a"})[0] != "a" || !strings.Contains(string(next), q.version) {
		t.Error(string(next), err)
	}
	// Another library is another part.
	next, err = q.lib.Change(content(q.own("One", "a"), q.own("Two", "b")), []h5p.Step{set("questions/0", `{"library":"H5P.TrueFalse","params":{"question":"<p>One</p>"}}`)}, "en", q.all)
	if err != nil || strings.Contains(string(next), "id-a") || !strings.Contains(string(next), "id-b") {
		t.Error(string(next), err)
	}
}

func TestChangeKeepsNestedOrigins(t *testing.T) {
	all := realTypes(t)
	lib := newest(t, all, "H5P.InteractiveBook")
	i := slices.IndexFunc(lib.Parts(), func(name string) bool { return strings.HasPrefix(name, "H5P.Column ") })
	inner := lib.Parts()[i]
	text := func(s string) string {
		return `{"library":"H5P.AdvancedText 1.1","params":{"text":"<p>` + s + `</p>"}}`
	}
	own := func(part, name string) string {
		return strings.TrimSuffix(part, "}") + `,"subContentId":"id-` + name + `","metadata":` + credits(name) + `}`
	}
	box := func(parts ...string) string {
		return `{"library":"` + inner + `","params":{"content":` + column(parts...) + `}}`
	}
	has := func(next []byte, name string) bool {
		return strings.Contains(string(next), `"metadata":`+credits(name)+`,"params":`) && strings.Contains(string(next), `"id-`+name+`"`)
	}
	from := []byte(`{"chapters":` + list(own(box(own(text("One"), "one"), own(text("Two"), "two")), "box"), own(box(own(text("Three"), "three")), "other")) + `}`)
	for name, test := range map[string]struct {
		steps []h5p.Step
		kept  []string
	}{
		"same":             {[]h5p.Step{set("chapters", list(box(text("One"), text("Two")), box(text("Three"))))}, []string{"box", "one", "two", "other", "three"}},
		"containers moved": {[]h5p.Step{set("chapters", list(box(text("Three")), box(text("One"), text("Two"))))}, []string{"box", "one", "two", "other", "three"}},
		"moved within":     {[]h5p.Step{set("chapters", list(box(text("Two"), text("One")), box(text("Three"))))}, []string{"box", "one", "two", "other", "three"}},
		"moved between":    {[]h5p.Step{set("chapters", list(box(text("Three"), text("Two")), box(text("One"))))}, []string{"one", "two", "three"}},
	} {
		next, err := lib.Change(from, test.steps, "en", all)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, part := range []string{"box", "one", "two", "other", "three"} {
			want := slices.Contains(test.kept, part)
			if has(next, part) != want || strings.Count(string(next), `"id-`+part+`"`) > 1 {
				t.Errorf("%s: %s kept is not %v: %s", name, part, want, next)
			}
		}
	}
}

// A part with a library that is not there stays byte for byte next to them.
func TestChangeKeepsOriginNextToUnknownPart(t *testing.T) {
	all := realTypes(t)
	lib := newest(t, all, "H5P.Column")
	unknown := unknownPart("One", "Jane Doe")
	known := strings.TrimSuffix(textPart, "}") + `,"subContentId":"id-a","metadata":` + credits("a") + `}`
	from := []byte(`{"content":` + column(unknown, known) + `}`)
	next, err := lib.Change(from, []h5p.Step{set("content", column(textPart, bareName))}, "en", all)
	if err != nil || strings.Count(string(next), unknown) != 1 || !strings.Contains(string(next), credits("a")) || !strings.Contains(string(next), "id-a") {
		t.Error(fmt.Sprint(string(next), err))
	}
}

// A file may have the same subContentId on several parts.
func TestChangeKeepsOriginsWithSameID(t *testing.T) {
	q := newQuiz(t)
	const france, spain, italy = "What is the capital of France", "Which river flows through Madrid", "Name a volcano near Naples"
	own := func(text, name string) string {
		return strings.Replace(q.own(text, name), "id-"+name, "same", 1)
	}
	A, B, C := own(france, "a"), own(spain, "b"), own(italy, "c")
	a, b, c := q.question(france), q.question(spain), q.question(italy)
	other := q.question("How many legs has a spider")
	all := func(parts ...string) h5p.Step { return set("questions", list(parts...)) }
	inside := set("questions/1/params/question", `"Which river is it"`)
	ab, abc := content(A, B), content(A, B, C)
	equal := content(own(france, "a"), own(france, "b"))
	for _, test := range []struct {
		name  string
		from  []byte
		steps []h5p.Step
		want  string // whose metadata each question has, - for new
	}{
		{"first changed in place", ab, []h5p.Step{set("questions/0", other)}, "a b"},
		{"second changed in place", ab, []h5p.Step{set("questions/1", other)}, "a b"},
		{"changed inside, then another one", ab, []h5p.Step{inside, set("questions/0", other)}, "a b"},
		{"changed one, then inside another", ab, []h5p.Step{set("questions/0", other), inside}, "a b"},
		{"the same list", abc, []h5p.Step{all(a, b, c)}, "a b c"},
		{"moved", abc, []h5p.Step{all(c, a, b)}, "c a b"},
		{"swapped", abc, []h5p.Step{set("questions/0", b), set("questions/1", a)}, "b a c"},
		{"swapped and changed", abc, []h5p.Step{set("questions/0", q.question(spain+" now")), set("questions/1", q.question(france+" now"))}, "- - c"},
		{"one removed", abc, []h5p.Step{all(a, c)}, "a c"},
		{"inserted", abc, []h5p.Step{insert("questions/0", other)}, "- a b c"},
		{"removed, then set", abc, []h5p.Step{remove("questions/0"), set("questions/0", other)}, "b c"},
		{"moved by steps", abc, []h5p.Step{remove("questions/0"), insert("questions/-", a)}, "b c a"},
		{"a copy", ab, []h5p.Step{insert("questions/-", a)}, "a b -"},
		{"equal content", equal, []h5p.Step{all(a, a)}, "a b"},
		{"equal content, one set", equal, []h5p.Step{set("questions/0", other)}, "a b"},
		{"equal content, one gone", equal, []h5p.Step{all(a)}, "-"},
		{"equal content, the other stays", equal, []h5p.Step{remove("questions/0"), set("questions/0", a)}, "b"},
	} {
		next, err := q.lib.Change(test.from, test.steps, "en", q.all)
		if err != nil {
			t.Errorf("%s: %v", test.name, err)
			continue
		}
		var read struct{ Questions []map[string]json.RawMessage }
		if err := json.Unmarshal(next, &read); err != nil {
			t.Fatal(err)
		}
		var got []string
		ids := map[string]bool{}
		for _, part := range read.Questions {
			owner := "-"
			for _, name := range []string{"a", "b", "c"} {
				if string(part["metadata"]) == credits(name) {
					owner = name
				}
			}
			if owner == "-" && !strings.Contains(string(part["metadata"]), `"license":"U"`) {
				t.Errorf("%s: not new: %s", test.name, part["metadata"])
			}
			// A part that no step names may keep the ID it shares.
			if id := string(part["subContentId"]); id != `"same"` {
				if ids[id] || len(id) != 38 {
					t.Errorf("%s: wrong ID %s", test.name, id)
				}
				ids[id] = true
			}
			got = append(got, owner)
		}
		if strings.Join(got, " ") != test.want {
			t.Errorf("%s: %v, want %s", test.name, got, test.want)
		}
	}
}
